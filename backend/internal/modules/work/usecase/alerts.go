package usecase

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Limits of a rule; the database checks them too.
const (
	maxAlertThreshold = 1000
	maxAlertWindow    = 1440
)

// alertRule is a rule that counts records of the audit log by person: an alarm
// is raised for threshold of them within window minutes.
type alertRule struct {
	name              string
	actions           []string
	enabled           bool
	threshold, window int32
}

// alertRules are the defaults (TMS-86). An approved access request is not
// counted: it writes member_set as well.
var alertRules = []alertRule{
	{model.AlertAuditExport, []string{"work.audit.exported", "work.subject_requests.downloaded"}, true, 1, 10},
	{model.AlertAuditRead, []string{"work.audit.read"}, true, 50, 10},
	{model.AlertMassGrant, []string{"work.roles.granted", "work.projects.member_set", "work.projects.customer_invited"}, true, 20, 10},
	{model.AlertMassDelete, []string{
		"work.tasks.deleted", "work.tasks.attachment_deleted", "work.tasks.comment_deleted",
		"work.channels.message_deleted", "work.time_entries.deleted", "work.portal_accounts.deleted",
	}, true, 20, 10},
}

// Alerts shows the alarms about suspicious access and their rules.
type Alerts struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// NewAlerts builds the use case.
func NewAlerts(pool *pgxpool.Pool, q *db.Queries) *Alerts { return &Alerts{pool: pool, q: q} }

// List returns the alarms, newest first; acknowledged narrows them.
func (s *Alerts) List(ctx context.Context, org int64, acknowledged *bool, limit, offset int32) ([]model.Alert, int64, error) {
	only := pgtype.Bool{}
	if acknowledged != nil {
		only = pgtype.Bool{Bool: *acknowledged, Valid: true}
	}
	rows, err := s.q.ListWorkAlerts(ctx, db.ListWorkAlertsParams{OrganizationID: org, Acknowledged: only, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkAlerts(ctx, db.CountWorkAlertsParams{OrganizationID: org, Acknowledged: only})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.Alert, 0, len(rows))
	for _, r := range rows {
		out = append(out, alert(r))
	}
	return out, total, nil
}

// Acknowledge marks an alarm as reviewed. It reports false when it was before.
func (s *Alerts) Acknowledge(ctx context.Context, org, user int64, id uuid.UUID) (model.Alert, bool, error) {
	changed := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.AcknowledgeWorkAlert(ctx, db.AcknowledgeWorkAlertParams{OrganizationID: org, Uuid: id, UserID: user})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		changed = true
		ev, err := events.NewDomain(events.WorkAlertAcknowledged, org, events.WorkPayload{EntityUUID: row.Uuid})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_alert", &row.ID, &row.Uuid).WithActor(user)); err != nil {
			return err
		}
		entry := AcknowledgedAlert(user, row)
		if row.Rule != model.AlertBrokenChain {
			return audit.Append(ctx, q, org, entry)
		}
		appendBroken(ctx, tx, s.q, org, entry)
		return nil
	})
	if err != nil {
		return model.Alert{}, false, err
	}
	rows, err := s.q.ListWorkAlerts(ctx, db.ListWorkAlertsParams{OrganizationID: org, Uuid: pgtype.UUID{Bytes: id, Valid: true}, LimitCount: 1})
	if err != nil {
		return model.Alert{}, false, err
	}
	if len(rows) == 0 {
		return model.Alert{}, false, model.ErrAlertNotFound
	}
	return alert(rows[0]), changed, nil
}

// Rules returns every rule as it applies to the organization.
func (s *Alerts) Rules(ctx context.Context, org int64) ([]model.AlertRule, error) {
	rules, err := rulesOf(ctx, s.q, org)
	if err != nil {
		return nil, err
	}
	out := make([]model.AlertRule, 0, len(rules)+1)
	for i, r := range rules {
		std := alertRules[i]
		out = append(out, model.AlertRule{
			Rule: r.name, Enabled: r.enabled, Threshold: &r.threshold, WindowMinutes: &r.window,
			DefaultThreshold: &std.threshold, DefaultWindowMinutes: &std.window,
		})
	}
	return append(out, model.AlertRule{Rule: model.AlertBrokenChain, Enabled: true}), nil
}

// SetRule replaces a rule of the organization. It reports false when the rule
// was like that already.
func (s *Alerts) SetRule(ctx context.Context, org orgctx.Scope, user int64, rule string, in model.AlertRuleInput) (model.AlertRule, bool, error) {
	i := slices.IndexFunc(alertRules, func(r alertRule) bool { return r.name == rule })
	switch {
	case i < 0:
		return model.AlertRule{}, false, model.ErrAlertRuleNotFound
	case in.Enabled == nil:
		return model.AlertRule{}, false, invalid("enabled", "required", "enabled is required")
	case in.Threshold == nil || *in.Threshold < 1 || *in.Threshold > maxAlertThreshold:
		return model.AlertRule{}, false, invalid("threshold", "invalid", "must be between 1 and 1000")
	case in.WindowMinutes == nil || *in.WindowMinutes < 1 || *in.WindowMinutes > maxAlertWindow:
		return model.AlertRule{}, false, invalid("window_minutes", "invalid", "must be between 1 and 1440")
	}
	threshold, window := int32(*in.Threshold), int32(*in.WindowMinutes) // #nosec G115 -- checked above
	changed := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.SetWorkAlertRule(ctx, db.SetWorkAlertRuleParams{OrganizationID: org.ID, Rule: rule, Enabled: *in.Enabled, Threshold: threshold, WindowMinutes: window})
		if err != nil || n == 0 {
			return err
		}
		changed = true
		ev, err := events.NewDomain(events.WorkAlertRuleUpdated, org.ID, events.WorkPayload{EntityUUID: org.UUID, ChangedFields: []string{rule}})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("organization", &org.ID, &org.UUID).WithActor(user)); err != nil {
			return err
		}
		return audit.Append(ctx, q, org.ID, audit.Entry{
			Actor: audit.User(user), Action: model.AlertRuleResource + ".updated", Resource: model.AlertRuleResource, ResourceUUID: org.UUID,
			Payload: AlertRulePayload(rule, *in.Enabled, threshold, window),
		})
	})
	std := alertRules[i]
	return model.AlertRule{
		Rule: rule, Enabled: *in.Enabled, Threshold: &threshold, WindowMinutes: &window,
		DefaultThreshold: &std.threshold, DefaultWindowMinutes: &std.window,
	}, changed, err
}

// AlertRulePayload is the audit payload of a changed rule.
func AlertRulePayload(rule string, enabled bool, threshold, window int32) map[string]any {
	return map[string]any{"rule": rule, "enabled": enabled, "threshold": threshold, "window_minutes": window}
}

// RaisedAlert is the audit entry of a new alarm. The person is not named: the
// counted records name them.
func RaisedAlert(a db.WorkAlert) audit.Entry {
	payload := map[string]any{"rule": a.Rule}
	if a.BrokenSeq.Valid {
		payload["broken_seq"] = a.BrokenSeq.Int64
	} else {
		payload["event_count"], payload["first_seq"], payload["last_seq"] = a.EventCount, a.FirstSeq.Int64, a.LastSeq.Int64
	}
	return audit.Entry{Actor: audit.System(), Action: model.AlertResource + ".raised", Resource: model.AlertResource, ResourceUUID: a.Uuid, Payload: payload}
}

// AcknowledgedAlert is the audit entry of a reviewed alarm.
func AcknowledgedAlert(user int64, a db.WorkAlert) audit.Entry {
	return audit.Entry{Actor: audit.User(user), Action: model.AlertResource + ".acknowledged", Resource: model.AlertResource, ResourceUUID: a.Uuid, Payload: map[string]any{"rule": a.Rule}}
}

// appendBroken writes to a log that is known to be broken. Without its head it
// takes no more records; the alarm about it must not fail for that.
func appendBroken(ctx context.Context, tx pgx.Tx, q *db.Queries, org int64, e audit.Entry) {
	_ = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { return audit.Append(ctx, q.WithTx(sp), org, e) })
}

// rulesOf returns alertRules, in order, with the changes of the organization.
func rulesOf(ctx context.Context, q *db.Queries, org int64) ([]alertRule, error) {
	rows, err := q.ListWorkAlertRules(ctx, org)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(alertRules)
	for i := range out {
		for _, r := range rows {
			if r.Rule == out[i].name {
				out[i].enabled, out[i].threshold, out[i].window = r.Enabled, r.Threshold, r.WindowMinutes
			}
		}
	}
	return out, nil
}

func alert(r db.ListWorkAlertsRow) model.Alert {
	number := func(n pgtype.Int8) *int64 {
		if !n.Valid {
			return nil
		}
		return &n.Int64
	}
	out := model.Alert{
		UUID: r.Uuid, Rule: r.Rule, Count: r.EventCount, FirstSeq: number(r.FirstSeq), LastSeq: number(r.LastSeq), FirstAt: timePtr(r.FirstAt), LastAt: timePtr(r.LastAt),
		BrokenSeq: number(r.BrokenSeq), CreatedAt: r.CreatedAt.Time.UTC(), AcknowledgedAt: timePtr(r.AcknowledgedAt),
	}
	if r.ActorType.Valid {
		id := r.UserUuid
		if !id.Valid {
			id = r.AccountUuid
		}
		out.Actor = &model.AuditActor{Type: r.ActorType.String, UUID: uuidPtr(id), Email: r.ActorEmail, Name: r.ActorName, Surname: r.ActorSurname}
	}
	if r.AcknowledgerUuid.Valid {
		out.AcknowledgedBy = &model.AlertPerson{UUID: r.AcknowledgerUuid.Bytes, Name: r.AcknowledgerName, Surname: r.AcknowledgerSurname}
	}
	return out
}

// alertGrows is how long an open alarm takes more records after its last one.
// Later ones start a new alarm, so a forgotten one hides nothing.
const alertGrows = 24 * time.Hour

// alertSpan is what one alarm counted: the first and last record and how much
// they were.
type alertSpan struct {
	firstSeq, lastSeq int64
	firstAt, lastAt   time.Time
	count             int64
}

// countAlerts goes through the records of one person for a rule, oldest first.
// last is their last alarm: records it has are skipped, and while it is open
// new ones make it grow. grown tells whether they did; raised are new alarms.
// A record is in one alarm at most.
func countAlerts(rule alertRule, rows []db.WorkAlertEventsRow, last *alertSpan, open bool) (grown bool, raised []alertSpan) {
	window := time.Duration(rule.window) * time.Minute
	var pending []db.WorkAlertEventsRow
	var sum int64
	for _, r := range rows {
		at := r.CreatedAt.Time
		if last != nil && r.Seq <= last.lastSeq {
			continue
		}
		if last != nil && open && at.Sub(last.lastAt) < alertGrows {
			last.lastSeq, last.lastAt, last.count = r.Seq, at, last.count+r.Weight
			grown = grown || len(raised) == 0
			continue
		}
		pending, sum = append(pending, r), sum+r.Weight
		for at.Sub(pending[0].CreatedAt.Time) >= window {
			sum, pending = sum-pending[0].Weight, pending[1:]
		}
		if sum < int64(rule.threshold) {
			continue
		}
		raised = append(raised, alertSpan{pending[0].Seq, r.Seq, pending[0].CreatedAt.Time, at, sum})
		last, open = &raised[len(raised)-1], true
		pending, sum = nil, 0
	}
	return grown, raised
}

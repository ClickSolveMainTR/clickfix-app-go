package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Limits of a period; the table checks them too.
const (
	retentionMinDays = 30
	retentionMaxDays = 36500
)

// The law wants a run at least every six months. The admins hear of it seven
// days before.
const (
	retentionMonths     = 6
	retentionNoticeDays = 7
)

// Retention keeps the retention periods of an organization and lists the
// reports of its destruction job (TMS-83). RetentionRun is the job.
type Retention struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// NewRetention builds the use case.
func NewRetention(pool *pgxpool.Pool, q *db.Queries) *Retention { return &Retention{pool: pool, q: q} }

// Get returns the policy; an organization that never saved one keeps
// everything.
func (s *Retention) Get(ctx context.Context, org int64) (model.Retention, error) {
	p, err := s.q.GetWorkRetentionPolicy(ctx, org)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Retention{}, nil
	}
	if err != nil {
		return model.Retention{}, err
	}
	return s.view(ctx, p)
}

// Save sets the periods. One that starts or gets shorter destroys more than
// the admins were told, so the next run is announced again. The strings name
// the periods that changed.
func (s *Retention) Save(ctx context.Context, org, user int64, orgUUID uuid.UUID, in model.RetentionPeriods) (model.Retention, []string, error) {
	next := periodList(in)
	for _, p := range next {
		if p.days != nil && (*p.days < retentionMinDays || *p.days > retentionMaxDays) {
			return model.Retention{}, nil, invalid(p.name, "invalid", p.name+" must be 30 to 36500 days or null")
		}
	}
	var row db.WorkRetentionPolicy
	var changed []string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.CreateWorkRetentionPolicy(ctx, org); err != nil {
			return err
		}
		var err error
		if row, err = q.LockWorkRetentionPolicy(ctx, org); err != nil {
			return err
		}
		sooner, any := false, false
		for i, old := range periodList(policyPeriods(row)) {
			now := next[i].days
			any = any || now != nil
			if same(old.days, now) {
				continue
			}
			changed = append(changed, old.name)
			sooner = sooner || now != nil && (old.days == nil || *now < *old.days)
		}
		if len(changed) == 0 {
			return nil
		}
		arg := db.SaveWorkRetentionPolicyParams{
			OrganizationID: org, DeletedTaskDays: int4(in.DeletedTaskDays), TimeEntryDays: int4(in.TimeEntryDays), AccessRecordDays: int4(in.AccessRecordDays),
			ChannelMessageDays: int4(in.ChannelMessageDays), DepartedMemberDays: int4(in.DepartedMemberDays),
		}
		if any {
			arg.NextRunAt, arg.NotifiedAt = row.NextRunAt, row.NotifiedAt
			if sooner {
				arg.NotifiedAt = pgtype.Timestamptz{}
				if at := noticeDay(time.Now()); !row.NextRunAt.Valid || row.NextRunAt.Time.Before(at) {
					arg.NextRunAt = stamp(at)
				}
			}
		}
		if row, err = q.SaveWorkRetentionPolicy(ctx, arg); err != nil {
			return err
		}
		ev, err := events.NewDomain(events.WorkRetentionUpdated, org, events.WorkPayload{EntityUUID: orgUUID, ChangedFields: changed})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("organization", &org, &orgUUID).WithActor(user)); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, UpdatedRetention(user, orgUUID, in))
	})
	if err != nil {
		return model.Retention{}, nil, err
	}
	out, err := s.view(ctx, row)
	return out, changed, err
}

// Reports lists the reports, newest first.
func (s *Retention) Reports(ctx context.Context, org int64, limit, offset int32) ([]model.DestructionReport, int64, error) {
	rows, err := s.q.ListWorkDestructionReports(ctx, db.ListWorkDestructionReportsParams{OrganizationID: org, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.DestructionReport, 0, len(rows))
	for _, r := range rows {
		out = append(out, destructionReport(r))
	}
	total, err := s.q.CountWorkDestructionReports(ctx, org)
	return out, total, err
}

func (s *Retention) view(ctx context.Context, p db.WorkRetentionPolicy) (model.Retention, error) {
	out := model.Retention{Periods: policyPeriods(p), NextRunAt: privacyTime(p.NextRunAt), NotifiedAt: privacyTime(p.NotifiedAt)}
	if !p.NextRunAt.Valid {
		return out, nil
	}
	var err error
	out.Due, err = RetentionDue(ctx, s.q, p)
	return out, err
}

// RetentionDue counts what the next run of a policy would destroy.
func RetentionDue(ctx context.Context, q *db.Queries, p db.WorkRetentionPolicy) (model.RetentionCounts, error) {
	n, err := q.CountWorkRetentionDue(ctx, db.CountWorkRetentionDueParams{
		OrganizationID: p.OrganizationID, At: p.NextRunAt, DeletedTaskDays: p.DeletedTaskDays, TimeEntryDays: p.TimeEntryDays,
		AccessRecordDays: p.AccessRecordDays, ChannelMessageDays: p.ChannelMessageDays, DepartedMemberDays: p.DepartedMemberDays,
	})
	return model.RetentionCounts{
		DeletedTasks: n.DeletedTasks, TaskFiles: n.TaskFiles, TimeEntries: n.TimeEntries,
		AccessRecords: n.AccessRecords, ChannelMessages: n.ChannelMessages, DepartedMembers: n.DepartedMembers,
	}, err
}

// UpdatedRetention is the audit entry of a change; the handler writes the same
// to activity_events.
func UpdatedRetention(user int64, orgUUID uuid.UUID, in model.RetentionPeriods) audit.Entry {
	payload := map[string]any{}
	for _, p := range periodList(in) {
		payload[p.name] = p.days
	}
	return audit.Entry{Actor: audit.User(user), Action: events.WorkRetentionUpdated, Resource: model.RetentionResource, ResourceUUID: orgUUID, Payload: payload}
}

type period struct {
	name string
	days *int32
}

func periodList(p model.RetentionPeriods) []period {
	return []period{
		{"deleted_task_days", p.DeletedTaskDays}, {"time_entry_days", p.TimeEntryDays}, {"access_record_days", p.AccessRecordDays},
		{"channel_message_days", p.ChannelMessageDays}, {"departed_member_days", p.DepartedMemberDays},
	}
}

func policyPeriods(p db.WorkRetentionPolicy) model.RetentionPeriods {
	return model.RetentionPeriods{
		DeletedTaskDays: days(p.DeletedTaskDays), TimeEntryDays: days(p.TimeEntryDays), AccessRecordDays: days(p.AccessRecordDays),
		ChannelMessageDays: days(p.ChannelMessageDays), DepartedMemberDays: days(p.DepartedMemberDays),
	}
}

func destructionReport(r db.WorkDestructionReport) model.DestructionReport {
	return model.DestructionReport{
		UUID: r.Uuid, StartedAt: r.StartedAt.Time.UTC(), FinishedAt: privacyTime(r.FinishedAt),
		Periods: model.RetentionPeriods{
			DeletedTaskDays: days(r.DeletedTaskDays), TimeEntryDays: days(r.TimeEntryDays), AccessRecordDays: days(r.AccessRecordDays),
			ChannelMessageDays: days(r.ChannelMessageDays), DepartedMemberDays: days(r.DepartedMemberDays),
		},
		Destroyed: model.RetentionCounts{
			DeletedTasks: r.DeletedTasks, TaskFiles: r.TaskFiles, TimeEntries: r.TimeEntries,
			AccessRecords: r.AccessRecords, ChannelMessages: r.ChannelMessages, DepartedMembers: r.DepartedMembers,
		},
	}
}

// noticeDay is the first day a run may be on when it is announced now: the
// job runs once a day, at the same hour.
func noticeDay(now time.Time) time.Time {
	return now.UTC().Truncate(24*time.Hour).AddDate(0, 0, retentionNoticeDays)
}

func days(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

func int4(v *int32) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *v, Valid: true}
}

func same(a, b *int32) bool { return int4(a) == int4(b) }

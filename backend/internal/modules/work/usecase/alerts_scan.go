package usecase

import (
	"context"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// alertBatch is how many records of a log one transaction reads.
const alertBatch = 5000

// AlertScan raises alarms from the audit logs (TMS-86). The numbers of a log
// have no gaps and are given in the order of the commits, so a cursor misses
// nothing.
type AlertScan struct {
	pool     *pgxpool.Pool
	q        *db.Queries
	activity *activity.Recorder
}

// NewAlertScan builds the job.
func NewAlertScan(pool *pgxpool.Pool, q *db.Queries, rec *activity.Recorder) *AlertScan {
	return &AlertScan{pool: pool, q: q, activity: rec}
}

// Scan reads what is new in every log and returns how many alarms it raised.
// One organization that fails does not keep the others from being read.
func (s *AlertScan) Scan(ctx context.Context) (int, error) {
	orgs, err := s.q.WorkAlertsBehind(ctx)
	if err != nil {
		return 0, err
	}
	return s.each(ctx, orgs, s.scan)
}

// Verify checks the hash chain of every log and returns how many alarms it
// raised.
func (s *AlertScan) Verify(ctx context.Context) (int, error) {
	orgs, err := s.q.WorkAlertChains(ctx)
	if err != nil {
		return 0, err
	}
	return s.each(ctx, orgs, s.verify)
}

func (s *AlertScan) each(ctx context.Context, orgs []int64, do func(context.Context, int64) ([]db.WorkAlert, error)) (int, error) {
	count := 0
	var failed error
	for _, org := range orgs {
		raised, err := do(ctx, org)
		failed = errors.Join(failed, err)
		for _, a := range raised {
			e := RaisedAlert(a)
			s.activity.Record(orgctx.WithOrganizationID(ctx, org), nil, e.Action, e.Resource, &e.ResourceUUID, e.Payload, nil)
		}
		count += len(raised)
	}
	return count, failed
}

func (s *AlertScan) scan(ctx context.Context, org int64) ([]db.WorkAlert, error) {
	var out []db.WorkAlert
	for {
		var raised []db.WorkAlert
		more := false
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := s.q.WithTx(tx)
			after, err := q.LockWorkAlertCursor(ctx, org)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // deleted since the list was read
			}
			if err != nil {
				return err
			}
			upto, err := q.WorkAlertUpTo(ctx, db.WorkAlertUpToParams{OrganizationID: org, AfterSeq: after, Batch: alertBatch})
			if err != nil || upto == after {
				return err
			}
			more = upto-after == alertBatch
			rules, err := rulesOf(ctx, q, org)
			if err != nil {
				return err
			}
			for _, rule := range rules {
				if !rule.enabled {
					continue
				}
				found, err := scanRule(ctx, q, org, rule, after, upto)
				if err != nil {
					return err
				}
				raised = append(raised, found...)
			}
			if err := q.SetWorkAlertCursor(ctx, db.SetWorkAlertCursorParams{OrganizationID: org, Seq: upto}); err != nil {
				return err
			}
			entries := make([]audit.Entry, 0, len(raised))
			for _, a := range raised {
				entries = append(entries, RaisedAlert(a))
			}
			return audit.Append(ctx, q, org, entries...)
		})
		if err != nil {
			return out, err
		}
		if out = append(out, raised...); !more {
			return out, nil
		}
	}
}

// scanRule applies one rule to the new records of everybody.
func scanRule(ctx context.Context, q *db.Queries, org int64, rule alertRule, after, upto int64) ([]db.WorkAlert, error) {
	rows, err := q.WorkAlertEvents(ctx, db.WorkAlertEventsParams{OrganizationID: org, AfterSeq: after, UptoSeq: upto, Actions: rule.actions, WindowMinutes: rule.window})
	if err != nil {
		return nil, err
	}
	type actor struct {
		kind string
		id   int64
	}
	var order []actor
	by := map[actor][]db.WorkAlertEventsRow{}
	for _, r := range rows {
		a := actor{r.ActorType, r.ActorID}
		if by[a] == nil {
			order = append(order, a)
		}
		by[a] = append(by[a], r)
	}
	var out []db.WorkAlert
	for _, a := range order {
		kind, id := pgtype.Text{String: a.kind, Valid: true}, pgtype.Int8{Int64: a.id, Valid: true}
		row, err := q.LatestWorkAlert(ctx, db.LatestWorkAlertParams{OrganizationID: org, Rule: rule.name, ActorType: kind, ActorID: id})
		var last *alertSpan
		if err == nil {
			last = &alertSpan{lastSeq: row.LastSeq.Int64, lastAt: row.LastAt.Time, count: row.EventCount}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		grown, raised := countAlerts(rule, by[a], last, !row.AcknowledgedAt.Valid)
		if grown {
			if err := q.ExtendWorkAlert(ctx, db.ExtendWorkAlertParams{
				OrganizationID: org, ID: row.ID, LastSeq: last.lastSeq, LastAt: pgtype.Timestamptz{Time: last.lastAt, Valid: true}, EventCount: last.count,
			}); err != nil {
				return nil, err
			}
		}
		for _, span := range raised {
			created, err := raise(ctx, q, db.CreateWorkAlertParams{
				OrganizationID: org, Rule: rule.name, ActorType: kind, ActorID: id, EventCount: span.count,
				FirstSeq: pgtype.Int8{Int64: span.firstSeq, Valid: true}, LastSeq: pgtype.Int8{Int64: span.lastSeq, Valid: true},
				FirstAt: pgtype.Timestamptz{Time: span.firstAt, Valid: true}, LastAt: pgtype.Timestamptz{Time: span.lastAt, Valid: true},
			})
			if err != nil {
				return nil, err
			}
			out = append(out, created)
		}
	}
	return out, nil
}

// verify raises an alarm when the chain does not hold, once for each place
// where it breaks and each time records are gone from the end.
func (s *AlertScan) verify(ctx context.Context, org int64) ([]db.WorkAlert, error) {
	broken, err := s.q.WorkAlertBrokenSeq(ctx, org)
	if err != nil || broken == 0 {
		return nil, err
	}
	var out []db.WorkAlert
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.LockWorkAlertCursor(ctx, org); errors.Is(err, pgx.ErrNoRows) {
			return nil // deleted since the list was read
		} else if err != nil {
			return err
		}
		shorter, err := q.RewindWorkAlertCursor(ctx, org)
		if err != nil {
			return err
		}
		last, err := q.LatestWorkAlert(ctx, db.LatestWorkAlertParams{OrganizationID: org, Rule: model.AlertBrokenChain})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && shorter == 0 && last.BrokenSeq.Int64 == broken {
			return nil
		}
		a, err := raise(ctx, q, db.CreateWorkAlertParams{OrganizationID: org, Rule: model.AlertBrokenChain, BrokenSeq: pgtype.Int8{Int64: broken, Valid: true}})
		if err != nil {
			return err
		}
		out = append(out, a)
		appendBroken(ctx, tx, s.q, org, RaisedAlert(a))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// raise saves an alarm with its event, which the notification comes from.
func raise(ctx context.Context, q *db.Queries, in db.CreateWorkAlertParams) (db.WorkAlert, error) {
	a, err := q.CreateWorkAlert(ctx, in)
	if err != nil {
		return a, err
	}
	ev, err := events.NewDomain(events.WorkAlertRaised, a.OrganizationID, events.WorkPayload{EntityUUID: a.Uuid})
	if err != nil {
		return a, err
	}
	return a, outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_alert", &a.ID, &a.Uuid))
}

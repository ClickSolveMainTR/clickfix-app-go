package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// purgeBatch is how many rows one transaction destroys.
const purgeBatch = 200

// RetentionRun announces and does the periodic destruction (TMS-83). Every
// batch adds what it destroyed to the report in its own transaction, so a run
// that fails goes on the next day and the numbers stay right. It also runs
// where the module is off: the data is still there.
type RetentionRun struct {
	pool     *pgxpool.Pool
	q        *db.Queries
	store    storage.Driver
	activity *activity.Recorder
}

// NewRetentionRun builds the job.
func NewRetentionRun(pool *pgxpool.Pool, q *db.Queries, store storage.Driver, rec *activity.Recorder) *RetentionRun {
	return &RetentionRun{pool: pool, q: q, store: store, activity: rec}
}

// Run does what is due today and returns how many runs it finished. One
// organization that fails does not keep the others from being processed.
func (s *RetentionRun) Run(ctx context.Context) (int, error) {
	announce, err := s.q.WorkRetentionToNotify(ctx)
	if err != nil {
		return 0, err
	}
	var failed error
	for _, org := range announce {
		if err := s.Announce(ctx, org); err != nil {
			failed = errors.Join(failed, fmt.Errorf("announce retention of organization %d: %w", org, err))
		}
	}
	due, err := s.q.WorkRetentionDue(ctx)
	if err != nil {
		return 0, errors.Join(failed, err)
	}
	count := 0
	for _, org := range due {
		done, err := s.Destroy(ctx, org)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("retention of organization %d: %w", org, err))
		}
		if done {
			count++
		}
	}
	return count, failed
}

// Announce tells the admins of an organization about its next run.
func (s *RetentionRun) Announce(ctx context.Context, org int64) error {
	var entry audit.Entry
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		p, err := q.NotifyWorkRetention(ctx, db.NotifyWorkRetentionParams{OrganizationID: org, Earliest: stamp(noticeDay(time.Now()))})
		if err != nil {
			return err
		}
		o, err := q.GetOrganizationByID(ctx, org)
		if err != nil {
			return err
		}
		due, err := RetentionDue(ctx, q, p)
		if err != nil {
			return err
		}
		payload := countsPayload(due)
		payload["next_run_at"] = p.NextRunAt.Time.UTC()
		entry = audit.Entry{Actor: audit.System(), Action: events.WorkRetentionScheduled, Resource: model.RetentionResource, ResourceUUID: o.Uuid, Payload: payload}
		return s.write(ctx, q, org, "organization", o.ID, entry)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // turned off or announced meanwhile
	}
	if err == nil {
		s.record(ctx, org, entry)
	}
	return err
}

// Destroy does the run of one organization, or the rest of an unfinished one.
// It tells whether it finished it.
func (s *RetentionRun) Destroy(ctx context.Context, org int64) (bool, error) {
	report, err := s.q.OpenWorkDestructionReport(ctx, org)
	if errors.Is(err, pgx.ErrNoRows) {
		report, err = s.q.StartWorkDestructionReport(ctx, org)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // turned off or put off meanwhile
	}
	if err != nil {
		return false, err
	}
	policy, err := s.q.GetWorkRetentionPolicy(ctx, org)
	if err != nil {
		return false, err
	}
	// An unfinished run respects a period that was made longer or turned off
	// since; one that is shorter now waits for its own notice.
	before := func(started, now pgtype.Int4) pgtype.Timestamptz {
		if !started.Valid || !now.Valid {
			return pgtype.Timestamptz{}
		}
		return stamp(report.StartedAt.Time.AddDate(0, 0, -int(max(started.Int32, now.Int32))))
	}
	run := func(at pgtype.Timestamptz, purge func(q *db.Queries, tx pgx.Tx, at pgtype.Timestamptz) (int64, db.AddWorkDestroyedParams, error)) error {
		if !at.Valid {
			return nil
		}
		for {
			n, err := s.batch(ctx, report, func(q *db.Queries, tx pgx.Tx) (int64, db.AddWorkDestroyedParams, error) { return purge(q, tx, at) })
			if err != nil || n == 0 {
				return err
			}
		}
	}

	tasks := before(report.DeletedTaskDays, policy.DeletedTaskDays)
	// The files first: they are found by their deleted task.
	err = run(tasks, func(q *db.Queries, _ pgx.Tx, at pgtype.Timestamptz) (int64, db.AddWorkDestroyedParams, error) {
		n, err := s.files(ctx, q, org, at)
		return n, db.AddWorkDestroyedParams{TaskFiles: n}, err
	})
	if err != nil {
		return false, err
	}
	err = run(tasks, func(q *db.Queries, _ pgx.Tx, at pgtype.Timestamptz) (int64, db.AddWorkDestroyedParams, error) {
		n, err := q.PurgeWorkTasks(ctx, db.PurgeWorkTasksParams{OrganizationID: org, Before: at, LimitCount: purgeBatch})
		return n, db.AddWorkDestroyedParams{DeletedTasks: n}, err
	})
	if err != nil {
		return false, err
	}
	err = run(before(report.TimeEntryDays, policy.TimeEntryDays), func(q *db.Queries, _ pgx.Tx, at pgtype.Timestamptz) (int64, db.AddWorkDestroyedParams, error) {
		n, err := q.PurgeWorkTimeEntries(ctx, db.PurgeWorkTimeEntriesParams{OrganizationID: org, Before: at, LimitCount: purgeBatch})
		return n, db.AddWorkDestroyedParams{TimeEntries: n}, err
	})
	if err != nil {
		return false, err
	}
	err = run(before(report.AccessRecordDays, policy.AccessRecordDays), func(q *db.Queries, _ pgx.Tx, at pgtype.Timestamptz) (int64, db.AddWorkDestroyedParams, error) {
		requests, err := q.PurgeWorkAccessRequests(ctx, db.PurgeWorkAccessRequestsParams{OrganizationID: org, Before: at, LimitCount: purgeBatch})
		if err != nil {
			return 0, db.AddWorkDestroyedParams{}, err
		}
		glass, err := q.PurgeWorkBreakGlass(ctx, db.PurgeWorkBreakGlassParams{OrganizationID: org, Before: at, LimitCount: purgeBatch})
		if err != nil {
			return 0, db.AddWorkDestroyedParams{}, err
		}
		reviews, err := q.PurgeWorkAccessReviews(ctx, db.PurgeWorkAccessReviewsParams{OrganizationID: org, Before: at, LimitCount: purgeBatch})
		if err != nil {
			return 0, db.AddWorkDestroyedParams{}, err
		}
		chats, err := q.PurgeWorkChatReviews(ctx, db.PurgeWorkChatReviewsParams{OrganizationID: org, Before: at, LimitCount: purgeBatch})
		n := requests + glass + reviews + chats
		return n, db.AddWorkDestroyedParams{AccessRecords: n}, err
	})
	if err != nil {
		return false, err
	}
	err = run(before(report.ChannelMessageDays, policy.ChannelMessageDays), func(q *db.Queries, _ pgx.Tx, at pgtype.Timestamptz) (int64, db.AddWorkDestroyedParams, error) {
		if err := s.channelFiles(ctx, q, org, at); err != nil {
			return 0, db.AddWorkDestroyedParams{}, err
		}
		scrubbed, err := q.ScrubWorkChannelRoots(ctx, db.ScrubWorkChannelRootsParams{OrganizationID: org, Before: at, LimitCount: purgeBatch})
		if err != nil {
			return 0, db.AddWorkDestroyedParams{}, err
		}
		n, err := q.PurgeWorkChannelMessages(ctx, db.PurgeWorkChannelMessagesParams{OrganizationID: org, Before: at, LimitCount: purgeBatch})
		n += scrubbed
		return n, db.AddWorkDestroyedParams{ChannelMessages: n}, err
	})
	if err != nil {
		return false, err
	}
	err = run(before(report.DepartedMemberDays, policy.DepartedMemberDays), func(_ *db.Queries, tx pgx.Tx, at pgtype.Timestamptz) (int64, db.AddWorkDestroyedParams, error) {
		n, err := s.anonymize(ctx, tx, org, at)
		return n, db.AddWorkDestroyedParams{DepartedMembers: n}, err
	})
	if err != nil {
		return false, err
	}
	return s.finish(ctx, report)
}

// channelFiles removes the files of channel messages past their period. The
// bytes go first, as for the files of tasks.
func (s *RetentionRun) channelFiles(ctx context.Context, q *db.Queries, org int64, before pgtype.Timestamptz) error {
	for {
		rows, err := q.ListExpiredChannelFiles(ctx, db.ListExpiredChannelFilesParams{OrganizationID: org, Before: before, LimitCount: purgeBatch})
		if err != nil || len(rows) == 0 {
			return err
		}
		if s.store == nil {
			return errors.New("work retention: no file storage")
		}
		ids := make([]int64, 0, len(rows))
		for _, a := range rows {
			for _, key := range []string{a.ObjectKey, a.ThumbKey.String} {
				if key == "" {
					continue
				}
				if err := storage.PurgeObject(ctx, s.store, key); err != nil {
					return err
				}
			}
			ids = append(ids, a.ID)
		}
		if err := q.DropAttachmentRows(ctx, db.DropAttachmentRowsParams{OrganizationID: org, Ids: ids}); err != nil {
			return err
		}
	}
}

// batch destroys one batch and adds it to the report, both or neither. It
// returns 0 when nothing is left or somebody else finished the run.
func (s *RetentionRun) batch(ctx context.Context, report db.WorkDestructionReport, purge func(*db.Queries, pgx.Tx) (int64, db.AddWorkDestroyedParams, error)) (int64, error) {
	var n int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.LockWorkDestructionReport(ctx, db.LockWorkDestructionReportParams{OrganizationID: report.OrganizationID, ID: report.ID}); err != nil {
			return err
		}
		var add db.AddWorkDestroyedParams
		var err error
		if n, add, err = purge(q, tx); err != nil || n == 0 {
			return err
		}
		add.OrganizationID, add.ID = report.OrganizationID, report.ID
		return q.AddWorkDestroyed(ctx, add)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return n, nil
}

// files removes the bytes before the row forgets where they are: after a
// failure the next run finds the same keys, and deleting twice is harmless.
func (s *RetentionRun) files(ctx context.Context, q *db.Queries, org int64, before pgtype.Timestamptz) (int64, error) {
	rows, err := q.WorkRetentionFiles(ctx, db.WorkRetentionFilesParams{OrganizationID: org, Before: before, LimitCount: purgeBatch})
	if err != nil {
		return 0, err
	}
	if len(rows) > 0 && s.store == nil {
		return 0, errors.New("work retention: no file storage")
	}
	for _, a := range rows {
		for _, key := range []string{a.ObjectKey, a.ThumbKey.String} {
			if err := storage.PurgeObject(ctx, s.store, key); err != nil {
				return 0, err
			}
		}
		if err := q.CompliancePurgeAttachment(ctx, db.CompliancePurgeAttachmentParams{OrganizationID: org, ID: a.ID}); err != nil {
			return 0, err
		}
	}
	return int64(len(rows)), nil
}

// errNothingToMove undoes the anonymous user of somebody who left no records.
var errNothingToMove = errors.New("nothing to anonymize")

// anonymize cuts the records of one person who left from their account. It
// returns 0 when nobody is due.
func (s *RetentionRun) anonymize(ctx context.Context, tx pgx.Tx, org int64, before pgtype.Timestamptz) (int64, error) {
	q := s.q.WithTx(tx)
	user, err := q.NextWorkDeparture(ctx, db.NextWorkDepartureParams{OrganizationID: org, Before: before})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	err = pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		anonymous, err := q.CreateAnonymousUser(ctx)
		if err != nil {
			return err
		}
		moved, err := q.AnonymizeWorkRecords(ctx, db.AnonymizeWorkRecordsParams{OrganizationID: org, UserID: user, AnonymousID: anonymous})
		if err == nil && moved == 0 {
			err = errNothingToMove
		}
		return err
	})
	if err != nil && !errors.Is(err, errNothingToMove) {
		return 0, err
	}
	if err := q.ScrubDepartedWorkActivity(ctx, db.ScrubDepartedWorkActivityParams{OrganizationID: pgtype.Int8{Int64: org, Valid: true}, UserID: user}); err != nil {
		return 0, err
	}
	return 1, q.FinishWorkDeparture(ctx, db.FinishWorkDepartureParams{OrganizationID: org, UserID: user})
}

// finish closes the report. The audit log gets its numbers too, so a report
// that is changed later no longer matches.
func (s *RetentionRun) finish(ctx context.Context, report db.WorkDestructionReport) (bool, error) {
	var entry audit.Entry
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.LockWorkDestructionReport(ctx, db.LockWorkDestructionReportParams{OrganizationID: report.OrganizationID, ID: report.ID}); err != nil {
			return err
		}
		done, err := q.FinishWorkDestructionReport(ctx, db.FinishWorkDestructionReportParams{OrganizationID: report.OrganizationID, ID: report.ID})
		if err != nil {
			return err
		}
		next := done.StartedAt.Time.UTC().Truncate(24*time.Hour).AddDate(0, retentionMonths, 0)
		if err := q.ScheduleNextWorkRetention(ctx, db.ScheduleNextWorkRetentionParams{OrganizationID: report.OrganizationID, NextRunAt: stamp(next), StartedAt: done.StartedAt}); err != nil {
			return err
		}
		entry = CompletedRetention(done)
		return s.write(ctx, q, report.OrganizationID, "work_destruction_report", done.ID, entry)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	s.record(ctx, report.OrganizationID, entry)
	return true, nil
}

// CompletedRetention is the audit entry of a finished run.
func CompletedRetention(r db.WorkDestructionReport) audit.Entry {
	return audit.Entry{
		Actor: audit.System(), Action: events.WorkRetentionCompleted, Resource: model.RetentionResource, ResourceUUID: r.Uuid,
		Payload: countsPayload(destructionReport(r).Destroyed),
	}
}

func countsPayload(c model.RetentionCounts) map[string]any {
	return map[string]any{
		"deleted_tasks": c.DeletedTasks, "task_files": c.TaskFiles, "time_entries": c.TimeEntries,
		"access_records": c.AccessRecords, "channel_messages": c.ChannelMessages, "departed_members": c.DepartedMembers,
	}
}

// write enqueues the event of an entry and appends the entry.
func (s *RetentionRun) write(ctx context.Context, q *db.Queries, org int64, entity string, id int64, e audit.Entry) error {
	uid := e.ResourceUUID
	ev, err := events.NewDomain(e.Action, org, events.WorkPayload{EntityUUID: uid})
	if err != nil {
		return err
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity(entity, &id, &uid)); err != nil {
		return err
	}
	return audit.Append(ctx, q, org, e)
}

func (s *RetentionRun) record(ctx context.Context, org int64, e audit.Entry) {
	s.activity.Record(orgctx.WithOrganizationID(ctx, org), nil, e.Action, e.Resource, &e.ResourceUUID, e.Payload, nil)
}

package usecase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ioengine"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/reqid"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/storage"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// EmployeeRequestResource is the activity resource of the requests of
// employees (TMS-84).
const EmployeeRequestResource = "work.subject_requests"

const (
	kindErase       = "erase"
	statusCancelled = "cancelled"

	// answerDays is the time to answer a request, from the day it came in.
	answerDays = 30
	subjectMax = 20
	exportPage = 500
	exportMax  = 1 << 30
)

var (
	// ErrSubjectNotFound: the organization holds no data of that person.
	ErrSubjectNotFound = errors.New("the person was not found")
	// ErrSubjectIsMember: only people who have left are erased.
	ErrSubjectIsMember = errors.New("the person is still a member of the organization")
)

// EmployeeSubject is somebody a request can be about.
type EmployeeSubject struct {
	UUID   uuid.UUID `json:"uuid"`
	Name   string    `json:"name"`
	Email  string    `json:"email"`
	Member bool      `json:"member"`
	// AccountWillClose: an erasure closes the account too, because nothing
	// else needs it.
	AccountWillClose bool `json:"account_will_close"`
}

// EmployeeRequestInput records a request.
type EmployeeRequestInput struct {
	UserUUID uuid.UUID `json:"user_uuid"`
	Kind     string    `json:"kind"`
	// ReceivedOn is the day the person asked, yyyy-MM-dd.
	ReceivedOn string `json:"received_on"`
}

// EmployeeRequest is one line of the request log.
type EmployeeRequest struct {
	UUID       uuid.UUID `json:"uuid"`
	Kind       string    `json:"kind"`
	Status     string    `json:"status"`
	ReceivedOn string    `json:"received_on"`
	DueOn      string    `json:"due_on"`
	// Subject has no name or address once the account was deleted.
	Subject     EmployeeRequestSubject `json:"subject"`
	RequestedBy string                 `json:"requested_by"`
	CreatedAt   time.Time              `json:"created_at"`
	CompletedAt *time.Time             `json:"completed_at"`
	// Downloadable: the archive is ready and has not expired.
	Downloadable bool       `json:"downloadable"`
	ExpiresAt    *time.Time `json:"expires_at"`
}

// EmployeeRequestSubject is the person a request is about.
type EmployeeRequestSubject struct {
	UUID  uuid.UUID `json:"uuid"`
	Name  string    `json:"name"`
	Email string    `json:"email"`
}

// EmployeeSubjects lists members, and people who left and still have data here
// when q has two letters or more.
func (s *Service) EmployeeSubjects(ctx context.Context, org int64, q string) ([]EmployeeSubject, error) {
	rows, err := s.Repo.Q.ListEmployeeSubjects(ctx, db.ListEmployeeSubjectsParams{OrganizationID: org, Q: strings.TrimSpace(q), LimitCount: subjectMax})
	if err != nil {
		return nil, err
	}
	out := make([]EmployeeSubject, 0, len(rows))
	for _, r := range rows {
		out = append(out, EmployeeSubject{UUID: r.Uuid, Name: strings.TrimSpace(r.Name + " " + r.Surname), Email: r.Email, Member: r.Member, AccountWillClose: r.WillClose})
	}
	return out, nil
}

// EmployeeRequests is the request log, newest first.
func (s *Service) EmployeeRequests(ctx context.Context, org int64, limit, offset int32) ([]EmployeeRequest, int64, error) {
	rows, err := s.Repo.Q.ListEmployeeRequests(ctx, db.ListEmployeeRequestsParams{OrganizationID: org, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.Repo.Q.CountEmployeeRequests(ctx, org)
	if err != nil {
		return nil, 0, err
	}
	out := make([]EmployeeRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, employeeRequest(r))
	}
	return out, total, nil
}

func employeeRequest(r db.ListEmployeeRequestsRow) EmployeeRequest {
	v := EmployeeRequest{
		UUID: r.Uuid, Kind: r.Kind, Status: r.Status,
		ReceivedOn: r.ReceivedOn.Time.Format(time.DateOnly), DueOn: r.ReceivedOn.Time.AddDate(0, 0, answerDays).Format(time.DateOnly),
		Subject:     EmployeeRequestSubject{UUID: r.UserUuid, Name: r.UserName, Email: r.UserEmail},
		RequestedBy: r.RequesterName, CreatedAt: r.CreatedAt.Time,
	}
	if r.CompletedAt.Valid {
		v.CompletedAt = &r.CompletedAt.Time
	}
	if v.Downloadable = r.ObjectKey != "" && r.Status == "completed" && r.ExpiresAt.Time.After(time.Now()); v.Downloadable {
		v.ExpiresAt = &r.ExpiresAt.Time
	}
	return v
}

// CreateEmployeeRequest records a request and hands it to the worker.
func (s *Service) CreateEmployeeRequest(ctx context.Context, org, actor int64, in EmployeeRequestInput) (EmployeeRequest, error) {
	day, err := time.Parse(time.DateOnly, in.ReceivedOn)
	// The day is the caller's: it may be ahead of UTC, never by a whole day.
	if err != nil || day.After(time.Now().UTC().Add(14*time.Hour)) || day.Year() < 2000 || (in.Kind != "export" && in.Kind != kindErase) {
		return EmployeeRequest{}, ErrInvalid
	}
	var row db.DataSubjectRequest
	var out EmployeeRequest
	err = s.Repo.Transaction(ctx, func(q *db.Queries) error {
		found, e := q.ListEmployeeSubjects(ctx, db.ListEmployeeSubjectsParams{OrganizationID: org, UserUuid: pgtype.UUID{Bytes: in.UserUUID, Valid: true}, LimitCount: 1})
		if e != nil {
			return e
		}
		if len(found) == 0 {
			return ErrSubjectNotFound
		}
		if in.Kind == kindErase && found[0].Member {
			return ErrSubjectIsMember
		}
		if row, e = q.CreateEmployeeRequest(ctx, db.CreateEmployeeRequestParams{
			OrganizationID: org, UserID: found[0].ID, ReceivedOn: pgtype.Date{Time: day, Valid: true},
			RequestedBy: pgtype.Int8{Int64: actor, Valid: actor > 0}, Kind: in.Kind, RequestID: reqid.From(ctx),
		}); e != nil {
			return e
		}
		rows, e := q.ListEmployeeRequests(ctx, db.ListEmployeeRequestsParams{OrganizationID: org, Uuid: pgtype.UUID{Bytes: row.Uuid, Valid: true}, LimitCount: 1})
		if e != nil {
			return e
		}
		out = employeeRequest(rows[0])
		return recordEmployeeRequest(ctx, q, events.WorkSubjectRequestCreated, "created", actor, row)
	})
	if err != nil {
		return EmployeeRequest{}, err
	}
	// The daily sweep picks the row up when the queue is down.
	if s.Jobs != nil {
		body, _ := json.Marshal(Payload{org, row.Uuid})
		_, _ = s.Jobs.EnqueueContext(ctx, asynq.NewTask(TaskProcess, body), asynq.Queue(Queue), asynq.MaxRetry(8), asynq.Timeout(30*time.Minute))
	}
	return out, nil
}

// OpenEmployeeExport opens the archive of a request. Personal data leaves the
// system here, so it is audited before the first byte.
func (s *Service) OpenEmployeeExport(ctx context.Context, org, actor int64, id uuid.UUID) (io.ReadCloser, error) {
	rows, err := s.Repo.Q.ListEmployeeRequests(ctx, db.ListEmployeeRequestsParams{OrganizationID: org, Uuid: pgtype.UUID{Bytes: id, Valid: true}, LimitCount: 1})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || !employeeRequest(rows[0]).Downloadable {
		return nil, pgx.ErrNoRows
	}
	body, _, err := s.Store.Download(ctx, rows[0].ObjectKey)
	if err != nil {
		return nil, err
	}
	err = s.Repo.Transaction(ctx, func(q *db.Queries) error {
		return audit.Append(ctx, q, org, employeeEntry(audit.User(actor), "downloaded", id, rows[0].Kind))
	})
	if err != nil {
		_ = body.Close()
		return nil, err
	}
	return body, nil
}

func employeeEntry(actor audit.Actor, action string, id uuid.UUID, kind string) audit.Entry {
	return audit.Entry{Actor: actor, Action: EmployeeRequestResource + "." + action, Resource: EmployeeRequestResource, ResourceUUID: id, Payload: map[string]any{"kind": kind}}
}

// recordEmployeeRequest writes the event and, last, the audit entry. actor is
// 0 for the worker.
func recordEmployeeRequest(ctx context.Context, q *db.Queries, event, action string, actor int64, r db.DataSubjectRequest) error {
	ev, err := events.NewDomain(event, r.OrganizationID, events.WorkPayload{EntityUUID: r.Uuid})
	if err != nil {
		return err
	}
	who := audit.System()
	if actor > 0 {
		ev, who = ev.WithActor(actor), audit.User(actor)
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("subject_request", &r.ID, &r.Uuid)); err != nil {
		return err
	}
	return audit.Append(ctx, q, r.OrganizationID, employeeEntry(who, action, r.Uuid, r.Kind))
}

// processEmployee does the work of a request in the transaction that holds it
// and returns how it ended.
func (s *Service) processEmployee(ctx context.Context, q *db.Queries, r db.DataSubjectRequest) (string, error) {
	event, action := events.WorkSubjectRequestCompleted, "completed"
	var err error
	if r.Kind == kindErase {
		err = s.EraseEmployee(ctx, q, r.OrganizationID, r.UserID.Int64)
		if errors.Is(err, ErrSubjectIsMember) {
			// They came back meanwhile. Left open, the request would erase
			// them the day they leave again.
			event, action = events.WorkSubjectRequestCancelled, "cancelled"
			err = q.CancelEmployeeRequest(ctx, db.CancelEmployeeRequestParams{OrganizationID: r.OrganizationID, Uuid: r.Uuid})
		} else if err == nil {
			err = q.ComplianceCompleteRequest(ctx, db.ComplianceCompleteRequestParams{OrganizationID: r.OrganizationID, Uuid: r.Uuid})
		}
	} else {
		var key string
		if key, err = s.exportEmployee(ctx, q, r); err == nil {
			err = q.ComplianceCompleteRequest(ctx, db.ComplianceCompleteRequestParams{OrganizationID: r.OrganizationID, Uuid: r.Uuid, ObjectKey: key})
		}
	}
	if err != nil {
		return "", err
	}
	return action, recordEmployeeRequest(ctx, q, event, action, 0, r)
}

// EraseEmployee removes the personal data an organization holds about somebody
// who has left it, in the caller's transaction, and closes the account when
// nothing else needs it. Work the person did for the organization stays, and so
// does the audit log, whose rows cannot change. Running it again is harmless.
func (s *Service) EraseEmployee(ctx context.Context, q *db.Queries, org, user int64) error {
	// The locks of the account purge, in its order. Nobody joins meanwhile: a
	// new membership needs the row of the user.
	if _, err := q.AccountDeletionLock(ctx, user); err != nil {
		return err
	}
	if _, err := q.AccountDeletionLockOrganization(ctx, org); err != nil {
		return err
	}
	member, err := q.IsOrganizationMember(ctx, db.IsOrganizationMemberParams{OrganizationID: org, UserID: user})
	if err != nil {
		return err
	}
	if member {
		return ErrSubjectIsMember
	}
	if err = q.AccountDeletionPurgeOrganization(ctx, db.AccountDeletionPurgeOrganizationParams{OrganizationID: org, UserID: user}); err != nil {
		return err
	}
	if err = q.EraseEmployeeWorkData(ctx, db.EraseEmployeeWorkDataParams{OrganizationID: org, UserID: user}); err != nil {
		return err
	}
	if _, err = q.CloseErasedAccount(ctx, db.CloseErasedAccountParams{UserID: user, DueAt: pgtype.Timestamptz{Time: time.Now().Add(s.DeletionGrace), Valid: true}}); err != nil {
		return err
	}
	exports, err := q.ListEmployeeExportFiles(ctx, db.ListEmployeeExportFilesParams{OrganizationID: org, UserID: user})
	if err != nil {
		return err
	}
	for _, e := range exports {
		if err = storage.PurgeObject(ctx, s.Store, e.ObjectKey); err != nil {
			return err
		}
		if err = q.ComplianceClearExport(ctx, db.ComplianceClearExportParams{OrganizationID: org, Uuid: e.Uuid}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) exportEmployee(ctx context.Context, q *db.Queries, r db.DataSubjectRequest) (string, error) {
	f, err := os.CreateTemp("", "clickfix-subject-*.zip")
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
	z := ioengine.NewArchive(f, exportMax)
	org, user := r.OrganizationID, r.UserID.Int64

	account, err := q.ExportEmployeeAccount(ctx, user)
	if err != nil {
		return "", err
	}
	if err = z.JSON("account.json", account); err != nil {
		return "", err
	}
	for _, e := range []struct {
		name string
		read func() (any, error)
	}{
		{"membership", func() (any, error) {
			return q.ExportEmployeeMembership(ctx, db.ExportEmployeeMembershipParams{OrganizationID: org, UserID: user})
		}},
		{"teams", func() (any, error) {
			return q.ExportEmployeeTeams(ctx, db.ExportEmployeeTeamsParams{OrganizationID: org, UserID: user})
		}},
		{"work_roles", func() (any, error) {
			return q.ExportEmployeeWorkRoles(ctx, db.ExportEmployeeWorkRolesParams{OrganizationID: org, UserID: user})
		}},
		{"projects", func() (any, error) {
			return q.ExportEmployeeProjects(ctx, db.ExportEmployeeProjectsParams{OrganizationID: org, UserID: user})
		}},
		{"sprints", func() (any, error) {
			return q.ExportEmployeeSprints(ctx, db.ExportEmployeeSprintsParams{OrganizationID: org, UserID: user})
		}},
		{"milestones", func() (any, error) {
			return q.ExportEmployeeMilestones(ctx, db.ExportEmployeeMilestonesParams{OrganizationID: org, UserID: user})
		}},
		{"goals", func() (any, error) {
			return q.ExportEmployeeGoals(ctx, db.ExportEmployeeGoalsParams{OrganizationID: org, UserID: user})
		}},
		{"automations", func() (any, error) {
			return q.ExportEmployeeAutomations(ctx, db.ExportEmployeeAutomationsParams{OrganizationID: org, UserID: user})
		}},
		{"task_views", func() (any, error) {
			return q.ExportEmployeeViews(ctx, db.ExportEmployeeViewsParams{OrganizationID: org, UserID: user})
		}},
		{"access_requests", func() (any, error) {
			return q.ExportEmployeeAccessRequests(ctx, db.ExportEmployeeAccessRequestsParams{OrganizationID: org, UserID: user})
		}},
		{"access_reviews", func() (any, error) {
			return q.ExportEmployeeAccessReviews(ctx, db.ExportEmployeeAccessReviewsParams{OrganizationID: org, UserID: user})
		}},
		{"chat_reviews", func() (any, error) {
			return q.ExportEmployeeChatReviews(ctx, db.ExportEmployeeChatReviewsParams{OrganizationID: org, UserID: user})
		}},
		{"break_glass", func() (any, error) {
			return q.ExportEmployeeBreakGlass(ctx, db.ExportEmployeeBreakGlassParams{OrganizationID: org, UserID: user})
		}},
		{"privacy_reads", func() (any, error) {
			return q.ExportEmployeePrivacyReads(ctx, db.ExportEmployeePrivacyReadsParams{OrganizationID: org, UserID: user})
		}},
	} {
		rows, e2 := e.read()
		if e2 != nil {
			return "", e2
		}
		if err = z.JSON(e.name+".json", rows); err != nil {
			return "", err
		}
	}
	for _, e := range []struct {
		name string
		rows io.Reader
	}{
		{"tasks", pages(func(after int64) ([]db.ExportEmployeeTasksRow, error) {
			return q.ExportEmployeeTasks(ctx, db.ExportEmployeeTasksParams{OrganizationID: org, UserID: user, AfterID: after, LimitCount: exportPage})
		}, func(v db.ExportEmployeeTasksRow) int64 { return v.ID })},
		{"comments", pages(func(after int64) ([]db.ExportEmployeeCommentsRow, error) {
			return q.ExportEmployeeComments(ctx, db.ExportEmployeeCommentsParams{OrganizationID: org, UserID: user, AfterID: after, LimitCount: exportPage})
		}, func(v db.ExportEmployeeCommentsRow) int64 { return v.ID })},
		{"wiki_pages", pages(func(after int64) ([]db.ExportEmployeePagesRow, error) {
			return q.ExportEmployeePages(ctx, db.ExportEmployeePagesParams{OrganizationID: org, UserID: user, AfterID: after, LimitCount: exportPage})
		}, func(v db.ExportEmployeePagesRow) int64 { return v.ID })},
		{"mentions", pages(func(after int64) ([]db.ExportEmployeeMentionsRow, error) {
			return q.ExportEmployeeMentions(ctx, db.ExportEmployeeMentionsParams{OrganizationID: org, UserID: user, AfterID: after, LimitCount: exportPage})
		}, func(v db.ExportEmployeeMentionsRow) int64 { return v.ID })},
		{"task_mentions", pages(func(after int64) ([]db.ExportEmployeeTaskMentionsRow, error) {
			return q.ExportEmployeeTaskMentions(ctx, db.ExportEmployeeTaskMentionsParams{OrganizationID: org, UserID: user, AfterID: after, LimitCount: exportPage})
		}, func(v db.ExportEmployeeTaskMentionsRow) int64 { return v.ID })},
		{"time_entries", pages(func(after int64) ([]db.ExportEmployeeTimeRow, error) {
			return q.ExportEmployeeTime(ctx, db.ExportEmployeeTimeParams{OrganizationID: org, UserID: user, AfterID: after, LimitCount: exportPage})
		}, func(v db.ExportEmployeeTimeRow) int64 { return v.ID })},
		{"chat_messages", pages(func(after int64) ([]db.ExportEmployeeChatRow, error) {
			return q.ExportEmployeeChat(ctx, db.ExportEmployeeChatParams{OrganizationID: org, UserID: user, AfterID: after, LimitCount: exportPage})
		}, func(v db.ExportEmployeeChatRow) int64 { return v.ID })},
		{"customer_messages", pages(func(after int64) ([]db.ExportEmployeeCustomerMessagesRow, error) {
			return q.ExportEmployeeCustomerMessages(ctx, db.ExportEmployeeCustomerMessagesParams{OrganizationID: org, UserID: user, AfterID: after, LimitCount: exportPage})
		}, func(v db.ExportEmployeeCustomerMessagesRow) int64 { return v.ID })},
		{"work_audit", pages(func(after int64) ([]db.ExportEmployeeAuditRow, error) {
			return q.ExportEmployeeAudit(ctx, db.ExportEmployeeAuditParams{OrganizationID: org, UserID: user, AfterID: after, LimitCount: exportPage})
		}, func(v db.ExportEmployeeAuditRow) int64 { return v.ID })},
		{"activity", pages(func(after int64) ([]db.ExportEmployeeActivityRow, error) {
			return q.ExportEmployeeActivity(ctx, db.ExportEmployeeActivityParams{OrganizationID: org, UserID: user, AfterID: after, LimitCount: exportPage})
		}, func(v db.ExportEmployeeActivityRow) int64 { return v.ID })},
	} {
		if err = z.Add(e.name+".json", e.rows); err != nil {
			return "", err
		}
	}

	files, err := q.ExportEmployeeFiles(ctx, db.ExportEmployeeFilesParams{OrganizationID: org, UserID: user})
	if err != nil {
		return "", err
	}
	manifest := make([]map[string]any, 0, len(files))
	for _, a := range files {
		body, _, e := s.Store.Download(ctx, a.ObjectKey)
		if e != nil {
			return "", e
		}
		e = z.Add("attachments/"+a.Uuid.String(), body)
		_ = body.Close()
		if e != nil {
			return "", e
		}
		manifest = append(manifest, map[string]any{"uuid": a.Uuid, "filename": a.Filename, "content_type": a.ContentType, "size_bytes": a.SizeBytes, "sha256": a.Sha256, "created_at": a.CreatedAt})
	}
	if err = z.JSON("attachments.json", manifest); err != nil {
		return "", err
	}
	return s.storeArchive(ctx, z, f, r.Uuid)
}

// pages reads a query page by page, by id, as one JSON array.
func pages[T any](fetch func(after int64) ([]T, error), id func(T) int64) io.Reader {
	return &pageReader[T]{fetch: fetch, id: id}
}

type pageReader[T any] struct {
	fetch   func(int64) ([]T, error)
	id      func(T) int64
	buf     bytes.Buffer
	after   int64
	started bool
	done    bool
}

func (p *pageReader[T]) Read(b []byte) (int, error) {
	for p.buf.Len() == 0 {
		if p.done {
			return 0, io.EOF
		}
		rows, err := p.fetch(p.after)
		if err != nil {
			return 0, err
		}
		if !p.started {
			p.buf.WriteByte('[')
		}
		for _, row := range rows {
			if p.started {
				p.buf.WriteByte(',')
			}
			p.started = true
			v, err := json.Marshal(row)
			if err != nil {
				return 0, err
			}
			p.buf.Write(v)
			p.after = p.id(row)
		}
		if len(rows) < exportPage {
			p.done = true
			p.buf.WriteByte(']')
		}
	}
	return p.buf.Read(b)
}

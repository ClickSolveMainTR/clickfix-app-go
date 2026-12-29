package usecase

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Limits of access requests; the database checks them too.
const (
	accessDay           = 24 * time.Hour
	minRequestReason    = 10
	maxRequestReason    = 500
	accessRequestLimit  = 20 // per person
	accessRequestWindow = time.Hour
)

// requestRoles can be asked for, the lower one first.
var requestRoles = []string{authz.Viewer, authz.Editor}

// AccessRequests lets people ask for temporary access to a project (TMS-62).
// Whoever may manage the members of the project decides, and an approval is an
// ordinary temporary membership: it ends like any other.
type AccessRequests struct {
	projects *Projects
	limiter  InviteLimiter
}

// NewAccessRequests builds the use case.
func NewAccessRequests(projects *Projects, limiter InviteLimiter) *AccessRequests {
	return &AccessRequests{projects: projects, limiter: limiter}
}

// Create asks for access. Whoever cannot see the project gets the same answer
// whether it is private, archived or does not exist.
func (s *AccessRequests) Create(ctx context.Context, org, user int64, project uuid.UUID, in model.AccessRequestInput) (model.AccessRequest, error) {
	var out model.AccessRequest
	if !slices.Contains(requestRoles, in.Role) {
		return out, invalid("role", "invalid", "one of "+strings.Join(requestRoles, ", "))
	}
	reason, err := reasonText(in.Reason, minRequestReason)
	if err != nil {
		return out, err
	}
	days, err := durationDays(in.DurationDays, int32(defaultAccess/accessDay))
	if err != nil {
		return out, err
	}
	if ok, _ := s.limiter.Allow(ctx, "work-access-request", strconv.FormatInt(org, 10)+":"+strconv.FormatInt(user, 10), accessRequestLimit, accessRequestWindow); !ok {
		return out, model.ErrRequestLimit
	}
	p, err := s.projects.q.GetWorkProjectByUUID(ctx, db.GetWorkProjectByUUIDParams{OrganizationID: org, Uuid: project})
	found := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	if found {
		if err := s.useful(ctx, org, user, p, in.Role, days); err != nil {
			return out, err
		}
	}
	var row db.WorkAccessRequest
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		if row, err = q.CreateWorkAccessRequest(ctx, db.CreateWorkAccessRequestParams{
			OrganizationID: org, ProjectUuid: project, ProjectID: pgtype.Int8{Int64: p.ID, Valid: found},
			UserID: user, Role: in.Role, DurationDays: days, Reason: reason,
		}); err != nil {
			return err
		}
		if err := enqueueRequest(ctx, q, events.WorkAccessRequestCreated, user, row); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, requestAudit(user, "created", row))
	})
	if err != nil {
		return out, mapRequestError(err)
	}
	return s.get(ctx, org, user, row.Uuid, nil)
}

// useful refuses a request that could not give the person anything. It says so
// only about a project they see. Temporary access may be asked for again while
// it ends sooner than the request would.
func (s *AccessRequests) useful(ctx context.Context, org, user int64, p db.WorkProject, role string, days int32) error {
	err := s.projects.allow(ctx, org, user, p.ID, authz.CanView)
	if errors.Is(err, model.ErrProjectNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if p.ArchivedAt.Valid {
		return model.ErrArchived
	}
	now, err := s.projects.q.WorkNow(ctx)
	if err != nil {
		return err
	}
	covered, err := s.projects.check.CheckUntil(ctx, org, authz.User(user), authz.RoleRelation(role), object(p.ID), now.Time.Add(time.Duration(days)*accessDay))
	if err != nil {
		return err
	}
	member, err := s.projects.q.GetWorkProjectMember(ctx, db.GetWorkProjectMemberParams{OrganizationID: org, ProjectID: p.ID, UserID: user})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	active := member.ExpiresAt.Valid && member.StartsAt.Time.Before(now.Time) && member.ExpiresAt.Time.After(now.Time)
	switch {
	case covered, active && roleRank(member.Role) > roleRank(role): // an approval does not lower the role
		return model.ErrAccessHeld
	case member.Role != "" && !member.ExpiresAt.Valid:
		return model.ErrPermanentAccess
	}
	return nil
}

// List returns requests, newest first: the caller's own, or those of others
// the caller may decide on.
func (s *AccessRequests) List(ctx context.Context, org, user int64, f model.AccessRequestFilter) ([]model.AccessRequest, int64, error) {
	var projects []int64 // nil: the caller's own
	if f.ToDecide {
		ids, err := s.projects.check.ListObjects(ctx, org, authz.User(user), authz.CanManageMembers, authz.TypeProject)
		if err != nil {
			return nil, 0, err
		}
		projects = append([]int64{}, ids...)
	}
	status := pgtype.Text{String: f.Status, Valid: f.Status != ""}
	out, err := s.list(ctx, db.ListWorkAccessRequestsParams{
		OrganizationID: org, UserID: user, ProjectIds: projects, Status: status, LimitCount: f.Limit, OffsetCount: f.Offset,
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.projects.q.CountWorkAccessRequests(ctx, db.CountWorkAccessRequestsParams{OrganizationID: org, UserID: user, ProjectIds: projects, Status: status})
	return out, total, err
}

func (s *AccessRequests) get(ctx context.Context, org, user int64, id uuid.UUID, projects []int64) (model.AccessRequest, error) {
	rows, err := s.list(ctx, db.ListWorkAccessRequestsParams{
		OrganizationID: org, UserID: user, ProjectIds: projects, Uuid: pgtype.UUID{Bytes: id, Valid: true}, LimitCount: 1,
	})
	if err != nil {
		return model.AccessRequest{}, err
	}
	if len(rows) == 0 {
		return model.AccessRequest{}, model.ErrRequestNotFound
	}
	return rows[0], nil
}

// list names the projects the caller sees at this moment.
func (s *AccessRequests) list(ctx context.Context, arg db.ListWorkAccessRequestsParams) ([]model.AccessRequest, error) {
	rows, err := s.projects.q.ListWorkAccessRequests(ctx, arg)
	if err != nil {
		return nil, err
	}
	visible, err := s.projects.check.ListObjects(ctx, arg.OrganizationID, authz.User(arg.UserID), authz.CanView, authz.TypeProject)
	if err != nil {
		return nil, err
	}
	out := make([]model.AccessRequest, 0, len(rows))
	for _, r := range rows {
		q := r.WorkAccessRequest
		item := model.AccessRequest{
			UUID: q.Uuid, ProjectUUID: q.ProjectUuid, User: model.AccessRequestPerson{UUID: r.UserUuid, Name: r.UserName, Surname: r.UserSurname},
			Role: q.Role, DurationDays: q.DurationDays, Reason: q.Reason, Status: q.Status, CreatedAt: q.CreatedAt.Time.UTC(),
			DecidedAt: timePtr(q.DecidedAt), DecisionReason: textPtr(q.DecisionReason), GrantedRole: textPtr(q.GrantedRole), ExpiresAt: timePtr(q.ExpiresAt),
		}
		if q.ProjectID.Valid && slices.Contains(visible, q.ProjectID.Int64) {
			item.Project = &model.AccessRequestProject{Key: r.ProjectKey, Name: r.ProjectName}
		}
		out = append(out, item)
	}
	return out, nil
}

// open returns a pending request the caller may decide on.
func (s *AccessRequests) open(ctx context.Context, org, user int64, id uuid.UUID) (db.GetWorkAccessRequestRow, error) {
	r, err := s.projects.q.GetWorkAccessRequest(ctx, db.GetWorkAccessRequestParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, model.ErrRequestNotFound
	}
	if err != nil {
		return r, err
	}
	q := r.WorkAccessRequest
	if q.UserID == user {
		return r, model.ErrRequestForbidden
	}
	if !q.ProjectID.Valid {
		return r, model.ErrRequestNotFound
	}
	ok, err := s.projects.check.Check(ctx, org, authz.User(user), authz.CanManageMembers, object(q.ProjectID.Int64))
	switch {
	case err != nil:
		return r, err
	case !ok:
		return r, model.ErrRequestNotFound
	case q.Status != model.RequestPending:
		return r, model.ErrRequestDecided
	}
	return r, nil
}

// Approve makes the person a temporary member, counted from now. The rules of
// giving access hold: nobody gives a role or a time they do not have. An
// approval never takes away from the temporary access the person has.
func (s *AccessRequests) Approve(ctx context.Context, org, user int64, id uuid.UUID, in model.AccessApproval) (model.AccessRequest, authz.Window, error) {
	var out model.AccessRequest
	r, err := s.open(ctx, org, user, id)
	if err != nil {
		return out, authz.Window{}, err
	}
	req := r.WorkAccessRequest
	role := req.Role
	if in.Role != nil {
		role = *in.Role
		if !slices.Contains(requestRoles, role) || roleRank(role) > roleRank(req.Role) {
			return out, authz.Window{}, invalid("role", "invalid", "the role asked for, or a lower one")
		}
	}
	days, err := durationDays(in.DurationDays, req.DurationDays)
	if err != nil {
		return out, authz.Window{}, err
	}
	now, err := s.projects.q.WorkNow(ctx)
	if err != nil {
		return out, authz.Window{}, err
	}
	ends := now.Time.Add(time.Duration(days) * accessDay)
	w, err := windowAt(now.Time, model.Temporary{ExpiresAt: &ends})
	if err != nil {
		return out, w, err
	}
	_, err = s.projects.changeMember(ctx, org, user, req.ProjectUuid, r.UserUuid, role, w, func(q *db.Queries, cur db.GetWorkProjectMemberRow) ([]audit.Entry, error) {
		if cur.ExpiresAt.Valid && cur.ExpiresAt.Time.After(now.Time) {
			if roleRank(cur.Role) > roleRank(role) {
				return nil, invalid("role", "lowers", "the person has a higher temporary role now")
			}
			if cur.ExpiresAt.Time.After(w.ExpiresAt) {
				return nil, invalid("duration_days", "shortens", "the person's temporary access lasts longer than this")
			}
		}
		_, expires := timestamps(w)
		done, err := s.decide(ctx, q, user, req, db.DecideWorkAccessRequestParams{
			Status: model.RequestApproved, GrantedRole: pgtype.Text{String: role, Valid: true}, ExpiresAt: expires,
		})
		if err != nil {
			return nil, err
		}
		return []audit.Entry{requestAudit(user, model.RequestApproved, done)}, nil
	})
	if err != nil {
		return out, w, err
	}
	out, err = s.get(ctx, org, user, id, []int64{req.ProjectID.Int64})
	return out, w, err
}

// Reject refuses a request with a reason.
func (s *AccessRequests) Reject(ctx context.Context, org, user int64, id uuid.UUID, in model.AccessRejection) (model.AccessRequest, error) {
	reason, err := reasonText(in.Reason, 1)
	if err != nil {
		return model.AccessRequest{}, err
	}
	r, err := s.open(ctx, org, user, id)
	if err != nil {
		return model.AccessRequest{}, err
	}
	if err := s.close(ctx, user, r.WorkAccessRequest, db.DecideWorkAccessRequestParams{
		Status: model.RequestRejected, DecisionReason: pgtype.Text{String: reason, Valid: true},
	}); err != nil {
		return model.AccessRequest{}, err
	}
	return s.get(ctx, org, user, id, []int64{r.WorkAccessRequest.ProjectID.Int64})
}

// Cancel takes the caller's own request back.
func (s *AccessRequests) Cancel(ctx context.Context, org, user int64, id uuid.UUID) (model.AccessRequest, error) {
	r, err := s.projects.q.GetWorkAccessRequest(ctx, db.GetWorkAccessRequestParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && r.WorkAccessRequest.UserID != user {
		return model.AccessRequest{}, model.ErrRequestNotFound
	}
	if err != nil {
		return model.AccessRequest{}, err
	}
	if err := s.close(ctx, user, r.WorkAccessRequest, db.DecideWorkAccessRequestParams{Status: model.RequestCancelled}); err != nil {
		return model.AccessRequest{}, err
	}
	return s.get(ctx, org, user, id, nil)
}

// close ends a request without giving access.
func (s *AccessRequests) close(ctx context.Context, user int64, req db.WorkAccessRequest, arg db.DecideWorkAccessRequestParams) error {
	return s.projects.withTx(ctx, func(q *db.Queries) error {
		row, err := s.decide(ctx, q, user, req, arg)
		if err != nil {
			return err
		}
		return audit.Append(ctx, q, req.OrganizationID, requestAudit(user, arg.Status, row))
	})
}

// decide saves the decision and its event. The caller writes the audit entry
// last.
func (s *AccessRequests) decide(ctx context.Context, q *db.Queries, user int64, req db.WorkAccessRequest, arg db.DecideWorkAccessRequestParams) (db.WorkAccessRequest, error) {
	arg.OrganizationID, arg.ID, arg.DecidedBy = req.OrganizationID, req.ID, user
	row, err := q.DecideWorkAccessRequest(ctx, arg)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, model.ErrRequestDecided
	}
	if err != nil {
		return row, err
	}
	event := map[string]string{
		model.RequestApproved:  events.WorkAccessRequestApproved,
		model.RequestRejected:  events.WorkAccessRequestRejected,
		model.RequestCancelled: events.WorkAccessRequestCancelled,
	}[arg.Status]
	return row, enqueueRequest(ctx, q, event, user, row)
}

func enqueueRequest(ctx context.Context, q *db.Queries, name string, user int64, r db.WorkAccessRequest) error {
	ev, err := events.NewDomain(name, r.OrganizationID, events.WorkPayload{EntityUUID: r.Uuid})
	if err != nil {
		return err
	}
	return outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_access_request", &r.ID, &r.Uuid).WithActor(user))
}

func requestAudit(user int64, action string, r db.WorkAccessRequest) audit.Entry {
	return RequestAudit(user, action, r.Uuid, RequestPayload(model.AccessRequest{
		ProjectUUID: r.ProjectUuid, Role: r.Role, DurationDays: r.DurationDays, GrantedRole: textPtr(r.GrantedRole), ExpiresAt: timePtr(r.ExpiresAt),
	}))
}

// RequestPayload is what the audit logs say about a request: what was asked
// for, or once approved what was given.
func RequestPayload(r model.AccessRequest) map[string]any {
	if r.GrantedRole != nil && r.ExpiresAt != nil {
		return map[string]any{"project_uuid": r.ProjectUUID.String(), "role": *r.GrantedRole, "expires_at": *r.ExpiresAt}
	}
	return map[string]any{"project_uuid": r.ProjectUUID.String(), "role": r.Role, "duration_days": r.DurationDays}
}

// RequestAudit is the audit entry of a change of a request. The reasons are
// never in it: the log cannot be cleaned.
func RequestAudit(user int64, action string, id uuid.UUID, payload map[string]any) audit.Entry {
	return audit.Entry{Actor: audit.User(user), Action: model.AccessRequestResource + "." + action, Resource: model.AccessRequestResource, ResourceUUID: id, Payload: payload}
}

func roleRank(role string) int { return slices.Index(projectRoles, role) }

// reasonText trims a reason and checks its length.
func reasonText(raw string, minimum int) (string, error) {
	reason := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(reason); n < minimum {
		return "", invalid("reason", "too_short", "at least "+strconv.Itoa(minimum)+" characters")
	} else if n > maxRequestReason {
		return "", invalid("reason", "too_long", "at most 500 characters")
	}
	return reason, nil
}

func durationDays(in *int, otherwise int32) (int32, error) {
	if in == nil {
		return otherwise, nil
	}
	if *in < 1 || *in > int(maxAccess/accessDay) {
		return 0, invalid("duration_days", "invalid", "must be between 1 and 30")
	}
	return int32(*in), nil // #nosec G115 -- at most 30
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func mapRequestError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.ConstraintName {
		case "uq_work_access_requests_pending":
			return model.ErrRequestPending
		case "fk_work_access_requests_member": // support staff
			return model.ErrRequestForbidden
		}
	}
	return err
}

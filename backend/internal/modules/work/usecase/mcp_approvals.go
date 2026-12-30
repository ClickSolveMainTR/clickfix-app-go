package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/capability"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// mcpPendingHours is how long an MCP request waits for a decision; an
// approval lasts one hour from the decision (the database sets both).
const mcpPendingHours = 24

// MCPApprovals is the work side of the MCP tools (TMS-65, TMS-66, TMS-70):
// the authz Check of every tool call, the panel approvals of sensitive tools
// and private projects, and the record of every call in the work audit log.
//
// Approvals are decided by the person whose connection asked, in their own
// panel session: the point is that a person, not the model, confirms. They
// are bound to that person, the project, the exact arguments and the token
// family of the connection.
type MCPApprovals struct {
	pool  *pgxpool.Pool
	q     *db.Queries
	check authz.Checker
}

// NewMCPApprovals builds the use case.
func NewMCPApprovals(pool *pgxpool.Pool, q *db.Queries, check authz.Checker) *MCPApprovals {
	return &MCPApprovals{pool: pool, q: q, check: check}
}

// MCPCall is who calls a tool: the organization, the user and the
// connection.
type MCPCall struct {
	Org, User  int64
	Connection capability.Connection
}

// MCPProject is a project a tool call is about.
type MCPProject struct {
	ID       int64
	UUID     uuid.UUID
	Key      string
	Name     string
	Private  bool
	Archived bool
}

// Ref is the project as the approvals show it.
func (p MCPProject) Ref() *model.ProjectRef {
	return &model.ProjectRef{UUID: p.UUID, Key: p.Key, Name: p.Name}
}

// Project returns the project of the organization when the user has the
// relation on it (authz Check: can_view, can_edit, can_manage...). A project
// of another organization, an unknown one and one the user may not touch get
// the same ErrMCPProjectHidden.
func (s *MCPApprovals) Project(ctx context.Context, c MCPCall, id uuid.UUID, relation string) (MCPProject, error) {
	row, err := s.q.GetWorkProjectByUUID(ctx, db.GetWorkProjectByUUIDParams{OrganizationID: c.Org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return MCPProject{}, model.ErrMCPProjectHidden
	}
	if err != nil {
		return MCPProject{}, err
	}
	return s.checked(ctx, c, row, relation)
}

func (s *MCPApprovals) checked(ctx context.Context, c MCPCall, row db.WorkProject, relation string) (MCPProject, error) {
	ok, err := s.check.Check(ctx, c.Org, authz.User(c.User), relation, object(row.ID))
	if err != nil {
		return MCPProject{}, err
	}
	if !ok {
		return MCPProject{}, model.ErrMCPProjectHidden
	}
	return MCPProject{ID: row.ID, UUID: row.Uuid, Key: row.Key, Name: row.Name, Private: row.Privacy == private, Archived: row.ArchivedAt.Valid}, nil
}

// MCP object kinds ProjectOf knows (TMS-67).
const (
	MCPTask          = "task"
	MCPSprint        = "sprint"
	MCPMilestone     = "milestone"
	MCPGoal          = "goal"
	MCPPage          = "page"
	MCPChannel       = "channel"
	MCPRequest       = "request"
	MCPAccessRequest = "access_request"
)

// ProjectOf returns the project a work object stands in, checked like
// Project (the user's relation on it), or nil when the object stands outside
// projects: then the route decides alone. An object of another organization
// and an unknown one get ErrMCPProjectHidden, like a project the user may not
// touch.
func (s *MCPApprovals) ProjectOf(ctx context.Context, c MCPCall, kind string, id uuid.UUID, relation string) (*MCPProject, error) {
	project, err := s.q.WorkMCPObjectProject(ctx, db.WorkMCPObjectProjectParams{Kind: kind, OrganizationID: c.Org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, model.ErrMCPProjectHidden
	}
	if err != nil || project == 0 {
		return nil, err
	}
	row, err := s.q.GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: c.Org, ID: project})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, model.ErrMCPProjectHidden
	}
	if err != nil {
		return nil, err
	}
	out, err := s.checked(ctx, c, row, relation)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// PrivateAccess returns until when the connection may read the private
// project, or nil when no approval is open.
func (s *MCPApprovals) PrivateAccess(ctx context.Context, c MCPCall, project int64) (*time.Time, error) {
	row, err := s.q.WorkMCPPrivateAccess(ctx, db.WorkMCPPrivateAccessParams{
		OrganizationID: c.Org, RequestedBy: c.User, ProjectID: int8Of(project), TokenFamily: c.Connection.TokenFamily,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	at := row.ExpiresAt.Time.UTC()
	return &at, nil
}

// RequestPrivateAccess asks the panel to open a private project to the
// connection for an hour. A pending request of the same connection is reused.
func (s *MCPApprovals) RequestPrivateAccess(ctx context.Context, c MCPCall, p MCPProject) (model.MCPApproval, error) {
	args := map[string]any{"project_uuid": p.UUID.String()}
	out, _, err := s.request(ctx, c, model.MCPPrivateProject, "work_private_access_request", &p, args)
	return out, err
}

// UseSensitive lets a sensitive tool run: with an approved, unexpired
// approval of exactly this call it marks that approval used and returns nil.
// Otherwise it opens (or reuses) a pending request and returns it with
// ErrMCPApprovalRequired.
func (s *MCPApprovals) UseSensitive(ctx context.Context, c MCPCall, tool string, p *MCPProject, args map[string]any) (model.MCPApproval, error) {
	hash, err := argumentsHash(args)
	if err != nil {
		return model.MCPApproval{}, err
	}
	var used *db.WorkMcpApproval
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.UseWorkMCPApproval(ctx, db.UseWorkMCPApprovalParams{
			OrganizationID: c.Org, RequestedBy: c.User, ProjectID: projectID(p), Tool: tool, ArgumentsHash: hash, TokenFamily: c.Connection.TokenFamily,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		used = &row
		return changedMCPApproval(ctx, q, c.User, model.MCPApprovalUsed, row)
	})
	if err != nil {
		return model.MCPApproval{}, err
	}
	if used != nil {
		return s.get(ctx, c.Org, c.User, used.Uuid)
	}
	out, _, err := s.request(ctx, c, model.MCPSensitiveTool, tool, p, args)
	if err != nil {
		return out, err
	}
	return out, model.ErrMCPApprovalRequired
}

// request opens a pending request, or returns the one that waits already.
func (s *MCPApprovals) request(ctx context.Context, c MCPCall, kind, tool string, p *MCPProject, args map[string]any) (model.MCPApproval, bool, error) {
	hash, err := argumentsHash(args)
	if err != nil {
		return model.MCPApproval{}, false, err
	}
	shown, err := json.Marshal(activity.Scrub(args))
	if err != nil {
		return model.MCPApproval{}, false, err
	}
	var id uuid.UUID
	created := false
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.ExpireWorkMCPApprovals(ctx, db.ExpireWorkMCPApprovalsParams{OrganizationID: c.Org, RequestedBy: c.User}); err != nil {
			return err
		}
		row, err := q.CreateWorkMCPApproval(ctx, db.CreateWorkMCPApprovalParams{
			OrganizationID: c.Org, Kind: kind, ProjectID: projectID(p), Tool: tool, ArgumentsHash: hash, Arguments: shown,
			RequestedBy: c.User, TokenFamily: c.Connection.TokenFamily, GrantUuid: c.Connection.GrantUUID, PendingHours: mcpPendingHours,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			row, err = q.GetPendingWorkMCPApproval(ctx, db.GetPendingWorkMCPApprovalParams{
				OrganizationID: c.Org, RequestedBy: c.User, Kind: kind, ProjectID: projectID(p), Tool: tool, ArgumentsHash: hash, TokenFamily: c.Connection.TokenFamily,
			})
			if err != nil {
				return err
			}
			id = row.Uuid
			return nil
		}
		if err != nil {
			return err
		}
		id, created = row.Uuid, true
		return changedMCPApproval(ctx, q, c.User, model.MCPApprovalPending, row)
	})
	if err != nil {
		return model.MCPApproval{}, false, err
	}
	out, err := s.get(ctx, c.Org, c.User, id)
	return out, created, err
}

// RecordToolCall writes one MCP tool call to the work audit log (TMS-65):
// allowed, refused, waiting for an approval or failed. The caller marks the
// context as MCP, so the client is mcp.
func (s *MCPApprovals) RecordToolCall(ctx context.Context, r capability.CallRecord) error {
	payload := map[string]any{
		"tool": r.Tool, "result": r.Outcome, "grant_uuid": r.Connection.GrantUUID.String(),
		"client_id": r.Connection.ClientID, "arguments": r.Arguments, "duration_ms": r.DurationMS,
	}
	if r.Code != "" {
		payload["code"] = r.Code
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return audit.Append(ctx, s.q.WithTx(tx), r.OrgID, audit.Entry{
			Actor: audit.User(r.UserID), Action: model.MCPResource + ".tool_called", Resource: model.MCPResource,
			ResourceUUID: r.Connection.GrantUUID, Payload: payload,
		})
	})
}

// List returns the caller's own requests, newest first.
func (s *MCPApprovals) List(ctx context.Context, org, user int64, f model.MCPApprovalFilter) ([]model.MCPApproval, int64, error) {
	state := pgtype.Text{String: f.Status, Valid: f.Status != ""}
	rows, err := s.q.ListWorkMCPApprovals(ctx, db.ListWorkMCPApprovalsParams{OrganizationID: org, RequestedBy: user, State: state, LimitCount: f.Limit, OffsetCount: f.Offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkMCPApprovals(ctx, db.CountWorkMCPApprovalsParams{OrganizationID: org, RequestedBy: user, State: state})
	out := make([]model.MCPApproval, 0, len(rows))
	for _, r := range rows {
		out = append(out, mcpApproval(r))
	}
	return out, total, err
}

func (s *MCPApprovals) get(ctx context.Context, org, user int64, id uuid.UUID) (model.MCPApproval, error) {
	return getMCPApproval(ctx, s.q, org, user, id)
}

func getMCPApproval(ctx context.Context, q *db.Queries, org, user int64, id uuid.UUID) (model.MCPApproval, error) {
	row, err := findMCPApproval(ctx, q, org, user, id)
	if err != nil {
		return model.MCPApproval{}, err
	}
	return mcpApproval(row), nil
}

// findMCPApproval finds one of the user's own requests: somebody else's is
// not found.
func findMCPApproval(ctx context.Context, q *db.Queries, org, user int64, id uuid.UUID) (db.ListWorkMCPApprovalsRow, error) {
	rows, err := q.ListWorkMCPApprovals(ctx, db.ListWorkMCPApprovalsParams{OrganizationID: org, RequestedBy: user, Uuid: pgtype.UUID{Bytes: id, Valid: true}, LimitCount: 1})
	if err != nil {
		return db.ListWorkMCPApprovalsRow{}, err
	}
	if len(rows) == 0 {
		return db.ListWorkMCPApprovalsRow{}, model.ErrMCPApprovalNotFound
	}
	return rows[0], nil
}

// Approve lets the request through from now: a sensitive tool once within the
// hour, a private project for the hour. Only the person who asked decides;
// the routes keep integrations, support staff and sessions of another person
// out.
func (s *MCPApprovals) Approve(ctx context.Context, org, user int64, id uuid.UUID) (model.MCPApproval, error) {
	return s.decide(ctx, org, user, id, model.MCPApprovalApproved, "")
}

// Reject refuses the request, with an optional reason.
func (s *MCPApprovals) Reject(ctx context.Context, org, user int64, id uuid.UUID, in model.MCPApprovalRejection) (model.MCPApproval, error) {
	reason := ""
	if in.Reason != "" {
		var err error
		if reason, err = reasonText(in.Reason, 1); err != nil {
			return model.MCPApproval{}, err
		}
	}
	return s.decide(ctx, org, user, id, model.MCPApprovalRejected, reason)
}

func (s *MCPApprovals) decide(ctx context.Context, org, user int64, id uuid.UUID, status, reason string) (model.MCPApproval, error) {
	var out model.MCPApproval
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		current, err := findMCPApproval(ctx, q, org, user, id)
		if err != nil {
			return err
		}
		if current.State != model.MCPApprovalPending {
			return model.ErrMCPApprovalDecided
		}
		row, err := q.DecideWorkMCPApproval(ctx, db.DecideWorkMCPApprovalParams{
			OrganizationID: org, ID: current.WorkMcpApproval.ID, Status: status, DecidedBy: user,
			DecisionReason: pgtype.Text{String: reason, Valid: reason != ""},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrMCPApprovalDecided
		}
		if err != nil {
			return err
		}
		if err := changedMCPApproval(ctx, q, user, status, row); err != nil {
			return err
		}
		out, err = getMCPApproval(ctx, q, org, user, id)
		return err
	})
	return out, err
}

// changedMCPApproval writes the event and the audit entry of a change.
func changedMCPApproval(ctx context.Context, q *db.Queries, user int64, status string, row db.WorkMcpApproval) error {
	names := map[string][2]string{
		model.MCPApprovalPending:  {events.WorkMCPApprovalRequested, "requested"},
		model.MCPApprovalApproved: {events.WorkMCPApprovalApproved, "approved"},
		model.MCPApprovalRejected: {events.WorkMCPApprovalRejected, "rejected"},
		model.MCPApprovalUsed:     {events.WorkMCPApprovalUsed, "used"},
	}[status]
	event, action := names[0], names[1]
	ev, err := events.NewDomain(event, row.OrganizationID, events.WorkPayload{EntityUUID: row.Uuid})
	if err != nil {
		return err
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_mcp_approval", &row.ID, &row.Uuid).WithActor(user)); err != nil {
		return err
	}
	return audit.Append(ctx, q, row.OrganizationID, MCPApprovalAudit(user, action, row.Uuid, row.Kind, row.Tool))
}

// MCPApprovalAudit is the audit entry of a change; the panel's activity
// record carries the same. The arguments are not in it (they may name
// people); the kind and the tool are.
func MCPApprovalAudit(user int64, action string, id uuid.UUID, kind, tool string) audit.Entry {
	return audit.Entry{
		Actor: audit.User(user), Action: model.MCPApprovalResource + "." + action, Resource: model.MCPApprovalResource, ResourceUUID: id,
		Payload: map[string]any{"kind": kind, "tool": tool},
	}
}

func mcpApproval(r db.ListWorkMCPApprovalsRow) model.MCPApproval {
	a := r.WorkMcpApproval
	out := model.MCPApproval{
		UUID: a.Uuid, Kind: a.Kind, Tool: a.Tool, Arguments: map[string]any{}, ClientName: r.ClientName, Status: r.State,
		CreatedAt: a.CreatedAt.Time.UTC(), DecidedAt: timePtr(a.DecidedAt), DecisionReason: textPtr(a.DecisionReason),
		ExpiresAt: a.ExpiresAt.Time.UTC(), UsedAt: timePtr(a.UsedAt),
	}
	_ = json.Unmarshal(a.Arguments, &out.Arguments)
	if r.ProjectUuid.Valid {
		out.Project = &model.ProjectRef{UUID: r.ProjectUuid.Bytes, Key: r.ProjectKey, Name: r.ProjectName}
	}
	return out
}

// argumentsHash binds an approval to exactly these arguments: encoding/json
// writes map keys in order, so equal arguments give equal bytes.
func argumentsHash(args map[string]any) ([]byte, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}

func projectID(p *MCPProject) pgtype.Int8 {
	if p == nil {
		return pgtype.Int8{}
	}
	return int8Of(p.ID)
}

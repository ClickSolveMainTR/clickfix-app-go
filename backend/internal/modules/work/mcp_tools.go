package work

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/capability"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
)

// MCP scopes of the work tools (mcpauth/model.ScopeWorkRead, ScopeWorkWrite;
// repeated here so work does not import the OAuth server).
const (
	scopeWorkRead  = "work:read"
	scopeWorkWrite = "work:write"
)

// MCPApprovalsPath is the panel page where MCP requests are decided.
const MCPApprovalsPath = "/work/approvals"

// MCPCapabilities are the work management tools of the MCP server (TMS-65,
// TMS-66, TMS-70). Every tool
//   - needs tenant.work.access (the catalog) and its OAuth scope, work:read
//     or work:write (the token): the intersection of the two,
//   - checks the user's relation on the project itself (authz Check) before
//     it reads or changes anything, besides the /v1 route it calls,
//   - is written to the work audit log by the MCP server (RecordToolCall).
//
// Private projects show only their name and "privacy level high" until the
// person approves access for this connection in the panel; sensitive tools
// (inviting a customer, changing a role, removing a member) run only once
// per panel approval. Customer text comes back marked untrusted.
func MCPCapabilities(approvals *usecase.MCPApprovals) []*capability.Capability {
	t := &mcpTools{approvals: approvals}
	mcp := []string{capability.SurfaceMCP}
	return []*capability.Capability{
		{
			Name: "work.projects.list", MCPName: "work_projects_list", Module: "work", Surfaces: mcp,
			Title:       capability.T("İş projelerini listele", "List work projects"),
			Description: "Lists the work management projects the user can see (q searches key and name). Private projects show only their name and privacy level until the user approves access in the panel.",
			Permission:  rbac.PermTenantWorkAccess, Scope: scopeWorkRead, Kind: capability.Read,
			Input: capability.Object(nil, capability.Paged(map[string]any{"q": capability.Text(200, "Search text")})),
			Run:   t.projects,
		},
		{
			Name: "work.projects.get", MCPName: "work_project_get", Module: "work", Surfaces: mcp,
			Title:       capability.T("İş projesini getir", "Get a work project"),
			Description: "Returns one work project. A private project returns only its name and privacy level high unless the user approved access for this connection in the panel (see work_private_access_request).",
			Permission:  rbac.PermTenantWorkAccess, Scope: scopeWorkRead, Kind: capability.Read,
			Input: capability.Object([]string{"project_uuid"}, map[string]any{"project_uuid": capability.UUID("Project")}),
			Run:   t.project,
		},
		{
			Name: "work.projects.tasks", MCPName: "work_project_tasks_list", Module: "work", Surfaces: mcp,
			Title:       capability.T("Proje görevlerini listele", "List project tasks"),
			Description: "Lists the tasks of a work project (q searches the title). Private projects need an approval in the panel first.",
			Permission:  rbac.PermTenantWorkAccess, Scope: scopeWorkRead, Kind: capability.Read,
			Input: capability.Object([]string{"project_uuid"}, capability.Paged(map[string]any{
				"project_uuid": capability.UUID("Project"), "q": capability.Text(200, "Search text"),
			})),
			Run: t.tasks,
		},
		{
			Name: "work.requests.get", MCPName: "work_request_get", Module: "work", Surfaces: mcp,
			Title:       capability.T("Müşteri talebini getir", "Get a customer request"),
			Description: "Returns a customer request of a work project with its latest messages (request_uuid is the conversation uuid). Text written by the customer comes back marked untrusted.",
			Permission:  rbac.PermTenantWorkAccess, Scope: scopeWorkRead, Kind: capability.Read, FullText: true,
			Input: capability.Object([]string{"request_uuid"}, map[string]any{"request_uuid": capability.UUID("Request (conversation)")}),
			Run:   t.request,
		},
		{
			// A read tool although it writes a request row: it changes no
			// work data, and only the panel can open the project.
			Name: "work.private_access.request", MCPName: "work_private_access_request", Module: "work", Surfaces: mcp,
			Title:       capability.T("Gizli proje erişimi iste", "Ask for private project access"),
			Description: "Asks the user to open a private project to this connection for one hour. The user approves it in the ClickFix panel (Work > Approvals); the tool cannot approve it. Call it once and tell the user where to approve.",
			Permission:  rbac.PermTenantWorkAccess, Scope: scopeWorkRead, Kind: capability.Read,
			Input: capability.Object([]string{"project_uuid"}, map[string]any{"project_uuid": capability.UUID("Private project")}),
			Run:   t.requestPrivate,
		},
		{
			Name: "work.customers.invite", MCPName: "work_project_customer_invite", Module: "work", Surfaces: mcp,
			Title:       capability.T("Projeye müşteri davet et", "Invite a customer to a project"),
			Description: "Invites a customer e-mail address to the project's portal and sends the invitation e-mail. Sensitive: runs only after the user approves this exact call in the panel; the first call returns APPROVAL_REQUIRED.",
			Permission:  rbac.PermTenantWorkAccess, Scope: scopeWorkWrite, Sensitive: true, Kind: capability.Write,
			Input: capability.Object([]string{"project_uuid", "email"}, map[string]any{
				"project_uuid": capability.UUID("Project"),
				"email":        map[string]any{"type": "string", "format": "email", "maxLength": 254, "description": "Customer e-mail"},
				"role":         capability.Enum(model.PortalRoleOwn, model.PortalRoleAll),
			}),
			Apply: t.invite,
		},
		{
			Name: "work.members.set_role", MCPName: "work_project_member_set_role", Module: "work", Surfaces: mcp,
			Title:       capability.T("Proje üyesinin rolünü değiştir", "Change a project member's role"),
			Description: "Adds a member to the project or changes their role (viewer, editor, manager). Sensitive: runs only after the user approves this exact call in the panel.",
			Permission:  rbac.PermTenantWorkAccess, Scope: scopeWorkWrite, Sensitive: true, Kind: capability.Write,
			Input: capability.Object([]string{"project_uuid", "user_uuid", "role"}, map[string]any{
				"project_uuid": capability.UUID("Project"), "user_uuid": capability.UUID("Member"),
				"role": capability.Enum(authz.Viewer, authz.Editor, authz.Manager),
			}),
			Apply: t.setRole,
		},
		{
			Name: "work.members.remove", MCPName: "work_project_member_remove", Module: "work", Surfaces: mcp,
			Title:       capability.T("Proje üyesini çıkar", "Remove a project member"),
			Description: "Removes a member from the project. Sensitive: runs only after the user approves this exact call in the panel.",
			Permission:  rbac.PermTenantWorkAccess, Scope: scopeWorkWrite, Sensitive: true, Kind: capability.Write,
			Input: capability.Object([]string{"project_uuid", "user_uuid"}, map[string]any{
				"project_uuid": capability.UUID("Project"), "user_uuid": capability.UUID("Member"),
			}),
			Apply: t.removeMember,
		},
	}
}

type mcpTools struct{ approvals *usecase.MCPApprovals }

var errNoConnection = errors.New("work: MCP tools run only on an MCP connection")

func mcpCall(e capability.Exec) (usecase.MCPCall, error) {
	if e.Connection == nil || e.Connection.TokenFamily == uuid.Nil {
		return usecase.MCPCall{}, errNoConnection
	}
	return usecase.MCPCall{Org: e.OrgID, User: e.UserID, Connection: *e.Connection}, nil
}

// project loads the project with the user's relation on it (authz Check).
func (t *mcpTools) load(ctx context.Context, e capability.Exec, p capability.Params, relation string) (usecase.MCPCall, usecase.MCPProject, error) {
	c, err := mcpCall(e)
	if err != nil {
		return c, usecase.MCPProject{}, err
	}
	id, err := uuid.Parse(str(p, "project_uuid"))
	if err != nil {
		return c, usecase.MCPProject{}, capability.Invalid("project_uuid must be a UUID")
	}
	pr, err := t.approvals.Project(ctx, c, id, relation)
	return c, pr, toolError(err)
}

// readable loads a project for reading: nil withheld means its content may
// be returned; else withheld is the whole answer (TMS-70).
func (t *mcpTools) readable(ctx context.Context, e capability.Exec, p capability.Params) (usecase.MCPProject, map[string]any, error) {
	c, pr, err := t.load(ctx, e, p, authz.CanView)
	if err != nil || !pr.Private {
		return pr, nil, err
	}
	until, err := t.approvals.PrivateAccess(ctx, c, pr.ID)
	if err != nil || until != nil {
		return pr, nil, err
	}
	return pr, withheld(pr), nil
}

// withheld is the answer about a private project without an approval: the
// name and that its privacy level is high, nothing else.
func withheld(pr usecase.MCPProject) map[string]any {
	return map[string]any{
		"project":          map[string]any{"uuid": pr.UUID, "name": pr.Name},
		"privacy":          "private",
		"privacy_level":    "high",
		"content_withheld": true,
		"message": "The privacy level of this project is high: its content is not shown to MCP clients without approval. " +
			"Call work_private_access_request and ask the user to approve it in the ClickFix panel at " + MCPApprovalsPath + "; access then lasts one hour.",
	}
}

func (t *mcpTools) projects(ctx context.Context, e capability.Exec, p capability.Params) (capability.Result, error) {
	c, err := mcpCall(e)
	if err != nil {
		return capability.Result{}, err
	}
	var page struct {
		Items  []map[string]any `json:"items"`
		Total  int64            `json:"total"`
		Limit  int              `json:"limit"`
		Offset int              `json:"offset"`
	}
	if err := get(ctx, e, "/v1/work/projects", p, &page, "q", "limit", "offset"); err != nil {
		return capability.Result{}, err
	}
	for i, item := range page.Items {
		if item["privacy"] != "private" {
			continue
		}
		id, _ := uuid.Parse(str(item, "uuid"))
		pr, err := t.approvals.Project(ctx, c, id, authz.CanView)
		if errors.Is(err, model.ErrMCPProjectHidden) {
			page.Items[i] = map[string]any{"uuid": item["uuid"], "name": item["name"], "privacy": "private", "privacy_level": "high", "content_withheld": true}
			continue
		}
		if err != nil {
			return capability.Result{}, err
		}
		until, err := t.approvals.PrivateAccess(ctx, c, pr.ID)
		if err != nil {
			return capability.Result{}, err
		}
		if until == nil {
			page.Items[i] = map[string]any{"uuid": item["uuid"], "name": item["name"], "privacy": "private", "privacy_level": "high", "content_withheld": true}
		}
	}
	return capability.Result{Summary: strconv.Itoa(len(page.Items)) + " projects", Data: page}, nil
}

func (t *mcpTools) project(ctx context.Context, e capability.Exec, p capability.Params) (capability.Result, error) {
	pr, hidden, err := t.readable(ctx, e, p)
	if err != nil || hidden != nil {
		return capability.Result{Summary: pr.Name, Data: hidden}, err
	}
	var out map[string]any
	if err := get(ctx, e, "/v1/work/projects/"+pr.UUID.String(), nil, &out); err != nil {
		return capability.Result{}, err
	}
	return capability.Result{Summary: pr.Name, Data: out}, nil
}

func (t *mcpTools) tasks(ctx context.Context, e capability.Exec, p capability.Params) (capability.Result, error) {
	pr, hidden, err := t.readable(ctx, e, p)
	if err != nil || hidden != nil {
		return capability.Result{Summary: pr.Name, Data: hidden}, err
	}
	var out map[string]any
	if err := get(ctx, e, "/v1/work/projects/"+pr.UUID.String()+"/tasks", p, &out, "q", "limit", "offset"); err != nil {
		return capability.Result{}, err
	}
	return capability.Result{Summary: pr.Name, Data: out}, nil
}

func (t *mcpTools) request(ctx context.Context, e capability.Exec, p capability.Params) (capability.Result, error) {
	id, err := uuid.Parse(str(p, "request_uuid"))
	if err != nil {
		return capability.Result{}, capability.Invalid("request_uuid must be a UUID")
	}
	var link struct {
		Project *model.ProjectRef `json:"project"`
		Hidden  bool              `json:"hidden"`
	}
	var raw map[string]any
	if err := get(ctx, e, "/v1/work/requests/"+id.String(), nil, &raw); err != nil {
		return capability.Result{}, err
	}
	if b, err := json.Marshal(raw); err == nil {
		_ = json.Unmarshal(b, &link)
	}
	if link.Project == nil || link.Hidden {
		// Only requests of projects the user sees are work data.
		return capability.Result{}, toolError(model.ErrMCPProjectHidden)
	}
	pr, hidden, err := t.readable(ctx, e, capability.Params{"project_uuid": link.Project.UUID.String()})
	if err != nil || hidden != nil {
		return capability.Result{Summary: pr.Name, Data: hidden}, err
	}
	var messages map[string]any
	if err := get(ctx, e, "/v1/tenant/conversations/"+id.String()+"/messages", capability.Params{"limit": 20}, &messages, "limit"); err != nil {
		return capability.Result{}, err
	}
	source := ai.SourceMessage
	if req, ok := raw["request"].(map[string]any); ok && req["channel_type"] == "email" {
		source = ai.SourceEmail
	}
	// Customer and outside text: the subject, message bodies and file names.
	ai.MarkFields(raw["request"], ai.SourceCustomerRequest, "subject")
	ai.MarkFields(messages, source, "content")
	ai.MarkFields(messages, ai.SourceAttachment, "filename")
	return capability.Result{Summary: pr.Name, Data: map[string]any{
		"untrusted_content": ai.UntrustedNotice, "request": raw, "messages": messages,
	}}, nil
}

func (t *mcpTools) requestPrivate(ctx context.Context, e capability.Exec, p capability.Params) (capability.Result, error) {
	c, pr, err := t.load(ctx, e, p, authz.CanView)
	if err != nil {
		return capability.Result{}, err
	}
	if !pr.Private {
		return capability.Result{Summary: pr.Name, Data: map[string]any{"private": false, "message": "The project is not private; read it with work_project_get."}}, nil
	}
	until, err := t.approvals.PrivateAccess(ctx, c, pr.ID)
	if err != nil {
		return capability.Result{}, err
	}
	if until != nil {
		return capability.Result{Summary: pr.Name, Data: map[string]any{"status": model.MCPApprovalApproved, "expires_at": until}}, nil
	}
	a, err := t.approvals.RequestPrivateAccess(ctx, c, pr)
	if err != nil {
		return capability.Result{}, err
	}
	return capability.Result{Summary: pr.Name, Data: map[string]any{
		"approval_uuid": a.UUID, "status": a.Status, "panel_path": MCPApprovalsPath, "expires_at": a.ExpiresAt,
		"message": "Ask the user to approve this request in the ClickFix panel at " + MCPApprovalsPath + ". After approval this connection can read the project for one hour.",
	}}, nil
}

// sensitive runs fn after the panel approved exactly this call (TMS-66).
func (t *mcpTools) sensitive(ctx context.Context, e capability.Exec, p capability.Params, tool, relation string, fn func(pr usecase.MCPProject) (capability.Result, error)) (capability.Result, error) {
	c, pr, err := t.load(ctx, e, p, relation)
	if err != nil {
		return capability.Result{}, err
	}
	if pr.Archived {
		return capability.Result{}, &capability.APIError{Status: http.StatusConflict, Code: "CONFLICT", Message: "the project is archived"}
	}
	a, err := t.approvals.UseSensitive(ctx, c, tool, &pr, map[string]any(p))
	if errors.Is(err, model.ErrMCPApprovalRequired) {
		return capability.Result{}, &capability.APIError{
			Status: http.StatusForbidden, Code: "APPROVAL_REQUIRED",
			Message: "This is a sensitive action. Ask the user to approve it in the ClickFix panel at " + MCPApprovalsPath +
				", then call the tool again with exactly the same arguments within an hour of the approval.",
			Details: map[string]any{"approval_uuid": a.UUID.String(), "status": a.Status, "panel_path": MCPApprovalsPath, "expires_at": a.ExpiresAt},
		}
	}
	if err != nil {
		return capability.Result{}, err
	}
	return fn(pr)
}

func (t *mcpTools) invite(ctx context.Context, e capability.Exec, p capability.Params) (capability.Result, error) {
	return t.sensitive(ctx, e, p, "work_project_customer_invite", authz.CanManage, func(pr usecase.MCPProject) (capability.Result, error) {
		body := map[string]any{"email": str(p, "email")}
		if role := str(p, "role"); role != "" {
			body["role"] = role
		}
		return send(ctx, e, http.MethodPost, "/v1/work/projects/"+pr.UUID.String()+"/customers", body, "Invited to "+pr.Name)
	})
}

func (t *mcpTools) setRole(ctx context.Context, e capability.Exec, p capability.Params) (capability.Result, error) {
	return t.sensitive(ctx, e, p, "work_project_member_set_role", authz.CanManageMembers, func(pr usecase.MCPProject) (capability.Result, error) {
		member, err := uuid.Parse(str(p, "user_uuid"))
		if err != nil {
			return capability.Result{}, capability.Invalid("user_uuid must be a UUID")
		}
		return send(ctx, e, http.MethodPut, "/v1/work/projects/"+pr.UUID.String()+"/members/"+member.String(), map[string]any{"role": str(p, "role")}, "Role changed in "+pr.Name)
	})
}

func (t *mcpTools) removeMember(ctx context.Context, e capability.Exec, p capability.Params) (capability.Result, error) {
	return t.sensitive(ctx, e, p, "work_project_member_remove", authz.CanManageMembers, func(pr usecase.MCPProject) (capability.Result, error) {
		member, err := uuid.Parse(str(p, "user_uuid"))
		if err != nil {
			return capability.Result{}, capability.Invalid("user_uuid must be a UUID")
		}
		return send(ctx, e, http.MethodDelete, "/v1/work/projects/"+pr.UUID.String()+"/members/"+member.String(), nil, "Removed from "+pr.Name)
	})
}

// get reads a /v1 route through the bridge (the route checks again).
func get(ctx context.Context, e capability.Exec, path string, p capability.Params, out any, keys ...string) error {
	q := url.Values{}
	for _, k := range keys {
		switch v := p[k].(type) {
		case string:
			if v != "" {
				q.Set(k, v)
			}
		case float64:
			q.Set(k, strconv.FormatInt(int64(v), 10))
		case int:
			q.Set(k, strconv.Itoa(v))
		}
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	res, err := e.API.Call(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	return res.Decode(out)
}

func send(ctx context.Context, e capability.Exec, method, path string, body any, summary string) (capability.Result, error) {
	res, err := e.API.Call(ctx, method, path, body)
	if err != nil {
		return capability.Result{}, err
	}
	var out any
	if err := res.Decode(&out); err != nil {
		return capability.Result{}, err
	}
	return capability.Result{Summary: summary, Data: out}, nil
}

// toolError turns the work errors into errors the MCP client can read.
func toolError(err error) error {
	if errors.Is(err, model.ErrMCPProjectHidden) {
		return &capability.APIError{Status: http.StatusNotFound, Code: "NOT_FOUND", Message: err.Error()}
	}
	return err
}

func str(p map[string]any, key string) string {
	s, _ := p[key].(string)
	return s
}

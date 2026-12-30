package work_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/apibridge"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/capability"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// mcpFixture is the custom role fixture with the MCP approval routes and
// the work MCP tools. boss manages the restricted project RE and owns the
// private project PR; agent sees neither.
type mcpFixture struct {
	*customRoles
	svc          *usecase.MCPApprovals
	tools        map[string]*capability.Capability
	stepped      bool
	re, pr       string
	family, gone uuid.UUID
}

func newMCPFixture(t *testing.T) *mcpFixture {
	f := &mcpFixture{customRoles: newCustomRoles(t), stepped: true, family: uuid.New(), gone: uuid.New()}
	ids := userLoader{}
	for _, u := range f.users {
		ids[u.Uuid] = u.ID
	}
	scopes := orgResolver{}
	for name, sc := range map[string]orgctx.Scope{"a": f.a, "b": f.b} {
		sc.Permissions = []string{rbac.PermTenantWorkAccess}
		scopes[name+"/member"] = sc
		sc.Support = true
		scopes[name+"/support"] = sc
	}
	stepUp := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !f.stepped {
				response.StepUpRequired(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	f.svc = usecase.NewMCPApprovals(f.pool, f.q, f.access)
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{f.a.ID: true, f.b.ID: true}})
	work.RegisterMCPApprovalRoutes(f.mux, svc, handler.NewMCPApprovals(f.svc, f.rec), f.token, ids, scopes, stepUp)
	f.tools = map[string]*capability.Capability{}
	caps := work.MCPCapabilities(f.svc)
	capability.NewRegistry().Register(caps...) // compiles the schemas; panics on a bad definition
	for _, c := range caps {
		f.tools[c.MCPToolName()] = c
	}
	f.re = f.as("boss", 201, "POST", "projects", obj{"name": "Restricted", "key": "RE", "privacy": "restricted", "owner_department_uuid": f.ops})["uuid"].(string)
	f.pr = f.as("boss", 201, "POST", "projects", obj{"name": "Gizli", "key": "PR", "privacy": "private", "owner_department_uuid": f.ops, "description": "GİZLİ AÇIKLAMA"})["uuid"].(string)
	return f
}

// mcpAPI is the API bridge of a tool: the panel routes, as the user, marked
// as an MCP call.
type mcpAPI struct {
	f    *mcpFixture
	user string
	org  string
}

func (a mcpAPI) Call(ctx context.Context, method, path string, body any) (capability.Response, error) {
	raw := []byte{}
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequestWithContext(apibridge.WithCaller(ctx, "mcp"), method, path, bytes.NewReader(raw))
	token, _, _ := a.f.token.IssueAccess(jwt.AccessInput{UserID: a.f.users[a.user].Uuid})
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set(orgctx.HeaderName, a.org)
	rr := httptest.NewRecorder()
	a.f.mux.ServeHTTP(rr, req)
	return capability.ReadResponse(rr.Code, rr.Body.Bytes(), false), nil
}

// exec is a tool call of user over the connection family in organization a
// (or b).
func (f *mcpFixture) exec(user string, family uuid.UUID, org string) capability.Exec {
	sc := f.a
	if org == "b" {
		sc = f.b
	}
	return capability.Exec{OrgID: sc.ID, OrgUUID: sc.UUID, UserID: f.users[user].ID, UserUUID: f.users[user].Uuid, Locale: "en",
		API: mcpAPI{f: f, user: user, org: org + "/member"}, Connection: &capability.Connection{TokenFamily: family, GrantUUID: uuid.New(), ClientID: "client"}}
}

func (f *mcpFixture) tool(name string, e capability.Exec, p capability.Params) (map[string]any, error) {
	f.Helper()
	c := f.tools[name]
	if err := c.Check(p); err != nil {
		f.Fatalf("%s %v: %v", name, p, err)
	}
	run := c.Run
	if c.Writes() {
		run = c.Apply
	}
	res, err := run(context.Background(), e, p)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(res.Data)
	out := map[string]any{}
	f.must(json.Unmarshal(raw, &out))
	return out, nil
}

func apiError(t *testing.T, err error) *capability.APIError {
	t.Helper()
	var api *capability.APIError
	if !errors.As(err, &api) {
		t.Fatalf("error = %v, want an API error", err)
	}
	return api
}

func (f *mcpFixture) approvals(user, org string) []any {
	f.Helper()
	return f.call(200, user, org, "GET", "mcp-approvals", nil)["items"].([]any)
}

// TMS-70: a private project shows only its name and "privacy level high"
// until the person approves access in the panel; the approval is for one
// hour, for this project and this token family only.
func TestMCPPrivateProjectNeedsAPanelApproval(t *testing.T) {
	f := newMCPFixture(t)
	boss := f.exec("boss", f.family, "a")

	open, err := f.tool("work_project_get", boss, capability.Params{"project_uuid": f.re})
	f.must(err)
	if open["key"] != "RE" {
		t.Fatalf("restricted project: %v", open)
	}
	hidden, err := f.tool("work_project_get", boss, capability.Params{"project_uuid": f.pr})
	f.must(err)
	if hidden["content_withheld"] != true || hidden["privacy_level"] != "high" || hidden["description"] != nil || hidden["project"].(map[string]any)["name"] != "Gizli" {
		t.Fatalf("private project without approval: %v", hidden)
	}
	if out, err := f.tool("work_project_tasks_list", boss, capability.Params{"project_uuid": f.pr}); err != nil || out["content_withheld"] != true {
		t.Fatalf("tasks of the private project: %v %v", out, err)
	}
	list, err := f.tool("work_projects_list", boss, capability.Params{})
	f.must(err)
	for _, item := range list["items"].([]any) {
		if p := item.(map[string]any); p["uuid"] == f.pr && (p["content_withheld"] != true || p["key"] != nil) {
			t.Fatalf("private project in the list: %v", p)
		}
	}

	// The request starts in the chat and waits for the panel.
	asked, err := f.tool("work_private_access_request", boss, capability.Params{"project_uuid": f.pr})
	f.must(err)
	again, err := f.tool("work_private_access_request", boss, capability.Params{"project_uuid": f.pr})
	f.must(err)
	id := asked["approval_uuid"].(string)
	if asked["status"] != model.MCPApprovalPending || again["approval_uuid"] != id || asked["panel_path"] != work.MCPApprovalsPath {
		t.Fatalf("requests: %v %v", asked, again)
	}
	if out, _ := f.tool("work_project_get", boss, capability.Params{"project_uuid": f.pr}); out["content_withheld"] != true {
		t.Fatal("a pending request opened the project")
	}

	// Only the person who asked decides, in their own panel session, with a
	// recent step-up; an integration cannot approve itself.
	if items := f.approvals("agent", "a/member"); len(items) != 0 {
		t.Fatalf("somebody else sees the request: %v", items)
	}
	f.call(404, "agent", "a/member", "POST", "mcp-approvals/"+id+"/approve", nil)
	f.call(403, "boss", "a/support", "POST", "mcp-approvals/"+id+"/approve", nil)
	if res, _ := (mcpAPI{f: f, user: "boss", org: "a/member"}).Call(context.Background(), "POST", "/v1/work/mcp-approvals/"+id+"/approve", nil); res.Status != http.StatusForbidden || res.Code != "WORK_MCP_APPROVAL_PANEL_ONLY" {
		t.Fatalf("approval through the bridge: %+v", res)
	}
	f.stepped = false
	if e := f.call(403, "boss", "a/member", "POST", "mcp-approvals/"+id+"/approve", nil); e["code"] != response.CodeStepUpRequired {
		t.Fatalf("without step-up: %v", e)
	}
	f.stepped = true
	approved := f.call(200, "boss", "a/member", "POST", "mcp-approvals/"+id+"/approve", nil)
	expires, _ := time.Parse(time.RFC3339Nano, approved["expires_at"].(string))
	if approved["status"] != model.MCPApprovalApproved || time.Until(expires) < 59*time.Minute || time.Until(expires) > 61*time.Minute {
		t.Fatalf("approved: %v", approved)
	}
	f.call(409, "boss", "a/member", "POST", "mcp-approvals/"+id+"/approve", nil)

	full, err := f.tool("work_project_get", boss, capability.Params{"project_uuid": f.pr})
	f.must(err)
	if full["description"] != "GİZLİ AÇIKLAMA" {
		t.Fatalf("approved project: %v", full)
	}
	// Another connection (token family) sees only the name.
	other := f.exec("boss", uuid.New(), "a")
	if out, _ := f.tool("work_project_get", other, capability.Params{"project_uuid": f.pr}); out["content_withheld"] != true {
		t.Fatal("the approval leaked to another connection")
	}
	// After the hour the content is closed again.
	f.exec2("UPDATE work_mcp_approvals SET decided_at = now() - interval '2 hours', expires_at = now() - interval '1 hour' WHERE uuid = $1", id)
	if out, _ := f.tool("work_project_get", boss, capability.Params{"project_uuid": f.pr}); out["content_withheld"] != true {
		t.Fatal("an expired approval still opens the project")
	}
	if items := f.approvals("boss", "a/member"); len(items) != 1 || items[0].(map[string]any)["status"] != model.MCPApprovalExpired {
		t.Fatalf("expired approval: %v", items)
	}

	// A refusal, with a reason; organization b sees none of it.
	asked, err = f.tool("work_private_access_request", other, capability.Params{"project_uuid": f.pr})
	f.must(err)
	rejected := f.call(200, "boss", "a/member", "POST", "mcp-approvals/"+asked["approval_uuid"].(string)+"/reject", obj{"reason": "Gerek yok"})
	if rejected["status"] != model.MCPApprovalRejected || rejected["decision_reason"] != "Gerek yok" {
		t.Fatalf("rejected: %v", rejected)
	}
	if out, _ := f.tool("work_project_get", other, capability.Params{"project_uuid": f.pr}); out["content_withheld"] != true {
		t.Fatal("a rejected request opened the project")
	}
	if items := f.approvals("boss", "b/member"); len(items) != 0 {
		t.Fatalf("organization b sees the requests of a: %v", items)
	}
	f.call(404, "boss", "b/member", "POST", "mcp-approvals/"+asked["approval_uuid"].(string)+"/approve", nil)
	f.direct = append(f.direct, "work.mcp_approvals.requested", "work.mcp_approvals.requested")
}

// TMS-66: a sensitive tool returns APPROVAL_REQUIRED until the person
// approves exactly that call in the panel; then it runs once.
func TestMCPSensitiveToolRunsOnceAfterApproval(t *testing.T) {
	f := newMCPFixture(t)
	boss := f.exec("boss", f.family, "a")
	args := capability.Params{"project_uuid": f.re, "user_uuid": f.users["lead"].Uuid.String(), "role": "viewer"}

	_, err := f.tool("work_project_member_set_role", boss, args)
	first := apiError(t, err)
	_, err = f.tool("work_project_member_set_role", boss, args)
	second := apiError(t, err)
	id, _ := first.Details["approval_uuid"].(string)
	if first.Code != "APPROVAL_REQUIRED" || id == "" || second.Details["approval_uuid"] != id || first.Details["panel_path"] != work.MCPApprovalsPath {
		t.Fatalf("before approval: %+v %+v", first, second)
	}
	if n := f.count("SELECT count(*) FROM work_project_members m JOIN work_projects p ON p.id = m.project_id WHERE p.uuid = $1 AND m.user_id = $2", f.re, f.users["lead"].ID); n != 0 {
		t.Fatal("the tool ran without an approval")
	}
	approval := f.approvals("boss", "a/member")[0].(map[string]any)
	if approval["tool"] != "work_project_member_set_role" || approval["kind"] != model.MCPSensitiveTool || approval["project"].(map[string]any)["key"] != "RE" {
		t.Fatalf("approval in the panel: %v", approval)
	}
	f.call(200, "boss", "a/member", "POST", "mcp-approvals/"+id+"/approve", nil)

	// Other arguments are another request.
	editor := capability.Params{"project_uuid": f.re, "user_uuid": f.users["lead"].Uuid.String(), "role": "editor"}
	if _, err := f.tool("work_project_member_set_role", boss, editor); apiError(t, err).Details["approval_uuid"] == id {
		t.Fatal("the approval covered other arguments")
	}
	// Another connection cannot use it either.
	if _, err := f.tool("work_project_member_set_role", f.exec("boss", uuid.New(), "a"), args); apiError(t, err).Code != "APPROVAL_REQUIRED" {
		t.Fatal("the approval was used by another connection")
	}
	if _, err := f.tool("work_project_member_set_role", boss, args); err != nil {
		t.Fatalf("approved call: %v", err)
	}
	if n := f.count("SELECT count(*) FROM work_project_members m JOIN work_projects p ON p.id = m.project_id WHERE p.uuid = $1 AND m.user_id = $2 AND m.role = 'viewer'", f.re, f.users["lead"].ID); n != 1 {
		t.Fatal("the approved call did not run")
	}
	if n := f.count("SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.projects.member_set' AND client = 'mcp'", f.a.ID); n != 1 {
		t.Fatal("the change is not recorded as an MCP call")
	}
	// Once only.
	if _, err := f.tool("work_project_member_set_role", boss, args); apiError(t, err).Code != "APPROVAL_REQUIRED" {
		t.Fatal("the approval ran twice")
	}
	if n := f.count("SELECT count(*) FROM work_mcp_approvals WHERE uuid = $1 AND status = 'used'", id); n != 1 {
		t.Fatal("the approval is not marked used")
	}

	// The tool call itself goes to the work audit log as client mcp.
	f.must(f.svc.RecordToolCall(apibridge.WithCaller(context.Background(), "mcp"), capability.CallRecord{
		OrgID: f.a.ID, UserID: f.users["boss"].ID, Tool: "work_project_member_set_role", Outcome: "approval_required", Code: "APPROVAL_REQUIRED",
		Connection: capability.Connection{TokenFamily: f.family, GrantUUID: uuid.New(), ClientID: "client"}, Arguments: map[string]any{"role": "viewer"},
	}))
	if n := f.count("SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.mcp.tool_called' AND client = 'mcp' AND actor_id = $2 AND payload->>'code' = 'APPROVAL_REQUIRED'", f.a.ID, f.users["boss"].ID); n != 1 {
		t.Fatal("the tool call is not in the work audit log")
	}
	requested := f.count("SELECT count(*) FROM work_mcp_approvals WHERE organization_id = $1", f.a.ID)
	for range requested {
		f.direct = append(f.direct, "work.mcp_approvals.requested")
	}
	f.direct = append(f.direct, "work.mcp_approvals.used", "work.mcp.tool_called")
}

// TMS-65: the tools check the user's own work access, besides the scope:
// somebody without access to the project, or in another organization, gets
// nothing and no approval is opened.
func TestMCPToolsCheckWorkAccess(t *testing.T) {
	f := newMCPFixture(t)
	agent := f.exec("agent", f.family, "a")
	for _, tc := range []struct {
		tool string
		p    capability.Params
	}{
		{"work_project_get", capability.Params{"project_uuid": f.re}},
		{"work_project_tasks_list", capability.Params{"project_uuid": f.re}},
		{"work_private_access_request", capability.Params{"project_uuid": f.pr}},
		{"work_project_member_remove", capability.Params{"project_uuid": f.re, "user_uuid": f.users["boss"].Uuid.String()}},
	} {
		if _, err := f.tool(tc.tool, agent, tc.p); apiError(t, err).Code != "NOT_FOUND" {
			t.Fatalf("%s without access: %v", tc.tool, err)
		}
	}
	// boss in organization b: the project of a does not exist there.
	if _, err := f.tool("work_project_get", f.exec("boss", f.family, "b"), capability.Params{"project_uuid": f.re}); apiError(t, err).Code != "NOT_FOUND" {
		t.Fatalf("project of a from b: %v", err)
	}
	if n := f.count("SELECT count(*) FROM work_mcp_approvals WHERE organization_id IN ($1, $2)", f.a.ID, f.b.ID); n != 0 {
		t.Fatalf("%d approvals opened without access", n)
	}
}

func (f *mcpFixture) exec2(sql string, args ...any) {
	f.Helper()
	_, err := f.pool.Exec(context.Background(), sql, args...)
	f.must(err)
}

func (f *mcpFixture) count(sql string, args ...any) int {
	f.Helper()
	var n int
	f.must(f.pool.QueryRow(context.Background(), sql, args...).Scan(&n))
	return n
}

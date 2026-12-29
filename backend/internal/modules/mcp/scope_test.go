package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/mcpauth/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/apibridge"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/capability"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type callRecorder struct {
	calls []capability.CallRecord
	fail  bool
}

func (r *callRecorder) RecordToolCall(_ context.Context, c capability.CallRecord) error {
	r.calls = append(r.calls, c)
	if r.fail {
		return context.DeadlineExceeded
	}
	return nil
}

// workCatalog has one scoped read and one sensitive, scoped write tool.
func workCatalog(apply func(ctx context.Context, e capability.Exec) error) *Catalog {
	reg := capability.NewRegistry().Register(
		&capability.Capability{
			Name: "work.things.list", MCPName: "work_things_list", Module: "work", Surfaces: []string{capability.SurfaceMCP},
			Description: "list", Permission: rbac.PermTenantWorkAccess, Scope: model.ScopeWorkRead, Kind: capability.Read,
			Run: func(ctx context.Context, e capability.Exec, _ capability.Params) (capability.Result, error) {
				if name, ok := apibridge.Caller(ctx); !ok || name != Caller {
					return capability.Result{}, context.Canceled
				}
				return capability.Result{Data: map[string]any{"family": e.Connection.TokenFamily}}, nil
			},
		},
		&capability.Capability{
			Name: "work.things.remove", MCPName: "work_things_remove", Module: "work", Surfaces: []string{capability.SurfaceMCP},
			Description: "remove", Permission: rbac.PermTenantWorkAccess, Scope: model.ScopeWorkWrite, Sensitive: true, Kind: capability.Write,
			Apply: func(ctx context.Context, e capability.Exec, _ capability.Params) (capability.Result, error) {
				return capability.Result{Data: map[string]any{"ok": true}}, apply(ctx, e)
			},
		},
	)
	return NewCatalog(reg)
}

func names(tools []*Tool) []string {
	out := []string{}
	for _, t := range tools {
		out = append(out, t.Name)
	}
	return out
}

// TMS-65: a work tool needs both the user's permission and the token's
// scope. Without the scope it is neither listed nor run, and the call is
// recorded in the work audit log.
func TestWorkToolsNeedTheScopeAndThePermission(t *testing.T) {
	c := workCatalog(func(context.Context, capability.Exec) error { return nil })
	p := Principal{Layer: model.LayerBusiness, Scope: &orgctx.Scope{ID: 7, Permissions: []string{rbac.PermTenantWorkAccess}}, UserID: 3, CanWrite: true, Scopes: []string{model.ScopeRead, model.ScopeWrite}}

	if got := names(c.Available(p)); len(got) != 0 {
		t.Fatalf("tools without the work scopes: %v", got)
	}
	p.Scopes = append(p.Scopes, model.ScopeWorkRead)
	if got := names(c.Available(p)); !slices.Equal(got, []string{"work_things_list"}) {
		t.Fatalf("work:read: %v", got)
	}
	p.Scopes = append(p.Scopes, model.ScopeWorkWrite)
	if got := names(c.Available(p)); len(got) != 2 {
		t.Fatalf("work:read work:write: %v", got)
	}
	// The scope alone is not enough: no permission, no tools.
	p.Scope.Permissions = nil
	if got := names(c.Available(p)); len(got) != 0 {
		t.Fatalf("scope without permission: %v", got)
	}
	if c.Find("work_things_remove") == nil || !c.Find("work_things_remove").Destructive {
		t.Fatal("a sensitive tool is not marked destructive for the client")
	}

	rec := &callRecorder{}
	family := uuid.New()
	s := New(Config{Catalog: c, Bridge: &Bridge{API: &apibridge.Bridge{}}, Recorders: map[string]CallRecorder{"work": rec}})
	sess := &session{token: model.AccessToken{Family: family, GrantUUID: uuid.New(), ClientID: "cl"},
		principal: Principal{Layer: model.LayerBusiness, Scope: &orgctx.Scope{ID: 7, Permissions: []string{rbac.PermTenantWorkAccess}}, UserID: 3, Scopes: []string{model.ScopeRead}}}
	call := func(name string) *mcpsdk.CallToolResult {
		req := &mcpsdk.CallToolRequest{Params: &mcpsdk.CallToolParamsRaw{Name: name, Arguments: json.RawMessage(`{}`)}}
		res, err := s.handler(sess, c.Find(name))(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := call("work_things_list")
	if !res.IsError || errorCode(res) != CodeScopeMissing {
		t.Fatalf("without work:read: %+v", res.StructuredContent)
	}
	sess.principal.Scopes = append(sess.principal.Scopes, model.ScopeWorkRead)
	res = call("work_things_list")
	if res.IsError || res.StructuredContent.(map[string]any)["family"] != family.String() {
		t.Fatalf("with work:read: %+v", res)
	}
	if len(rec.calls) != 2 || rec.calls[0].Outcome != OutcomeNotAllowed || rec.calls[0].Code != CodeScopeMissing ||
		rec.calls[1].Outcome != OutcomeOK || rec.calls[1].Connection.TokenFamily != family || rec.calls[1].OrgID != 7 || rec.calls[1].UserID != 3 {
		t.Fatalf("recorded %+v", rec.calls)
	}

	// A result that cannot be recorded is withheld.
	rec.fail = true
	if res := call("work_things_list"); !res.IsError || errorCode(res) != CodeToolFailed {
		t.Fatalf("unrecorded call returned %+v", res)
	}
}

// TMS-66: APPROVAL_REQUIRED reaches the client with the approval to wait for
// and is recorded as approval_required.
func TestApprovalRequiredReachesTheClient(t *testing.T) {
	c := workCatalog(func(context.Context, capability.Exec) error {
		return &capability.APIError{Status: http.StatusForbidden, Code: CodeApprovalRequired, Message: "approve it", Details: map[string]any{"approval_uuid": "a1"}}
	})
	rec := &callRecorder{}
	s := New(Config{Catalog: c, Bridge: &Bridge{API: &apibridge.Bridge{}}, Recorders: map[string]CallRecorder{"work": rec}})
	sess := &session{token: model.AccessToken{Family: uuid.New()}, principal: Principal{Layer: model.LayerBusiness,
		Scope: &orgctx.Scope{ID: 7, Permissions: []string{rbac.PermTenantWorkAccess}}, CanWrite: true, Scopes: model.Scopes}}
	req := &mcpsdk.CallToolRequest{Params: &mcpsdk.CallToolParamsRaw{Name: "work_things_remove", Arguments: json.RawMessage(`{}`)}}
	res, err := s.handler(sess, c.Find("work_things_remove"))(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	e := res.StructuredContent.(map[string]any)["error"].(map[string]any)
	if !res.IsError || e["code"] != CodeApprovalRequired || e["details"].(map[string]any)["approval_uuid"] != "a1" {
		t.Fatalf("result %+v", res.StructuredContent)
	}
	if len(rec.calls) != 1 || rec.calls[0].Outcome != OutcomeApproval {
		t.Fatalf("recorded %+v", rec.calls)
	}
}

func errorCode(res *mcpsdk.CallToolResult) string {
	m, _ := res.StructuredContent.(map[string]any)
	e, _ := m["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

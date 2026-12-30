package work

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/capability"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
)

// The tool template of the work MCP tools (TMS-67). Every work tool is a
// workTool and becomes a capability only through define, which wraps the
// tool's own work in the layer of TMS-65, TMS-66 and TMS-70:
//
//  1. the OAuth scope (work:read, or work:write for a change) and the
//     organization permission tenant.work.access: the MCP catalog checks both
//     before the call, and the audit record of every call (module "work");
//  2. an MCP connection (token family) or nothing runs;
//  3. the user's relation on the project the call is about (authz Check),
//     found from the arguments: the project itself or the task, sprint,
//     milestone, goal, page, channel, request or access request in it; and
//     on every further object the call names (also);
//  4. the private project rule: without an approval of the panel for this
//     connection a read returns only the project's name and privacy level
//     high, and a change is refused;
//  5. sensitive tools run once per panel approval of exactly that call;
//  6. text from customers and other people comes back marked untrusted.
//
// The work itself is the panel's /v1 route, called through the API bridge as
// the user: its own permission checks, validation, audit record and outbox
// event apply unchanged. No tool repeats business logic.

// target is where a tool finds the project it acts on.
type target struct {
	// kind is "" (no project: the route decides alone), mcpProject (the
	// argument is the project) or one of the usecase.MCP* object kinds.
	kind string
	// key is the argument that holds the uuid.
	key string
	// optional: the argument may be left out; then there is no project.
	optional bool
}

const mcpProject = "project"

// inProject is a tool on one project named by project_uuid. A tool without
// a target (the zero value) leaves every check to its route.
var inProject = target{kind: mcpProject, key: "project_uuid"}

func objectIn(kind, key string) target { return target{kind: kind, key: key} }

// ref is a further object a call names, checked like the target.
type ref struct {
	target
	relation string
}

// mark names the fields of a result that hold untrusted text.
type mark struct {
	source string
	keys   []string
}

// workTool is one work MCP tool. Either path (a /v1 route called through the
// bridge) or run is set.
type workTool struct {
	// name is the MCP tool name (work_<object>_<verb>); id the capability
	// name, derived from name when empty.
	name, id string
	title    [2]string
	desc     string
	// write: the tool changes data (work:write and mcp:write).
	write bool
	// sensitive: runs only after a panel approval of exactly this call.
	sensitive bool
	// on and relation: the project of the call and the relation the user
	// needs on it.
	on       target
	relation string
	also     []ref
	// asksPrivate: the tool is the request for private project access itself,
	// so the private project rule does not stop it.
	asksPrivate bool
	// fullText: a single-record read whose text is not clipped.
	fullText bool
	props    map[string]any
	required []string
	paged    bool
	// The bridged route: method and path with {argument} placeholders,
	// arguments sent as the query of a GET, else as the body.
	method, path string
	query, body  []string
	untrusted    []mark
	run          func(ctx context.Context, x *call) (any, error)
}

// call is one run of a tool after the checks of the template.
type call struct {
	t *mcpTools
	e capability.Exec
	p capability.Params
	c usecase.MCPCall
	// project is nil when the object stands outside projects.
	project *usecase.MCPProject
}

var capNameRxp = regexp.MustCompile(`^work_`)

// define turns a tool into a capability. It is the only way a work tool is
// built: MCPCapabilities lists tools, never capabilities.
func (t *mcpTools) define(d workTool) *capability.Capability {
	if d.run == nil && d.path == "" {
		panic("work MCP tool " + d.name + " has neither a route nor a run")
	}
	if d.on.kind != "" && d.relation == "" {
		panic("work MCP tool " + d.name + " has a project but no relation")
	}
	if d.id == "" {
		d.id = "work.mcp." + capNameRxp.ReplaceAllString(d.name, "")
	}
	props := d.props
	if props == nil {
		props = map[string]any{}
	}
	if d.paged {
		props = capability.Paged(props)
	}
	scope, kind := scopeWorkRead, capability.Read
	if d.write {
		scope, kind = scopeWorkWrite, capability.Write
	}
	cp := &capability.Capability{
		Name: d.id, MCPName: d.name, Module: "work", Surfaces: []string{capability.SurfaceMCP},
		Title: capability.T(d.title[0], d.title[1]), Description: d.desc,
		Permission: rbac.PermTenantWorkAccess, Scope: scope, Sensitive: d.sensitive, Kind: kind, FullText: d.fullText,
		Input: capability.Object(d.required, props),
	}
	fn := func(ctx context.Context, e capability.Exec, p capability.Params) (capability.Result, error) {
		return t.exec(ctx, d, e, p)
	}
	if d.write {
		cp.Apply = fn
	} else {
		cp.Run = fn
	}
	return cp
}

// exec is the layer every tool passes.
func (t *mcpTools) exec(ctx context.Context, d workTool, e capability.Exec, p capability.Params) (capability.Result, error) {
	c, err := mcpCall(e)
	if err != nil {
		return capability.Result{}, err
	}
	if p == nil {
		p = capability.Params{}
	}
	x := &call{t: t, e: e, p: p, c: c}
	if x.project, err = t.resolve(ctx, c, p, d.on, d.relation); err != nil {
		return capability.Result{}, toolError(err)
	}
	if hidden, err := t.privateGate(ctx, c, x.project, d); err != nil || hidden != nil {
		return capability.Result{Summary: x.projectName(), Data: hidden}, err
	}
	for _, r := range d.also {
		pr, err := t.resolve(ctx, c, p, r.target, r.relation)
		if err != nil {
			return capability.Result{}, toolError(err)
		}
		if hidden, err := t.privateGate(ctx, c, pr, d); err != nil || hidden != nil {
			return capability.Result{Summary: pr.Name, Data: hidden}, err
		}
	}
	if d.sensitive {
		if x.project != nil && x.project.Archived {
			return capability.Result{}, &capability.APIError{Status: http.StatusConflict, Code: "CONFLICT", Message: "the project is archived"}
		}
		a, err := t.approvals.UseSensitive(ctx, c, d.name, x.project, map[string]any(p))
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
	}
	run := d.run
	if run == nil {
		run = func(ctx context.Context, x *call) (any, error) { return x.route(ctx, d) }
	}
	data, err := run(ctx, x)
	if err != nil {
		return capability.Result{}, err
	}
	if len(d.untrusted) > 0 {
		data = markUntrusted(data, d.untrusted)
	}
	summary := d.name
	if x.project != nil {
		summary += ": " + x.project.Name
	}
	return capability.Result{Summary: summary, Data: data}, nil
}

// resolve finds the project of a target and checks the user's relation.
func (t *mcpTools) resolve(ctx context.Context, c usecase.MCPCall, p capability.Params, on target, relation string) (*usecase.MCPProject, error) {
	if on.kind == "" {
		return nil, nil
	}
	raw := str(p, on.key)
	if raw == "" && on.optional {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, capability.Invalid("%s must be a UUID", on.key)
	}
	if on.kind == mcpProject {
		pr, err := t.approvals.Project(ctx, c, id, relation)
		if err != nil {
			return nil, err
		}
		return &pr, nil
	}
	return t.approvals.ProjectOf(ctx, c, on.kind, id, relation)
}

// privateGate applies the private project rule (TMS-70): nil when the call
// may go on; else the withheld answer of a read, or an error for a change.
// A sensitive tool is approved in the panel call by call, and the request
// for access is how the approval starts, so neither stops here.
func (t *mcpTools) privateGate(ctx context.Context, c usecase.MCPCall, pr *usecase.MCPProject, d workTool) (map[string]any, error) {
	if pr == nil || !pr.Private || d.sensitive || d.asksPrivate {
		return nil, nil
	}
	until, err := t.approvals.PrivateAccess(ctx, c, pr.ID)
	if err != nil || until != nil {
		return nil, err
	}
	hidden := withheld(*pr)
	if d.write {
		return nil, &capability.APIError{Status: http.StatusForbidden, Code: "PRIVATE_PROJECT", Message: hidden["message"].(string), Details: hidden}
	}
	return hidden, nil
}

func (x *call) projectName() string {
	if x.project == nil {
		return ""
	}
	return x.project.Name
}

// route calls the tool's /v1 route through the bridge.
func (x *call) route(ctx context.Context, d workTool) (any, error) {
	path, err := x.fill(d.path)
	if err != nil {
		return nil, err
	}
	var out any
	if d.method == "" || d.method == http.MethodGet {
		return out, get(ctx, x.e, path, x.p, &out, d.query...)
	}
	var body map[string]any
	if len(d.body) > 0 {
		body = map[string]any{}
		for _, k := range d.body {
			if v, ok := x.p[k]; ok {
				body[k] = v
			}
		}
	}
	return x.send(ctx, d.method, path, body)
}

// send changes data through the bridge; an empty answer is {"ok": true}.
func (x *call) send(ctx context.Context, method, path string, body any) (any, error) {
	if body == nil && method != http.MethodDelete {
		body = map[string]any{}
	}
	if m, ok := body.(map[string]any); ok && method == http.MethodDelete && len(m) == 0 {
		body = nil
	}
	res, err := x.e.API.Call(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	if res.OK && len(res.Data) == 0 {
		return map[string]any{"ok": true}, nil
	}
	var out any
	return out, res.Decode(&out)
}

var placeholderRxp = regexp.MustCompile(`\{([a-z_]+)\}`)

// fill puts the arguments into the path: {project} is the checked project,
// the others must be UUIDs.
func (x *call) fill(path string) (string, error) {
	var bad error
	out := placeholderRxp.ReplaceAllStringFunc(path, func(m string) string {
		key := m[1 : len(m)-1]
		if key == "project" {
			if x.project == nil {
				bad = capability.Invalid("project_uuid is required")
				return ""
			}
			return x.project.UUID.String()
		}
		id, err := uuid.Parse(str(x.p, key))
		if err != nil {
			bad = capability.Invalid("%s must be a UUID", key)
			return ""
		}
		return id.String()
	})
	return out, bad
}

// withholdItems replaces list items that stand in a private project without
// an approval for this connection (or in a project the user does not see)
// with the project's name and privacy level high. key is the item's project
// reference ({"uuid": ...}).
func (x *call) withholdItems(ctx context.Context, items []any, key string) error {
	seen := map[uuid.UUID]map[string]any{}
	for i, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		ref, ok := item[key].(map[string]any)
		if !ok {
			continue
		}
		id, err := uuid.Parse(str(ref, "uuid"))
		if err != nil {
			continue
		}
		hidden, done := seen[id]
		if !done {
			pr, err := x.t.approvals.Project(ctx, x.c, id, authz.CanView)
			switch {
			case errors.Is(err, model.ErrMCPProjectHidden):
				hidden = map[string]any{"uuid": id, "name": ref["name"]}
			case err != nil:
				return err
			case pr.Private:
				until, err := x.t.approvals.PrivateAccess(ctx, x.c, pr.ID)
				if err != nil {
					return err
				}
				if until == nil {
					hidden = map[string]any{"uuid": pr.UUID, "name": pr.Name}
				}
			}
			seen[id] = hidden
		}
		if hidden != nil {
			items[i] = map[string]any{"uuid": item["uuid"], key: hidden, "privacy_level": "high", "content_withheld": true}
		}
	}
	return nil
}

// markUntrusted marks the untrusted fields of a result and adds the notice.
func markUntrusted(data any, marks []mark) any {
	raw, err := json.Marshal(data)
	if err != nil {
		return data
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return data
	}
	for _, m := range marks {
		ai.MarkFields(v, m.source, m.keys...)
	}
	if obj, ok := v.(map[string]any); ok {
		obj["untrusted_content"] = ai.UntrustedNotice
		return obj
	}
	return map[string]any{"untrusted_content": ai.UntrustedNotice, "items": v}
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
		case bool:
			q.Set(k, strconv.FormatBool(v))
		case []any:
			parts := []string{}
			for _, s := range v {
				if s, ok := s.(string); ok && s != "" {
					parts = append(parts, s)
				}
			}
			if len(parts) > 0 {
				q.Set(k, strings.Join(parts, ","))
			}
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

// Catalog presents the capability registry (CF-183,
// docs/design/asistan-yetenekleri.md) to MCP clients: every capability on
// the "mcp" surface is one tool, so the assistant and MCP share one
// definition. Permission filtering follows takwim-app-go
// modules/mcp/catalog.go.
package mcp

import (
	"errors"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/mcpauth/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/capability"
)

// Args are the arguments of one tools/call.
type Args map[string]any

// Tool is one MCP tool: a capability as MCP clients see it.
type Tool struct {
	Name, Title, Description string
	Write, Destructive       bool
	AnyOf                    []string
	// Scope is the OAuth scope the token must carry ("" = none, TMS-65).
	Scope string
	// Sensitive tools run only after an approval in the panel (TMS-66).
	Sensitive  bool
	Input      map[string]any
	Capability *capability.Capability
}

// ArgumentError is an invalid argument the model can correct.
type ArgumentError struct{ Message string }

func (e *ArgumentError) Error() string { return e.Message }

// Validate checks the arguments against the capability's schema and rules.
func (t *Tool) Validate(args Args) error {
	if err := t.Capability.Check(capability.Params(args)); err != nil {
		var pe *capability.ParamError
		if errors.As(err, &pe) {
			return &ArgumentError{Message: pe.Message}
		}
		return &ArgumentError{Message: "invalid arguments"}
	}
	return nil
}

// Catalog is the organization layer's tools.
type Catalog struct{ tools []*Tool }

// Available is the tools the principal may use now.
func (c *Catalog) Available(p Principal) []*Tool {
	out := []*Tool{}
	for _, t := range c.tools {
		if c.Allowed(p, t) {
			out = append(out, t)
		}
	}
	return out
}

// Allowed: organization layer, write tools only with mcp:write, the tool's
// own OAuth scope (work:read, work:write) and the capability's permission in
// the organization right now. The intersection of the token and the user's
// access: neither alone is enough (TMS-65).
func (c *Catalog) Allowed(p Principal, t *Tool) bool {
	return c.Denial(p, t) == ""
}

// Denial is the error code that keeps the principal from the tool: "" when
// it is allowed, CodeScopeMissing when only the token's scope is missing,
// else CodeToolNotAllowed.
func (c *Catalog) Denial(p Principal, t *Tool) string {
	if p.Layer != model.LayerBusiness || p.Scope == nil || (t.Write && !p.CanWrite) ||
		(len(t.AnyOf) > 0 && !slices.ContainsFunc(t.AnyOf, p.Scope.Has)) {
		return CodeToolNotAllowed
	}
	if t.Scope != "" && !model.HasScope(p.Scopes, t.Scope) {
		return CodeScopeMissing
	}
	return ""
}

// Find is the tool of a name, nil for an unknown one.
func (c *Catalog) Find(name string) *Tool {
	for _, t := range c.tools {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// NewCatalog builds the tools of every capability on the MCP surface.
func NewCatalog(reg *capability.Registry) *Catalog {
	c := &Catalog{}
	for _, cp := range reg.All() {
		if !cp.OnSurface(capability.SurfaceMCP) {
			continue
		}
		t := &Tool{Name: cp.MCPToolName(), Title: cp.MCPToolName(), Description: cp.Description,
			Write: cp.Writes(), Destructive: cp.Kind == capability.Destructive || cp.Sensitive, Scope: cp.Scope, Sensitive: cp.Sensitive,
			Input: cp.Input, Capability: cp}
		if cp.Permission != "" {
			t.AnyOf = []string{cp.Permission}
		}
		c.tools = append(c.tools, t)
	}
	return c
}

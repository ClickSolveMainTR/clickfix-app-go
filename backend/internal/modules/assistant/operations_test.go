package assistant_test

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.yaml.in/yaml/v4"

	apidocs "github.com/furkanmeclis/clickfix-app-go/backend/docs"
)

// CF-272 (docs/AI-KATMANI.md, step 2): a tool is an API operation. Every
// /v1 call a capability makes must be an operation of backend/docs/openapi.yaml
// with an operationId, so the assistant and MCP catalogue can be keyed by
// operationId and a route change that breaks a tool fails here.

type operation struct {
	method, template, id string
	segments             []string
}

var (
	operationsOnce sync.Once
	operations     []operation
	operationsErr  error
)

func loadOperations(t *testing.T) []operation {
	t.Helper()
	operationsOnce.Do(func() {
		raw, err := apidocs.FS.ReadFile("openapi.yaml")
		if err != nil {
			operationsErr = err
			return
		}
		var spec struct {
			Paths map[string]map[string]any `yaml:"paths"`
		}
		if operationsErr = yaml.Unmarshal(raw, &spec); operationsErr != nil {
			return
		}
		for path, item := range spec.Paths {
			for method, op := range item {
				m, ok := op.(map[string]any)
				if !ok || !slices.Contains([]string{"get", "post", "put", "patch", "delete"}, method) {
					continue
				}
				id, _ := m["operationId"].(string)
				operations = append(operations, operation{method: strings.ToUpper(method), template: path, id: id, segments: strings.Split(strings.Trim(path, "/"), "/")})
			}
		}
	})
	if operationsErr != nil {
		t.Fatalf("openapi.yaml: %v", operationsErr)
	}
	return operations
}

// resolveOperation finds the operation of a concrete call ("GET /v1/x?q=1").
// A literal segment beats a {param} one (/conversations/counts over
// /conversations/{uuid}).
func resolveOperation(t *testing.T, call string) (operation, bool) {
	t.Helper()
	method, target, _ := strings.Cut(call, " ")
	path, _, _ := strings.Cut(target, "?")
	segments := strings.Split(strings.Trim(path, "/"), "/")
	best, bestLiterals, found := operation{}, -1, false
	for _, op := range loadOperations(t) {
		if op.method != method || len(op.segments) != len(segments) {
			continue
		}
		literals, ok := 0, true
		for i, s := range op.segments {
			switch {
			case strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}"):
				ok = ok && segments[i] != ""
			case s == segments[i]:
				literals++
			default:
				ok = false
			}
		}
		if ok && literals > bestLiterals {
			best, bestLiterals, found = op, literals, true
		}
	}
	return best, found
}

func TestResolveOperation(t *testing.T) {
	if op, ok := resolveOperation(t, "GET /v1/tenant/conversations/counts"); !ok || op.template != "/v1/tenant/conversations/counts" {
		t.Fatalf("literal segment: %+v %v", op, ok)
	}
	if op, ok := resolveOperation(t, "GET /v1/tenant/conversations/"+u1+"?limit=2"); !ok || !strings.Contains(op.template, "{") {
		t.Fatalf("param segment: %+v %v", op, ok)
	}
	if _, ok := resolveOperation(t, http.MethodGet+" /v1/tenant/no-such-route"); ok {
		t.Fatal("unknown route resolved")
	}
}

// Every capability with a recorded /v1 call maps to exactly one documented
// operation with an operationId.
func TestCapabilityCallsAreOperations(t *testing.T) {
	ids := map[string][]string{}
	for name, tc := range cf211Cases {
		op, ok := resolveOperation(t, tc.call)
		if !ok {
			t.Errorf("%s: %s is not in openapi.yaml", name, tc.call)
			continue
		}
		if op.id == "" {
			t.Errorf("%s: %s %s has no operationId", name, op.method, op.template)
			continue
		}
		ids[op.id] = append(ids[op.id], name)
	}
	if len(ids) == 0 {
		t.Fatal("no capability resolved")
	}
}

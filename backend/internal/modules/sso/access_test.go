package sso

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/sso/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/supportops"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

type principals struct{}

func (principals) LoadPrincipal(_ *http.Request, c jwt.Claims) (authctx.Principal, error) {
	id, e := uuid.Parse(c.Subject)
	return authctx.Principal{UserID: id, UserInternal: 1}, e
}

// memberships resolves every caller to one organization with the given roles.
type memberships struct{ scope orgctx.Scope }

func (m memberships) Resolve(context.Context, string, int64) (orgctx.Scope, error) {
	return m.scope, nil
}

func TestSignInSettingsNeedOwnerAndStepUp(t *testing.T) {
	t.Parallel()
	tokens, e := jwt.NewManager("sso-access-test-secret", time.Minute, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	access, _, e := tokens.IssueAccess(jwt.AccessInput{UserID: uuid.New()})
	if e != nil {
		t.Fatal(e)
	}
	call := func(method, path string, scope orgctx.Scope, steppedUp bool) *httptest.ResponseRecorder {
		mux := http.NewServeMux()
		scope.ID, scope.UUID, scope.Slug, scope.Status = 1, uuid.New(), "acme", orgctx.StatusActive
		scope.Permissions = []string{"tenant.settings.write"}
		RegisterRoutes(supportops.Router{Mux: mux, Tokens: tokens, Loader: principals{}, Resolver: memberships{scope}, StepUp: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !steppedUp {
					response.StepUpRequired(w, r)
					return
				}
				next.ServeHTTP(w, r)
			})
		}}, &usecase.Service{})
		r := httptest.NewRequest(method, path, strings.NewReader("not json"))
		r.Header.Set("Authorization", "Bearer "+access)
		r.Header.Set(orgctx.HeaderName, "acme")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	owner := orgctx.Scope{MemberRole: "owner", MemberRoles: []string{"owner"}}
	domain := "/v1/tenant/security/sso/domains/" + uuid.NewString()
	for _, c := range [][2]string{
		{http.MethodPut, "/v1/tenant/security/sso"},
		{http.MethodPost, "/v1/tenant/security/sso/domains"},
		{http.MethodPost, domain + "/verify"},
		{http.MethodDelete, domain},
		{http.MethodPost, "/v1/tenant/security/scim-token"},
	} {
		for name, scope := range map[string]orgctx.Scope{
			"admin":   {MemberRole: "admin", MemberRoles: []string{"admin"}},
			"support": {MemberRole: orgctx.RoleSupport, Support: true, SupportMode: orgctx.SupportFull},
		} {
			if w := call(c[0], c[1], scope, true); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "STEP_UP_REQUIRED") {
				t.Errorf("%s %s as %s: %d %s", c[0], c[1], name, w.Code, w.Body)
			}
		}
		if w := call(c[0], c[1], owner, false); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "STEP_UP_REQUIRED") {
			t.Errorf("%s %s without step-up: %d %s", c[0], c[1], w.Code, w.Body)
		}
	}
	if w := call(http.MethodPut, "/v1/tenant/security/sso", owner, true); w.Code != http.StatusBadRequest {
		t.Errorf("owner after step-up did not reach the endpoint: %d %s", w.Code, w.Body)
	}
}

func TestHostOnly(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"192.0.2.1:4711": "192.0.2.1", "[2001:db8::1]:0": "2001:db8::1", "192.0.2.1": "192.0.2.1"} {
		if got := hostOnly(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

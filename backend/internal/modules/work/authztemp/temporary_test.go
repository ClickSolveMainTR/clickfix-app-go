package authztemp_test

import (
	"context"
	"errors"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz/authztest"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authztemp"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
)

// TestChecker covers the only rule the package adds to the real check.
func TestChecker(t *testing.T) {
	const org, user, id = 1, 5, 7
	request := func(org int64, permissions ...string) context.Context {
		ctx := authctx.WithPrincipal(context.Background(), authctx.Principal{UserInternal: user})
		return orgctx.WithScope(ctx, orgctx.Scope{ID: org, Permissions: permissions})
	}
	admin := request(org, rbac.PermTenantWorkAdmin)
	department := authz.Object{Type: authz.TypeDepartment, ID: id}
	project := authz.Object{Type: authz.TypeProject, ID: id}
	fake := authztest.New()
	check := authztemp.New(fake)

	for name, c := range map[string]struct {
		ctx     context.Context
		subject int64
		object  authz.Object
		want    bool
	}{
		"work admin":               {admin, user, department, true},
		"not a work admin":         {request(org, rbac.PermTenantWorkAccess), user, department, false},
		"admin of another org":     {request(org+1, rbac.PermTenantWorkAdmin), user, department, false},
		"asked about someone else": {admin, user + 1, department, false},
		"no request":               {context.Background(), user, department, false},
		"admin on a project":       {admin, user, project, false},
	} {
		got, err := check.Check(c.ctx, org, authz.User(c.subject), authz.CanManage, c.object)
		if err != nil || got != c.want {
			t.Errorf("%s = %v, %v; want %v", name, got, err, c.want)
		}
	}

	// The real check still answers for projects and its errors are kept.
	if err := fake.Write(admin, nil, org, []authz.Tuple{{Object: project, Relation: authz.Manager, Subject: authz.User(user)}}, nil); err != nil {
		t.Fatal(err)
	}
	if ok, err := check.Check(admin, org, authz.User(user), authz.CanManage, project); err != nil || !ok {
		t.Fatalf("project manager = %v, %v", ok, err)
	}
	if _, err := check.Check(admin, org, authz.User(user), "unknown", department); !errors.Is(err, authz.ErrInvalid) {
		t.Fatalf("unknown relation: %v", err)
	}
}

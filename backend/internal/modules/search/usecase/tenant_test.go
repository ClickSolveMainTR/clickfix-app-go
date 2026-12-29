package usecase

import (
	"context"
	"errors"
	"slices"
	"testing"

	worksearch "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/search"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine"
	searchadapters "github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine/adapters"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine/meilitest"
)

func registry() *searchengine.Registry {
	return searchengine.NewRegistry(searchadapters.All(nil)...)
}

func ids(specs []searchengine.Spec) []string {
	out := []string{}
	for _, s := range specs {
		out = append(out, s.ID)
	}
	return out
}

func TestPlatformSpecsExcludeTenantSpecs(t *testing.T) {
	svc := New(nil, registry(), nil)
	ctx := authctx.WithPrincipal(context.Background(), authctx.Principal{IsSuperAdmin: true, Permissions: []string{
		rbac.PermPlatformUsersRead, rbac.PermPlatformRolesRead, rbac.PermTenantConversationsRead, rbac.PermTenantContactsRead,
	}})
	got := ids(svc.ListSpecs(ctx))
	if !slices.Equal(got, []string{"users", "roles"}) {
		t.Fatalf("platform specs = %v", got)
	}
}

func TestTenantSpecsFollowTenantPermissions(t *testing.T) {
	svc := New(nil, registry(), nil)
	agent := orgctx.Scope{ID: 4, Permissions: []string{rbac.PermTenantConversationsRead}}
	if got := ids(svc.TenantSpecs(context.Background(), agent)); !slices.Equal(got, []string{"conversations", "messages"}) {
		t.Fatalf("agent specs = %v", got)
	}
	admin := orgctx.Scope{ID: 4, Permissions: []string{rbac.PermTenantConversationsRead, rbac.PermTenantContactsRead}}
	if got := ids(svc.TenantSpecs(context.Background(), admin)); !slices.Equal(got, []string{"conversations", "messages", "contacts", "companies"}) {
		t.Fatalf("admin specs = %v", got)
	}
	if got := svc.TenantSpecs(context.Background(), orgctx.Scope{ID: 4}); len(got) != 0 {
		t.Fatalf("member without permissions sees %v", ids(got))
	}
}

func TestTenantSpecIDs(t *testing.T) {
	allowed := []searchengine.Spec{{ID: "conversations"}, {ID: "messages"}}
	if got := TenantSpecIDs(allowed, ""); !slices.Equal(got, []string{"conversations", "messages"}) {
		t.Fatalf("all = %v", got)
	}
	if got := TenantSpecIDs(allowed, "messages"); !slices.Equal(got, []string{"messages"}) {
		t.Fatalf("one = %v", got)
	}
	if got := TenantSpecIDs(allowed, "contacts"); len(got) != 0 {
		t.Fatalf("a spec the member may not read must give nothing, got %v", got)
	}
}

func TestTenantSearchDisabled(t *testing.T) {
	svc := New(nil, registry(), nil)
	scope := orgctx.Scope{ID: 4, Permissions: []string{rbac.PermTenantConversationsRead}}
	if hits := svc.TenantSearch(context.Background(), scope, 1, "fatura", "", 10); hits != nil {
		t.Fatalf("disabled search = %v", hits)
	}
}

type fakeWork struct {
	off                 bool
	labelsErr, checkErr error
}

func (f fakeWork) Enabled(context.Context, int64) (bool, error) { return !f.off, nil }

func (f fakeWork) Labels(context.Context, int64, int64) ([]string, error) {
	return []string{"user:1"}, f.labelsErr
}

func (f fakeWork) Visible(_ context.Context, _ orgctx.Scope, _ int64, hits []searchengine.Hit) ([]searchengine.Hit, error) {
	return hits, f.checkErr
}

// Work management documents need the label filter and the last check: without
// them, or with the module off, they must not show, not even asked by name.
func TestTenantSpecsOfWorkManagement(t *testing.T) {
	ctx := context.Background()
	scope := orgctx.Scope{ID: 4, Permissions: []string{rbac.PermTenantWorkAccess, rbac.PermTenantContactsRead}}
	base := []string{"contacts", "companies"}
	all := append(slices.Clone(base), worksearch.Specs()...)
	service := func() *Service {
		adapters := append(searchadapters.All(nil), worksearch.New(nil, nil).Adapters()...)
		return New(nil, searchengine.NewRegistry(adapters...), nil)
	}
	for name, c := range map[string]struct {
		svc  *Service
		want []string
	}{
		"no rules":   {service(), base},
		"module off": {service().WithWorkAccess(fakeWork{off: true}), base},
		"module on":  {service().WithWorkAccess(fakeWork{}), all},
	} {
		if got := ids(c.svc.TenantSpecs(ctx, scope)); !slices.Equal(got, c.want) {
			t.Errorf("%s: specs = %v, want %v", name, got, c.want)
		}
	}
	member := orgctx.Scope{ID: 4, Permissions: []string{rbac.PermTenantContactsRead}}
	if got := ids(service().WithWorkAccess(fakeWork{}).TenantSpecs(ctx, member)); !slices.Equal(got, base) {
		t.Errorf("without tenant.work.access: %v", got)
	}
}

// A rule that cannot be read hides the records of work management and nothing
// else.
func TestTenantSearchFailsClosedForWork(t *testing.T) {
	ctx := context.Background()
	server := meilitest.New(t)
	client := searchengine.NewClient(server.Config(), nil)
	adapters := append(searchadapters.All(nil), worksearch.New(nil, nil).Adapters()...)
	for spec, doc := range map[string]searchengine.Document{
		"contacts":   {ID: "c", OrganizationID: 4},
		"work_tasks": {ID: "t", OrganizationID: 4, Labels: []string{"user:1"}},
	} {
		if err := client.UpsertDocuments(ctx, spec, []searchengine.Document{doc}); err != nil {
			t.Fatal(err)
		}
	}
	scope := orgctx.Scope{ID: 4, Permissions: []string{rbac.PermTenantWorkAccess, rbac.PermTenantContactsRead}}
	down := errors.New("db down")
	for name, c := range map[string]struct {
		work fakeWork
		want int
	}{
		"both rules":    {fakeWork{}, 2},
		"labels failed": {fakeWork{labelsErr: down}, 1},
		"check failed":  {fakeWork{checkErr: down}, 1},
	} {
		svc := New(client, searchengine.NewRegistry(adapters...), nil).WithWorkAccess(c.work)
		hits := svc.TenantSearch(ctx, scope, 1, "x", "", 10)
		if len(hits) != c.want || !slices.ContainsFunc(hits, func(h searchengine.Hit) bool { return h.ID == "c" }) {
			t.Errorf("%s: hits = %+v, want %d with the contact", name, hits, c.want)
		}
	}
}

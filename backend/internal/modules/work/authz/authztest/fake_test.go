package authztest_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz/authztest"
)

func TestFake(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const org, otherOrg, user, otherUser = 1, 2, 10, 11
	f := authztest.New()
	project := func(id int64) authz.Object { return authz.Object{Type: authz.TypeProject, ID: id} }
	tuple := func(id int64, relation string) authz.Tuple {
		return authz.Tuple{Object: project(id), Relation: relation, Subject: authz.User(user)}
	}
	list := func(orgID, userID int64, relation string, want ...int64) {
		t.Helper()
		got, err := f.ListObjects(ctx, orgID, authz.User(userID), relation, authz.TypeProject)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("ListObjects(%d, %d, %s) = %v, %v; want %v", orgID, userID, relation, got, err, want)
		}
		for id := int64(1); id <= 4; id++ {
			ok, err := f.Check(ctx, orgID, authz.User(userID), relation, project(id))
			if err != nil || ok != slices.Contains(want, id) {
				t.Errorf("Check(%d, %d, %s, %d) = %v, %v", orgID, userID, relation, id, ok, err)
			}
		}
	}

	list(org, user, authz.CanView)
	add := []authz.Tuple{tuple(3, authz.Manager), tuple(1, authz.Viewer), tuple(2, authz.Editor)}
	for range 2 { // writing the same tuples again is fine
		if err := f.Write(ctx, nil, org, add, nil); err != nil {
			t.Fatal(err)
		}
	}
	list(org, user, authz.CanView, 1, 2, 3)
	list(org, user, authz.CanEdit, 2, 3)
	list(org, user, authz.CanManage, 3)
	list(org, otherUser, authz.CanView)
	list(otherOrg, user, authz.CanView)

	// A role change in one call.
	if err := f.Write(ctx, nil, org, []authz.Tuple{tuple(3, authz.Viewer)}, []authz.Tuple{tuple(3, authz.Manager)}); err != nil {
		t.Fatal(err)
	}
	list(org, user, authz.CanManage)
	if err := f.DeleteObject(ctx, nil, org, project(1)); err != nil {
		t.Fatal(err)
	}
	list(org, user, authz.CanView, 2, 3)

	if _, err := f.Check(ctx, org, authz.User(user), authz.Viewer, project(2)); !errors.Is(err, authz.ErrInvalid) {
		t.Errorf("asking for a stored relation: %v", err)
	}
	team := authz.Subject{Type: authz.TypeTeam, ID: 1, Relation: authz.Member}
	if _, err := f.Check(ctx, org, team, authz.CanView, project(2)); !errors.Is(err, authz.ErrInvalid) {
		t.Errorf("asking about a team: %v", err)
	}
	if err := f.Write(ctx, nil, org, []authz.Tuple{tuple(4, authz.Viewer), tuple(4, authz.CanView)}, nil); !errors.Is(err, authz.ErrInvalid) {
		t.Errorf("storing an asked relation: %v", err)
	}
	list(org, user, authz.CanView, 2, 3)
}

func TestFakeAcceptsTheOwnerDepartment(t *testing.T) {
	f := authztest.New()
	owner := authz.Tuple{Object: authz.Object{Type: authz.TypeProject, ID: 1}, Relation: authz.Parent, Subject: authz.Subject{Type: authz.TypeDepartment, ID: 2}}
	if err := f.Write(context.Background(), nil, 1, []authz.Tuple{owner}, nil); err != nil {
		t.Fatal(err)
	}
	if ids, err := f.ListObjects(context.Background(), 1, authz.User(2), authz.CanView, authz.TypeProject); err != nil || len(ids) != 0 {
		t.Errorf("the owner department gave %v, %v", ids, err)
	}
}

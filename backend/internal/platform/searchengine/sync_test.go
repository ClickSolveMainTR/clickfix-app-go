package searchengine_test

import (
	"context"
	"errors"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine/meilitest"
)

type stubAdapter struct{ searchengine.Adapter }

func (stubAdapter) Spec() searchengine.Spec {
	return searchengine.Spec{ID: "things", Tenant: true, Labeled: true}
}

func doc(id, label string) searchengine.Document {
	return searchengine.Document{ID: id, Spec: "things", OrganizationID: 1, Labels: []string{label}}
}

func newIndexer(m *meilitest.Server) (*searchengine.Indexer, *searchengine.Client) {
	c := searchengine.NewClient(m.Config(), nil)
	return searchengine.NewIndexer(c, searchengine.NewRegistry(stubAdapter{}), nil, nil), c
}

// A record that changes while its old copy is being written ends up new, and
// one that disappears ends up removed.
func TestSyncFollowsChanges(t *testing.T) {
	m := meilitest.New(t)
	ix, c := newIndexer(m)
	ctx := context.Background()
	now := []searchengine.Document{doc("a", "department:1#can_view"), doc("b", "department:1#can_view")}
	fetch := func(context.Context) ([]searchengine.Document, error) { return now, nil }
	writes := 0
	m.OnUpsert = func() {
		if writes++; writes == 1 {
			now = []searchengine.Document{doc("a", "user:5")}
		}
	}
	if err := ix.Sync(ctx, "things", fetch); err != nil {
		t.Fatal(err)
	}
	if writes != 2 || m.Doc("things", "b") != nil {
		t.Fatalf("writes = %d, b = %v", writes, m.Doc("things", "b"))
	}
	for label, want := range map[string]int{"department:1#can_view": 0, "user:5": 1} {
		hits, err := c.Query(ctx, searchengine.Query{Specs: []string{"things"}, Q: "x", Filter: searchengine.LabelFilter(1, []string{label})})
		if err != nil || len(hits) != want {
			t.Errorf("%s finds %v, %v; want %d", label, hits, err, want)
		}
	}
	now = nil
	if err := ix.Sync(ctx, "things", fetch, "a"); err != nil || m.Doc("things", "a") != nil {
		t.Fatalf("deleted record: %v, %v", err, m.Doc("things", "a"))
	}
}

func TestSyncReportsErrors(t *testing.T) {
	m := meilitest.New(t)
	ix, _ := newIndexer(m)
	ctx := context.Background()
	down := errors.New("db down")
	if err := ix.Sync(ctx, "things", func(context.Context) ([]searchengine.Document, error) { return nil, down }); !errors.Is(err, down) {
		t.Errorf("fetch error = %v", err)
	}
	n := 0
	restless := func(context.Context) ([]searchengine.Document, error) {
		n++
		return []searchengine.Document{{ID: "a", Title: string(rune('a' + n))}}, nil
	}
	if err := ix.Sync(ctx, "things", restless); err == nil {
		t.Error("a record that never settles must be retried")
	}
	m.Fail = true
	if err := ix.Sync(ctx, "things", func(context.Context) ([]searchengine.Document, error) {
		return []searchengine.Document{doc("a", "user:5")}, nil
	}); err == nil {
		t.Error("a failed index task must be an error")
	}
}

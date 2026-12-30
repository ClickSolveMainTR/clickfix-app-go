package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeGitHub answers the App and Git Data API calls of a draft pull request
// and records what was asked.
type fakeGitHub struct {
	mu        sync.Mutex
	calls     []string
	perms     map[string]any
	refExists bool
	tree      map[string]any
	pull      map[string]any
	dispatch  map[string]any
}

func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, r.Method+" "+r.URL.Path)
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/shop/installation":
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 77, "permissions": map[string]string{"contents": "write", "pull_requests": "write", "metadata": "read"}})
	case r.Method == http.MethodPost && r.URL.Path == "/app/installations/77/access_tokens":
		g.perms, _ = body["permissions"].(map[string]any)
		_, _ = w.Write([]byte(`{"token": "ghs_x"}`))
	case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/shop":
		_, _ = w.Write([]byte(`{"default_branch": "main"}`))
	case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/shop/git/ref/heads/main":
		_, _ = w.Write([]byte(`{"object": {"sha": "base"}}`))
	case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/shop/git/commits/base":
		_, _ = w.Write([]byte(`{"tree": {"sha": "basetree"}}`))
	case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/shop/git/blobs":
		_, _ = w.Write([]byte(`{"sha": "blob1"}`))
	case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/shop/git/trees":
		g.tree = body
		_, _ = w.Write([]byte(`{"sha": "tree1"}`))
	case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/shop/git/commits":
		_, _ = w.Write([]byte(`{"sha": "commit1"}`))
	case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/shop/git/refs":
		if g.refExists {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{}`))
	case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/shop/pulls":
		g.pull = body
		_, _ = w.Write([]byte(`{"html_url": "https://github.com/acme/shop/pull/5"}`))
	case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/shop/pulls/5":
		_, _ = w.Write([]byte(`{"draft": true, "state": "open"}`))
	case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/shop/dispatches":
		g.dispatch = body
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func TestDraftPullRequestWritesOnlyANewBranch(t *testing.T) {
	g := &fakeGitHub{}
	srv := httptest.NewServer(g)
	defer srv.Close()
	s, _ := appService(t, srv.URL)
	ctx := context.Background()

	perms, err := s.InstallationPermissions(ctx, "acme/shop")
	if err != nil || perms["contents"] != "write" || perms["pull_requests"] != "write" {
		t.Fatalf("permissions %v %v", perms, err)
	}
	url, err := s.DraftPullRequest(ctx, DraftPullRequestInput{
		Repository: "acme/shop", Branch: "clickfix/night-1-abcd", Title: "Fix", Body: "Summary",
		Files: []FileChange{{Path: "a.go", Content: []byte("package a\n")}, {Path: "old.go", Delete: true}},
	})
	if err != nil || url != "https://github.com/acme/shop/pull/5" {
		t.Fatalf("url %q %v", url, err)
	}
	if g.perms["contents"] != "write" || g.perms["pull_requests"] != "write" || len(g.perms) != 2 {
		t.Fatalf("token permissions %v", g.perms)
	}
	entries := g.tree["tree"].([]any)
	if g.tree["base_tree"] != "basetree" || len(entries) != 2 || entries[0].(map[string]any)["sha"] != "blob1" || entries[1].(map[string]any)["sha"] != nil {
		t.Fatalf("tree %v", g.tree)
	}
	if g.pull["draft"] != true || g.pull["head"] != "clickfix/night-1-abcd" || g.pull["base"] != "main" {
		t.Fatalf("pull %v", g.pull)
	}
	for _, c := range g.calls {
		if strings.Contains(c, "/merge") || strings.HasPrefix(c, "PATCH") {
			t.Fatalf("unexpected call %s", c)
		}
	}

	// An existing branch is never moved.
	g.refExists = true
	if _, err := s.DraftPullRequest(ctx, DraftPullRequestInput{Repository: "acme/shop", Branch: "main", Title: "x", Files: []FileChange{{Path: "a.go"}}}); !errors.Is(err, ErrBranchExists) {
		t.Fatalf("err %v", err)
	}
	if _, err := s.DraftPullRequest(ctx, DraftPullRequestInput{Repository: "acme/shop", Branch: "b", Title: "x"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("no files: %v", err)
	}

	draft, err := s.PullRequestDraft(ctx, "acme/shop", "https://github.com/acme/shop/pull/5")
	if err != nil || !draft {
		t.Fatalf("draft %v %v", draft, err)
	}
	if _, err := s.PullRequestDraft(ctx, "acme/shop", "https://github.com/other/repo/pull/5"); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("other repo: %v", err)
	}

	if err := s.Dispatch(ctx, "acme/shop", "clickfix-night-agent", map[string]any{"run": "x"}); err != nil {
		t.Fatal(err)
	}
	if g.dispatch["event_type"] != "clickfix-night-agent" || g.perms["contents"] != "write" || len(g.perms) != 1 {
		t.Fatalf("dispatch %v perms %v", g.dispatch, g.perms)
	}
}

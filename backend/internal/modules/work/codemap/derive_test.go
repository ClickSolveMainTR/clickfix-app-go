package codemap

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func keys(ms []Module) []string {
	out := []string{}
	for _, m := range ms {
		out = append(out, m.Key)
	}
	return out
}

func TestDeriveFindsModulesUnderContainerFolders(t *testing.T) {
	files := []string{
		"README.md",
		"backend/internal/modules/billing/service.go",
		"backend/internal/modules/billing/handler/http.go",
		"backend/internal/modules/auth/login.go",
		"frontend/src/features/auth/page.tsx",
		"frontend/src/features/inbox/list.tsx",
		"packages/ui/src/modules/button/index.ts", // inside the packages/ui module
		"node_modules/x/modules/y/index.js",
		".github/workflows/ci.yml",
		"docs/modules/a/readme.md",
	}
	got := Derive(files, "")
	if want := []string{"backend/internal/modules/auth", "backend/internal/modules/billing", "frontend/src/features/auth", "frontend/src/features/inbox", "packages/ui"}; !reflect.DeepEqual(keys(got), want) {
		t.Fatalf("keys %v", keys(got))
	}
	names := map[string]string{}
	for _, m := range got {
		names[m.Key] = m.Name
	}
	if names["backend/internal/modules/auth"] != "backend/auth" || names["frontend/src/features/auth"] != "frontend/auth" || names["backend/internal/modules/billing"] != "billing" {
		t.Fatalf("names %v", names)
	}
	if got[1].Files != 2 || !reflect.DeepEqual(got[1].Paths, []string{"backend/internal/modules/billing/"}) {
		t.Fatalf("billing %+v", got[1])
	}
}

func TestDeriveFallsBackToTopLevelFolders(t *testing.T) {
	got := Derive([]string{"api/main.go", "web/index.html", "web/app.js", "main.go", "tests/a_test.go"}, "")
	if want := []string{"api", "web"}; !reflect.DeepEqual(keys(got), want) {
		t.Fatalf("keys %v", keys(got))
	}
	if Derive(nil, "") == nil || len(Derive([]string{"main.go"}, "")) != 0 {
		t.Fatal("no folders, no modules")
	}
}

func TestDeriveReadsCodeowners(t *testing.T) {
	owners := "# owners\n* @acme/all\n/api/ @acme/backend @ada # api team\n*.js @acme/js\nweb/ @acme/web\n"
	got := Derive([]string{"api/main.go", "web/app.js", "ops/run.sh"}, owners)
	by := map[string][]string{}
	for _, m := range got {
		by[m.Key] = m.Owners
	}
	if !reflect.DeepEqual(by["api"], []string{"@acme/backend", "@ada"}) || !reflect.DeepEqual(by["web"], []string{"@acme/web"}) || !reflect.DeepEqual(by["ops"], []string{"@acme/all"}) {
		t.Fatalf("owners %v", by)
	}
}

func TestDeriveKeepsTheLargestWhenThereAreTooMany(t *testing.T) {
	var files []string
	for i := 0; i < MaxModules+5; i++ {
		files = append(files, "modules/m"+string(rune('a'+i%26))+string(rune('a'+i/26))+"/x.go")
	}
	files = append(files, "modules/big/a.go", "modules/big/b.go")
	got := Derive(files, "")
	if len(got) != MaxModules {
		t.Fatalf("len %d", len(got))
	}
	found := false
	for _, m := range got {
		found = found || m.Key == "modules/big"
	}
	if !found {
		t.Fatal("the largest module was dropped")
	}
}

func TestGitHubReadListsFilesAndCodeowners(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/repos/acme/shop":
			_, _ = w.Write([]byte(`{"default_branch":"main"}`))
		case "/repos/acme/shop/branches/main":
			_, _ = w.Write([]byte(`{"commit":{"sha":"abc"}}`))
		case "/repos/acme/shop/git/trees/abc":
			_, _ = w.Write([]byte(`{"tree":[{"path":"api","type":"tree"},{"path":"api/main.go","type":"blob"}],"truncated":false}`))
		case "/repos/acme/shop/contents/.github/CODEOWNERS":
			http.NotFound(w, r)
		case "/repos/acme/shop/contents/CODEOWNERS":
			_, _ = w.Write([]byte(`{"encoding":"base64","content":"` + base64.StdEncoding.EncodeToString([]byte("* @a")) + `"}`))
		case "/repos/acme/none/branches/main":
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	snap, err := GitHub{API: srv.URL}.Read(context.Background(), "tok", "acme/shop", "")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Branch != "main" || snap.Commit != "abc" || !reflect.DeepEqual(snap.Files, []string{"api/main.go"}) || snap.Codeowners != "* @a" {
		t.Fatalf("%+v", snap)
	}
	if _, err := (GitHub{API: srv.URL}).Read(context.Background(), "tok", "acme/none", "main"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err %v", err)
	}
}

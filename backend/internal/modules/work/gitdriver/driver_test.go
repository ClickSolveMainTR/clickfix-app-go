package gitdriver

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"testing"
)

func TestGitHubRepository(t *testing.T) {
	for in, want := range map[string]string{
		"acme/app": "acme/app", " https://github.com/acme/app.git ": "acme/app",
		"git@github.com:acme/app.git": "acme/app", "github.com/acme/app/": "acme/app",
	} {
		if got, err := (GitHub{}).Repository(in); err != nil || got != want {
			t.Errorf("Repository(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "acme", "acme/app/tree/main", "https://gitlab.com/acme/app", "acme/..", "-acme/app"} {
		if _, err := (GitHub{}).Repository(in); !errors.Is(err, ErrRepository) {
			t.Errorf("Repository(%q) = %v, want ErrRepository", in, err)
		}
	}
}

func TestGitHubReceive(t *testing.T) {
	body := []byte(`{"repository":{"full_name":"acme/app"}}`)
	sign := func(secret string) http.Header {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		h := http.Header{}
		h.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		h.Set("X-GitHub-Event", "push")
		return h
	}
	event, err := (GitHub{}).Receive("secret", sign("secret"), body)
	if err != nil || event.Name != "push" || event.Repository != "acme/app" || len(event.Refs) != 0 {
		t.Fatalf("signed delivery = %+v, %v", event, err)
	}
	unsigned := http.Header{}
	unsigned.Set("X-GitHub-Event", "push")
	for name, header := range map[string]http.Header{"unsigned": unsigned, "other secret": sign("other")} {
		if _, err := (GitHub{}).Receive("secret", header, body); !errors.Is(err, ErrSignature) {
			t.Errorf("%s = %v, want ErrSignature", name, err)
		}
	}
	if _, err := (GitHub{}).Receive("secret", sign("secret"), append(body, ' ')); !errors.Is(err, ErrSignature) {
		t.Errorf("changed body = %v, want ErrSignature", err)
	}
}

func TestGitHubRefs(t *testing.T) {
	push := `{"ref":"refs/heads/feature/app-1","repository":{"html_url":"https://github.com/acme/app"},"commits":[{"id":"abc","message":"APP-2: fix\n\nbody","url":"javascript:alert(1)"}]}`
	refs, err := githubRefs("push", []byte(push))
	if err != nil || len(refs) != 2 || refs[0].URL != "https://github.com/acme/app/tree/feature/app-1" || refs[1].Title != "APP-2: fix" || refs[1].URL != "" {
		t.Fatalf("push = %+v, %v", refs, err)
	}
	pull := `{"pull_request":{"number":7,"title":"x","state":"closed","merged":true,"head":{"ref":"app-3"}}}`
	refs, err = githubRefs("pull_request", []byte(pull))
	if err != nil || len(refs) != 1 || refs[0].ID != "7" || refs[0].State != "merged" {
		t.Fatalf("pull_request = %+v, %v", refs, err)
	}
}

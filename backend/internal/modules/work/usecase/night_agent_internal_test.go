package usecase

import (
	"strings"
	"testing"
	"time"

	githubusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/integrations/github/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
)

func TestSafeNightFiles(t *testing.T) {
	ok := []githubusecase.FileChange{{Path: "internal/pdf/render.go", Content: []byte("x")}, {Path: "docs/a.md", Delete: true}}
	if files, reason := SafeNightFiles(ok); reason != "" || len(files) != 2 {
		t.Fatalf("ok: %v %q", files, reason)
	}
	if _, reason := SafeNightFiles(nil); reason != model.NightReasonNoChange {
		t.Fatalf("empty: %q", reason)
	}
	for _, p := range []string{
		"", "/etc/passwd", "../x", "a/../../x", "a//b", "./a", ".git/config", ".github/workflows/ci.yml", ".GitHub/x",
		".env", "config/.env.production", "deploy/key.pem", "id_rsa", "client_secret.json", "aws-credentials", "a\\b", "a/./b",
	} {
		if _, reason := SafeNightFiles([]githubusecase.FileChange{{Path: p}}); reason != model.NightReasonUnsafeChange {
			t.Errorf("%q passed", p)
		}
	}
	big := []githubusecase.FileChange{{Path: "a", Content: make([]byte, maxNightFileBytes+1)}}
	if _, reason := SafeNightFiles(big); reason != model.NightReasonUnsafeChange {
		t.Error("big file passed")
	}
	dup := []githubusecase.FileChange{{Path: "a"}, {Path: "a"}}
	if _, reason := SafeNightFiles(dup); reason != model.NightReasonUnsafeChange {
		t.Error("duplicate passed")
	}
}

func TestNightWindow(t *testing.T) {
	ist, _ := time.LoadLocation("Europe/Istanbul")
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, ist) }
	for _, c := range []struct {
		now  time.Time
		ok   bool
		from time.Time
	}{
		{at(30, 11), false, time.Time{}}, // Wednesday, working
		{at(30, 21), true, at(30, 18)},   // Wednesday night
		{at(31, 3), true, at(30, 18)},    // Thursday before work
		{time.Date(2027, 1, 2, 12, 0, 0, 0, ist), true, time.Date(2027, 1, 1, 18, 0, 0, 0, ist)}, // Saturday
		{time.Date(2027, 1, 4, 8, 0, 0, 0, ist), true, time.Date(2027, 1, 1, 18, 0, 0, 0, ist)},  // Monday morning
	} {
		from, ok := NightWindow(c.now, ist, 9, 18)
		if ok != c.ok || !from.Equal(c.from) {
			t.Errorf("%v: %v %v", c.now, from, ok)
		}
	}
}

func TestNightTextMasksPersonalData(t *testing.T) {
	if title := nightTitle(7, "ayse@example.com faturası"); strings.Contains(title, "ayse@") || strings.Contains(title, "PII_") || !strings.Contains(title, "#7") {
		t.Fatalf("title %q", title)
	}
	if httpsURL("http://x") != "" || httpsURL("https://x y") != "" || httpsURL("https://preview.example.com/a") == "" {
		t.Fatal("httpsURL")
	}
}

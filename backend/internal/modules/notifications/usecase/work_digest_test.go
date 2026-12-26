package usecase

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/providers"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestWorkPreferencesAndDailyDigest is TMS-19: a switched off event sends
// nothing, a daily digest is one e-mail, and held e-mails follow later changes.
func TestWorkPreferencesAndDailyDigest(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var userID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, password_hash, name, surname, status, locale) VALUES ($1, 'x', 'Ayşe', 'Agent', 'active', 'tr') RETURNING id`,
		"wd-"+uuid.NewString()[:8]+"@example.test").Scan(&userID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) })
	svc := New(db.New(pool), nil, []providers.Provider{providers.InappProvider{}, providers.NoopProvider{Name: "email", Log: slog.Default()}}, slog.Default()).
		WithAppURL("https://app.example.test/")

	count := func(where string) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+where, userID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const sentMails = `notifications WHERE user_id = $1 AND channel = 'email'`
	const pending = `notification_digest_items WHERE user_id = $1 AND digested_at IS NULL`
	update := func(in model.PreferencesUpdate) {
		t.Helper()
		if _, err := svc.UpdatePreferences(ctx, userID, in); err != nil {
			t.Fatal(err)
		}
	}
	notify := func(event, link string) {
		t.Helper()
		if err := svc.NotifyEvent(ctx, NotifyInput{Event: event, UserIDs: []int64{userID}, Vars: map[string]string{"title": event}, ActionURL: link}); err != nil {
			t.Fatal(err)
		}
	}

	daily, hour := model.DigestDaily, 0
	update(model.PreferencesUpdate{
		EmailDigest: &daily, DigestHour: &hour,
		EventChannels: map[string]map[string]bool{
			EventWorkTaskStatusChanged: {"inapp": false, "email": false, "push": false},
			EventWorkTaskAssigned:      {"email": true},
		},
	})
	notify(EventWorkTaskStatusChanged, "/work/tasks/off")
	if n := count(`notifications WHERE user_id = $1`) + count(pending); n != 0 {
		t.Fatalf("switched off event produced %d rows", n)
	}

	notify(EventWorkTaskAssigned, "/work/tasks/one")
	notify(EventWorkTaskAssigned, "/work/tasks/two")
	if count(sentMails) != 0 || count(pending) != 2 {
		t.Fatalf("e-mails must be held: sent=%d held=%d", count(sentMails), count(pending))
	}
	if _, err := svc.ProcessDigests(ctx); err != nil {
		t.Fatal(err)
	}
	var body string
	if err := pool.QueryRow(ctx, `SELECT body FROM `+sentMails, userID).Scan(&body); err != nil || count(sentMails) != 1 {
		t.Fatalf("want one digest e-mail: %d %v", count(sentMails), err)
	}
	for _, want := range []string{"https://app.example.test/work/tasks/one", "https://app.example.test/work/tasks/two"} {
		if !strings.Contains(body, want) {
			t.Fatalf("digest lacks %s: %s", want, body)
		}
	}

	// Held, then the event is switched off: it is dropped.
	notify(EventWorkTaskAssigned, "/work/tasks/three")
	update(model.PreferencesUpdate{EventChannels: map[string]map[string]bool{EventWorkTaskAssigned: {"email": false}}})
	off := model.DigestOff
	update(model.PreferencesUpdate{EmailDigest: &off})
	if _, err := svc.ProcessDigests(ctx); err != nil {
		t.Fatal(err)
	}
	if count(sentMails) != 1 || count(pending) != 0 {
		t.Fatalf("dropped item: sent=%d held=%d", count(sentMails), count(pending))
	}

	// Held, then the digest is switched off: it goes out on the next sweep.
	update(model.PreferencesUpdate{EmailDigest: &daily, EventChannels: map[string]map[string]bool{EventWorkTaskAssigned: {"email": true}}})
	notify(EventWorkTaskAssigned, "/work/tasks/four")
	update(model.PreferencesUpdate{EmailDigest: &off})
	if _, err := svc.ProcessDigests(ctx); err != nil {
		t.Fatal(err)
	}
	if count(sentMails) != 2 || count(pending) != 0 {
		t.Fatalf("held item after digest off: sent=%d held=%d", count(sentMails), count(pending))
	}
}

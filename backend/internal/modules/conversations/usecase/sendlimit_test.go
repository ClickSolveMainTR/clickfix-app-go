package usecase

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
)

// fakeQuota answers like the entitlements engine for one limit feature.
type fakeQuota struct {
	limit     int64
	unlimited bool
	err       error
}

func (f fakeQuota) CheckLimit(_ context.Context, _ int64, key string, used, delta int64) (entitlement.Decision, error) {
	if f.err != nil {
		return entitlement.Decision{}, f.err
	}
	return entitlement.Check(entitlement.Value{Feature: key, Kind: "limit", Limit: f.limit, Unlimited: f.unlimited, Enforcement: "hard"}, used, delta)
}

func TestSendPeriodUsesTurkeyMonth(t *testing.T) {
	// 31 Dec 21:30 UTC is already 1 Jan in Turkey.
	got := sendPeriod(time.Date(2026, 12, 31, 21, 30, 0, 0, time.UTC))
	if got.Time != time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC) {
		t.Fatalf("period=%v", got.Time)
	}
}

func TestQuotaBlockOnlyStopsAFullNumber(t *testing.T) {
	ctx := context.Background()
	s := &Service{quota: fakeQuota{limit: 2}}
	if err := s.quotaBlock(ctx, 1, 1); err != nil {
		t.Fatalf("room left: %v", err)
	}
	err := s.quotaBlock(ctx, 1, 2)
	var e *entitlement.Error
	if !errors.As(err, &e) || e.Code != CodeWhatsAppSendLimit || e.Feature != FeatureWhatsAppMessages || e.Limit != 2 || e.Used != 2 {
		t.Fatalf("full number=%v", err)
	}
	if !isSendLimit(err) {
		t.Fatal("isSendLimit misses the limit error")
	}
	// Other gates (no plan, read-only subscription) are not this rule's call.
	for _, code := range []string{entitlement.CodeFeatureRequired, entitlement.CodeReadOnly} {
		s.quota = fakeQuota{err: &entitlement.Error{Code: code}}
		if err := s.quotaBlock(ctx, 1, 100); err != nil {
			t.Fatalf("%s blocked a send: %v", code, err)
		}
	}
	s.quota = fakeQuota{unlimited: true}
	if err := s.quotaBlock(ctx, 1, 1_000_000); err != nil {
		t.Fatalf("unlimited: %v", err)
	}
	boom := errors.New("redis down")
	s.quota = fakeQuota{err: boom}
	if err := s.quotaBlock(ctx, 1, 0); !errors.Is(err, boom) {
		t.Fatalf("infrastructure error=%v", err)
	}
}

func TestWhatsAppSendReservations(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	q := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	org := q("INSERT INTO organizations(slug,name) VALUES($1,'Limit Org') RETURNING id", "sendlimit-"+uuid.NewString())
	defer func() { _, _ = pool.Exec(ctx, "DELETE FROM organizations WHERE id=$1", org) }()
	inst := q("INSERT INTO channel_instances(organization_id,channel_type,name) VALUES($1,'whatsapp','Main') RETURNING id", org)
	contact := q("INSERT INTO contacts(organization_id,name) VALUES($1,'Ali') RETURNING id", org)
	conv := q("INSERT INTO conversations(organization_id,number,contact_id,channel_type,source,channel_instance_id) VALUES($1,1,$2,'whatsapp','inbound',$3) RETURNING id", org, contact, inst)
	message := func() db.Message {
		id := q("INSERT INTO messages(organization_id,conversation_id,channel_instance_id,direction,sender_type,status) VALUES($1,$2,$3,'out','agent','queued') RETURNING id", org, conv, inst)
		return db.Message{ID: id, OrganizationID: org}
	}
	now := time.Date(2027, 1, 15, 10, 0, 0, 0, time.UTC)
	svc := New(repository.New(pool, db.New(pool)), nil, nil).WithSendQuota(fakeQuota{limit: 2}).WithClock(func() time.Time { return now })
	counts := func(want string, used, reserved int) {
		t.Helper()
		var u, r int
		if err := pool.QueryRow(ctx, "SELECT used, reserved FROM whatsapp_send_counts WHERE channel_instance_id=$1 AND period_start=$2", inst, sendPeriod(now)).Scan(&u, &r); err != nil {
			t.Fatalf("%s: %v", want, err)
		}
		if u != used || r != reserved {
			t.Fatalf("%s: used=%d reserved=%d, want %d/%d", want, u, r, used, reserved)
		}
	}
	count := func(m db.Message) {
		t.Helper()
		if err := svc.store.InTx(ctx, func(ctx context.Context, tx *repository.Tx) error { return countSend(ctx, tx, org, m.ID) }); err != nil {
			t.Fatal(err)
		}
	}

	// A reply inside the window is counted.
	reply := message()
	if err := svc.reserveSend(ctx, reply, inst, false); err != nil {
		t.Fatal(err)
	}
	counts("reply reserved", 0, 1)
	count(reply)
	counts("reply counted", 1, 0)

	// A business-initiated template fits the last slot; a retried delivery
	// keeps its slot instead of taking a second one.
	tmpl := message()
	for i := 0; i < 2; i++ {
		if err := svc.reserveSend(ctx, tmpl, inst, true); err != nil {
			t.Fatal(err)
		}
	}
	counts("template reserved once", 1, 1)

	// The number is full: a new business-initiated message stops ...
	blocked := message()
	if err := svc.reserveSend(ctx, blocked, inst, true); !isSendLimit(err) {
		t.Fatalf("full number let a template through: %v", err)
	}
	counts("blocked takes nothing", 1, 1)
	// ... but a reply inside the window still goes out and counts.
	late := message()
	if err := svc.reserveSend(ctx, late, inst, false); err != nil {
		t.Fatalf("reply blocked: %v", err)
	}
	counts("reply past the limit", 1, 2)

	// A failed send gives its slot back, once.
	for i := 0; i < 2; i++ {
		if err := svc.releaseSend(ctx, org, late.ID); err != nil {
			t.Fatal(err)
		}
	}
	counts("failed send released", 1, 1)

	// Meta rejects a sent template later: it stops counting, and a repeated
	// webhook changes nothing.
	count(tmpl)
	counts("template counted", 2, 0)
	count(tmpl)
	counts("counted once", 2, 0)
	for i := 0; i < 2; i++ {
		if err := svc.releaseSend(ctx, org, tmpl.ID); err != nil {
			t.Fatal(err)
		}
	}
	counts("rejected template refunded", 1, 0)

	// A refunded message sent again (Retry) takes a slot again.
	if err := svc.reserveSend(ctx, tmpl, inst, true); err != nil {
		t.Fatal(err)
	}
	counts("resent template", 1, 1)

	// A new month starts from zero.
	now = time.Date(2027, 2, 1, 9, 0, 0, 0, time.UTC)
	next := message()
	if err := svc.reserveSend(ctx, next, inst, true); err != nil {
		t.Fatalf("new month: %v", err)
	}
	counts("new month", 0, 1)

	// Off: nothing is released or written without a quota.
	off := New(repository.New(pool, db.New(pool)), nil, nil)
	if off.sendLimitApplies(channels.Instance{Type: channels.TypeWhatsApp}) {
		t.Fatal("limit applies without a quota")
	}
	if !svc.sendLimitApplies(channels.Instance{Type: channels.TypeWhatsApp}) || svc.sendLimitApplies(channels.Instance{Type: channels.TypeEmail}) {
		t.Fatal("limit applies only to WhatsApp")
	}
	if err := off.releaseSend(ctx, org, next.ID); err != nil {
		t.Fatal(err)
	}
	counts("off changes nothing", 0, 1)
}

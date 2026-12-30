package usecase

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// limits is an entitlement engine with fixed values per feature; a feature
// without a value is unlimited, as a plan without a limit for it.
type limits map[string]int64

func (l limits) Require(context.Context, int64, string) error { return nil }
func (l limits) RequireWritable(context.Context, int64) error  { return nil }
func (l limits) CheckLimit(_ context.Context, _ int64, key string, used, delta int64) (entitlement.Decision, error) {
	limit, ok := l[key]
	return entitlement.Check(entitlement.Value{Kind: "limit", Limit: limit, Unlimited: !ok, Enforcement: "hard"}, used, delta)
}

// CF-175: with the limit turned on, a WhatsApp number needs room in the plan's
// channel limit and in its WhatsApp number limit; other channel types only in
// the first. Turned off (the default) only the channel limit counts.
func TestWhatsAppNumberLimit(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var org int64
	slug := "wa-limit-" + uuid.NewString()[:8]
	if err := pool.QueryRow(ctx, "INSERT INTO organizations(name, slug) VALUES($1, $1) RETURNING id", slug).Scan(&org); err != nil {
		t.Fatal(err)
	}
	add := func(kind string) {
		t.Helper()
		if _, err := pool.Exec(ctx, "INSERT INTO channel_instances(organization_id, channel_type, name, external_id, credentials_enc) VALUES($1, $2, $2, gen_random_uuid()::text, 'sealed')", org, kind); err != nil {
			t.Fatal(err)
		}
	}
	add(channels.TypeWhatsApp)
	add("telegram")
	s := New(db.New(pool), nil, nil).WithWhatsAppNumberLimit(true)
	limited := func(err error) bool {
		var e *entitlement.Error
		return errors.As(err, &e)
	}
	for _, tc := range []struct {
		name    string
		limits  limits
		kind    string
		blocked bool
	}{
		{"no limits (default)", limits{}, channels.TypeWhatsApp, false},
		{"room in both", limits{FeatureChannels: 5, FeatureWhatsAppNumbers: 2}, channels.TypeWhatsApp, false},
		{"whatsapp numbers full", limits{FeatureChannels: 5, FeatureWhatsAppNumbers: 1}, channels.TypeWhatsApp, true},
		{"whatsapp numbers full, other channel", limits{FeatureChannels: 5, FeatureWhatsAppNumbers: 1}, "telegram", false},
		{"channels full", limits{FeatureChannels: 2, FeatureWhatsAppNumbers: 5}, channels.TypeWhatsApp, true},
		{"channels full, other channel", limits{FeatureChannels: 2}, "telegram", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := s.WithEntitlements(tc.limits).checkLimit(ctx, org, tc.kind)
			if tc.blocked != limited(err) || (!tc.blocked && err != nil) {
				t.Fatalf("err = %v, want blocked %v", err, tc.blocked)
			}
		})
	}
	off := New(db.New(pool), nil, nil).WithWhatsAppNumberLimit(false)
	if err := off.WithEntitlements(limits{FeatureChannels: 5, FeatureWhatsAppNumbers: 1}).checkLimit(ctx, org, channels.TypeWhatsApp); err != nil {
		t.Fatalf("limit checked while turned off: %v", err)
	}
	// A removed number frees its place.
	if _, err := pool.Exec(ctx, "UPDATE channel_instances SET deleted_at = now() WHERE organization_id = $1 AND channel_type = $2", org, channels.TypeWhatsApp); err != nil {
		t.Fatal(err)
	}
	if err := s.WithEntitlements(limits{FeatureWhatsAppNumbers: 1}).checkLimit(ctx, org, channels.TypeWhatsApp); err != nil {
		t.Fatalf("removed number still counted: %v", err)
	}
}

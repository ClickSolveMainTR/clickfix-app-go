package billing_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
)

// TestOrganizationLockKeepsInsertsFlowing pins CF-255: the per-organization
// billing/credit lock serializes its holders but must not block inserts that
// reference the organization (their foreign key check takes FOR KEY SHARE).
// Blocking them deadlocked AI credit reservations with conversation locks.
func TestOrganizationLockKeepsInsertsFlowing(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is required for billing lock integration tests")
	}
	ctx := context.Background()
	holder, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close(ctx) })
	other, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close(ctx) })

	var org int64
	if err := holder.QueryRow(ctx, "INSERT INTO organizations (slug, name) VALUES ($1, 'Lock') RETURNING id", "lk-"+uuid.NewString()[:12]).Scan(&org); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = holder.Exec(ctx, "DELETE FROM outbox_events WHERE organization_id=$1", org)
		_, _ = holder.Exec(ctx, "DELETE FROM organizations WHERE id=$1", org)
	})
	if _, err := other.Exec(ctx, "SET lock_timeout = '2s'"); err != nil {
		t.Fatal(err)
	}

	locks := map[string]func(pgx.Tx) error{
		"BillingLockOrganizationID": func(tx pgx.Tx) error {
			_, err := db.New(tx).BillingLockOrganizationID(ctx, org)
			return err
		},
		"ai_wallet_reserve": func(tx pgx.Tx) error {
			var funded bool
			return tx.QueryRow(ctx, "SELECT ai_wallet_reserve($1, $2, 1)", org, uuid.New()).Scan(&funded)
		},
	}
	// ai_wallet_release and billing_capture_revenue need a funded reservation or
	// an invoice to reach their lock; check their source instead.
	var strict int
	if err := holder.QueryRow(ctx, `SELECT count(*) FROM pg_proc WHERE proname IN ('ai_wallet_reserve','ai_wallet_release','billing_capture_revenue') AND prosrc ~ 'organizations WHERE id=org_id FOR UPDATE'`).Scan(&strict); err != nil {
		t.Fatal(err)
	}
	if strict != 0 {
		t.Fatalf("%d credit/revenue functions still lock organizations FOR UPDATE", strict)
	}
	for name, lock := range locks {
		t.Run(name, func(t *testing.T) {
			tx, err := holder.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if err := lock(tx); err != nil {
				t.Fatal(err)
			}
			// An insert referencing the organization goes through while the lock is held.
			if _, err := other.Exec(ctx, "INSERT INTO outbox_events (event_name, payload, organization_id) VALUES ('test.lock', '{}', $1)", org); err != nil {
				t.Fatalf("insert blocked by %s: %v", name, err)
			}
			// Another holder still waits: the lock keeps serializing.
			_, err = db.New(other).BillingLockOrganizationID(ctx, org)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
				t.Fatalf("second lock holder = %v, want lock timeout", err)
			}
		})
	}
}

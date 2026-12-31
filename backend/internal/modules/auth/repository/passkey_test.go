package repository_test

import (
	"context"
	"errors"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/auth/repository"
	"github.com/google/uuid"
)

// Deleting a passkey once reported success without removing the row, so the
// "removed" passkey could still sign in.
func TestDeletePasskeyByUUID(t *testing.T) {
	f := deletionSetup(t)
	ctx := context.Background()
	var id uuid.UUID
	if e := f.p.QueryRow(ctx, "INSERT INTO webauthn_credentials(user_id,credential_id,public_key) VALUES($1,gen_random_uuid()::text,'key') RETURNING uuid", f.u.ID).Scan(&id); e != nil {
		t.Fatal(e)
	}
	left := func() int {
		return f.count(t, "SELECT count(*) FROM webauthn_credentials WHERE uuid=$1", id)
	}

	if e := f.r.DeletePasskeyByUUID(ctx, uuid.New(), id); !errors.Is(e, repository.ErrNotFound) {
		t.Fatalf("another user: got %v, want ErrNotFound", e)
	}
	if left() != 1 {
		t.Fatal("another user removed the passkey")
	}
	if e := f.r.DeletePasskeyByUUID(ctx, f.u.UUID, id); e != nil {
		t.Fatal(e)
	}
	if left() != 0 {
		t.Fatal("passkey still stored after delete")
	}
	if e := f.r.DeletePasskeyByUUID(ctx, f.u.UUID, id); !errors.Is(e, repository.ErrNotFound) {
		t.Fatalf("second delete: got %v, want ErrNotFound", e)
	}
}

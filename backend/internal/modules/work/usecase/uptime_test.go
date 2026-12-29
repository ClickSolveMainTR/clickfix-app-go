package usecase

import (
	"testing"
	"time"
)

func TestKumaState(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	name, up, message, at, ok, err := kumaState([]byte(`{"heartbeat":{"status":0,"time":"2026-12-29 11:59:00.123","msg":"timeout"},"monitor":{"name":" Web "},"msg":"x"}`), now)
	if err != nil || !ok || up || name != "Web" || message != "timeout" || !at.Equal(time.Date(2026, 12, 29, 11, 59, 0, 123_000_000, time.UTC)) {
		t.Fatalf("down = (%q, %v, %q, %v, %v, %v)", name, up, message, at, ok, err)
	}
	for _, body := range []string{
		`{"heartbeat":null,"monitor":null,"msg":"Testing"}`,
		`{"heartbeat":{"status":2},"monitor":{"name":"Web"}}`,
		`{"heartbeat":{"status":3},"monitor":{"name":"Web"}}`,
	} {
		if _, _, _, _, ok, err := kumaState([]byte(body), now); ok || err != nil {
			t.Errorf("%s = (%v, %v), want ignored", body, ok, err)
		}
	}
	if _, _, _, _, _, err := kumaState([]byte("status=down"), now); err == nil {
		t.Error("a body that is not JSON must be refused")
	}
}

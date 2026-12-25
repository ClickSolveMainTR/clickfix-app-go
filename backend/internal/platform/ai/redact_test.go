package ai

import (
	"strings"
	"testing"
)

// CF-272: provider error text never carries a key into logs or ai_runs.
func TestRejectionDetailRedactsKeys(t *testing.T) {
	key := "sk-proj-AbCdEf0123456789xyz"
	for _, tc := range []struct{ body, want string }{
		{`{"error":{"type":"invalid_request_error","message":"Incorrect API key provided: sk-proj-****************9xyz. You can find your API key at ..."}}`,
			"invalid_request_error: Incorrect API key provided: [redacted]. You can find your API key at ..."},
		{`{"error":{"type":"authentication_error","message":"key ` + key + ` is not valid"}}`, "authentication_error: key [redacted] is not valid"},
		{`{"error":{"type":"x","message":"API key AIzaSyA1234567890abcdef not valid; header Bearer abcdefgh12345678"}}`, "x: API key [redacted] not valid; header [redacted]"},
		// Ordinary words are kept.
		{`{"error":{"type":"invalid_request_error","message":"unknown task-reply-schema in tools"}}`, "invalid_request_error: unknown task-reply-schema in tools"},
	} {
		if got := rejectionDetail(strings.NewReader(tc.body), key); got != tc.want {
			t.Errorf("got  %q\nwant %q", got, tc.want)
		}
	}
	if got := redactSecrets("short", "abc"); got != "short" {
		t.Fatalf("short key: %q", got)
	}
}

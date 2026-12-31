package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
)

// An unknown cancel reason is refused before anything is canceled (CF-270 B5).
func TestCancelRefusesUnknownReason(t *testing.T) {
	h := &Handler{} // no service: reaching it would panic
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"immediate":false,"reason":"<script>"}`))
	r.SetPathValue("subscription", uuid.NewString())
	r = r.WithContext(orgctx.WithScope(r.Context(), orgctx.Scope{ID: 1}))
	w := httptest.NewRecorder()
	h.Cancel(w, r)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "reason") {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
}

package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
)

// A full WhatsApp number answers 403 with its own code and a translated
// message (CF-175), not a 500.
func TestWriteErrorSendLimit(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/v1/tenant/conversations/x/messages", nil)
	r.Header.Set("Accept-Language", "en")
	w := httptest.NewRecorder()
	writeError(w, r, fmt.Errorf("post: %w", &entitlement.Error{Code: usecase.CodeWhatsAppSendLimit, Feature: usecase.FeatureWhatsAppMessages, Limit: 1000, Used: 1000}))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status=%d", w.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	raw := w.Body.String()
	if !strings.Contains(raw, usecase.CodeWhatsAppSendLimit) || !strings.Contains(raw, "monthly message limit") || !strings.Contains(raw, usecase.FeatureWhatsAppMessages) {
		t.Fatalf("body=%s", raw)
	}
}

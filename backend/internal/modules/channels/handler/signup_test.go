package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/channels/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/channels/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels/whatsapp"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
)

// A signup Meta finished without the account answers its own code before
// anything reaches Meta (CF-175).
func TestWhatsAppSignupWithoutAccount(t *testing.T) {
	t.Parallel()
	h := handler.New(usecase.New(nil, channels.NewRegistry(), nil), nil, nil, nil).
		WithProviders(handler.Providers{WhatsApp: whatsapp.New(whatsapp.Config{BaseURL: "http://127.0.0.1:1"})})
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"code":"abc","waba_id":""}`))
	r = r.WithContext(orgctx.WithScope(r.Context(), orgctx.Scope{ID: 1}))
	w := httptest.NewRecorder()
	h.WhatsAppSignup(w, r)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), handler.CodeMissingWABA) {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
}

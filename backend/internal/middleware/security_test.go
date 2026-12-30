package middleware

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

// CF-278: HSTS on HTTPS and in production, never on local plain HTTP.
func TestSecurityHeadersHSTS(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	cases := []struct {
		name       string
		production bool
		tls        bool
		forwarded  string
		want       string
	}{
		{name: "local http", want: ""},
		{name: "local http with a forged forwarded proto", forwarded: "https", want: ""},
		{name: "tls connection", tls: true, want: HSTSValue},
		{name: "production behind the proxy", production: true, want: HSTSValue},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/v1/health", nil)
			if tc.tls {
				req.TLS = &tls.ConnectionState{}
			}
			if tc.forwarded != "" {
				req.Header.Set("X-Forwarded-Proto", tc.forwarded)
			}
			rr := httptest.NewRecorder()
			SecurityHeadersWith(SecurityOptions{Production: tc.production})(ok).ServeHTTP(rr, req)
			if got := rr.Header().Get("Strict-Transport-Security"); got != tc.want {
				t.Fatalf("Strict-Transport-Security = %q, want %q", got, tc.want)
			}
			if rr.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatal("baseline headers missing")
			}
		})
	}
}

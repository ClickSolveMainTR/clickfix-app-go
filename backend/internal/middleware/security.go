package middleware

import "net/http"

// HSTSValue matches the web app's Strict-Transport-Security header
// (frontend/src/config/security-headers.ts), so the API and the web keep
// the same policy (CF-278).
const HSTSValue = "max-age=31536000; includeSubDomains"

// SecurityOptions tune SecurityHeadersWith.
type SecurityOptions struct {
	// Production sends HSTS on every response. In production the API sits
	// behind a TLS terminator, so requests reach it over plain HTTP while
	// browsers only ever see HTTPS (browsers ignore HSTS on HTTP anyway).
	Production bool
}

// SecurityHeadersWith sets the API security headers. Strict-Transport-Security
// is sent when the connection itself is TLS or in production; local
// development over plain HTTP gets none, so it never pins localhost to
// HTTPS. Forwarded headers are not trusted for this decision.
func SecurityHeadersWith(opts SecurityOptions) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
			if opts.Production || r.TLS != nil {
				h.Set("Strict-Transport-Security", HSTSValue)
			}
			next.ServeHTTP(w, r)
		})
	}
}

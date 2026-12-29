package oidc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiscover(t *testing.T) {
	t.Parallel()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(Metadata{Issuer: srv.URL + "/ok/", AuthorizationEndpoint: "a", TokenEndpoint: "t", JWKSURI: "k"})
		case "/other/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(Metadata{Issuer: "https://idp.example.com"})
		case "/moved/.well-known/openid-configuration":
			http.Redirect(w, r, "/ok/.well-known/openid-configuration", http.StatusFound)
		case "/html/.well-known/openid-configuration":
			_, _ = w.Write([]byte("<html>"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	client := srv.Client()
	client.CheckRedirect = OrganizationClient().CheckRedirect
	for _, issuer := range []string{srv.URL + "/ok", srv.URL + "/ok/"} {
		m, err := Discover(context.Background(), client, issuer)
		// The published spelling is kept: id_tokens carry exactly that issuer.
		if err != nil || m.Issuer != srv.URL+"/ok/" || m.TokenEndpoint != "t" {
			t.Fatalf("%s: %+v %v", issuer, m, err)
		}
	}
	for _, path := range []string{"/other", "/moved", "/html", "/missing"} {
		if _, err := Discover(context.Background(), client, srv.URL+path); err == nil {
			t.Errorf("%s accepted", path)
		}
	}
}

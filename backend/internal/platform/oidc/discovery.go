package oidc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Metadata is the subset of an OpenID Provider's discovery document needed
// for the authorization-code flow.
type Metadata struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
}

// Discover reads {issuer}/.well-known/openid-configuration. The document must
// name the same issuer (a trailing slash aside), so one host cannot answer
// for another. Endpoint URLs are returned as published; callers validate them.
func Discover(ctx context.Context, client *http.Client, issuer string) (Metadata, error) {
	base := strings.TrimRight(issuer, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/.well-known/openid-configuration", nil)
	if err != nil {
		return Metadata{}, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return Metadata{}, fmt.Errorf("oidc: discovery: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return Metadata{}, fmt.Errorf("oidc: discovery: status %d", res.StatusCode)
	}
	var m Metadata
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&m); err != nil {
		return Metadata{}, fmt.Errorf("oidc: discovery: %w", err)
	}
	if strings.TrimRight(m.Issuer, "/") != base {
		return Metadata{}, fmt.Errorf("oidc: discovery: issuer mismatch")
	}
	return m, nil
}

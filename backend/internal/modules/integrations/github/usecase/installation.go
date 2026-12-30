package usecase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/golang-jwt/jwt/v5"
)

// ErrAppNotInstalled: the GitHub App is not installed on the repository, or
// the repository does not exist. GitHub answers both alike.
var ErrAppNotInstalled = errors.New("github app is not installed on the repository")

// DefaultAPI is GitHub's REST API.
const DefaultAPI = "https://api.github.com"

// RepositoryAccess asks for a short-lived installation token of the platform's
// GitHub App (CF-292). It works only on a repository whose owner installed the
// App: that installation is the customer's consent. The token is limited to
// that one repository and to the permissions asked for (contents: read to read
// code). It is never stored; it ends within an hour.
func (s *Service) RepositoryAccess(ctx context.Context, repository string, permissions map[string]string) (string, error) {
	owner, name, ok := strings.Cut(repository, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", ErrInvalidRequest
	}
	row, err := s.q.GetGitHubAppSettings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotConfigured
	}
	if err != nil {
		return "", err
	}
	appID := strings.TrimSpace(row.AppID)
	if appID == "" || !row.PrivateKeyEnc.Valid || row.PrivateKeyEnc.String == "" {
		return "", ErrNotConfigured
	}
	pem, err := s.box.Decrypt(row.PrivateKeyEnc.String)
	if err != nil {
		return "", fmt.Errorf("decrypt private key: %w", err)
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(pem))
	if err != nil {
		return "", fmt.Errorf("github app private key: %w", err)
	}
	now := s.clock()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.RegisteredClaims{
		// GitHub allows 60 seconds of clock drift backwards and at most ten minutes.
		IssuedAt:  jwt.NewNumericDate(now.Add(-60 * time.Second)),
		ExpiresAt: jwt.NewNumericDate(now.Add(9 * time.Minute)),
		Issuer:    appID,
	}).SignedString(key)
	if err != nil {
		return "", err
	}

	var inst struct {
		ID int64 `json:"id"`
	}
	path := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/installation"
	if status, err := s.githubCall(ctx, http.MethodGet, path, signed, nil, &inst); err != nil {
		if status == http.StatusNotFound {
			return "", ErrAppNotInstalled
		}
		return "", err
	}
	var tok struct {
		Token string `json:"token"`
	}
	body := map[string]any{"repositories": []string{name}, "permissions": permissions}
	if _, err := s.githubCall(ctx, http.MethodPost, "/app/installations/"+strconv.FormatInt(inst.ID, 10)+"/access_tokens", signed, body, &tok); err != nil {
		return "", err
	}
	if tok.Token == "" {
		return "", errors.New("github returned no installation token")
	}
	return tok.Token, nil
}

func (s *Service) clock() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) githubCall(ctx context.Context, method, path, bearer string, body any, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(raw)
	}
	base := s.API
	if base == "" {
		base = DefaultAPI
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := s.HTTP
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return res.StatusCode, err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return res.StatusCode, fmt.Errorf("github %s %s: %d", method, path, res.StatusCode)
	}
	return res.StatusCode, json.Unmarshal(raw, out)
}

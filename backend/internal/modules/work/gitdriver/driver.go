// Package gitdriver is what the work module needs from a git host (TMS-54).
// GitHub is the only driver; GitLab is out of scope.
package gitdriver

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
)

var (
	// ErrSignature: the delivery is unsigned or signed with another secret.
	ErrSignature = errors.New("gitdriver: invalid webhook signature")
	// ErrPayload: the signed body is not what the host sends.
	ErrPayload = errors.New("gitdriver: invalid webhook payload")
	// ErrRepository: not a repository name of the host.
	ErrRepository = errors.New("gitdriver: invalid repository")
)

// Event is a verified delivery.
type Event struct {
	// Name is the host's event name: ping, push, pull_request...
	Name string
	// Repository is the full name the event is about.
	Repository string
	// Refs are the branches, commits and pull requests the event tells about.
	Refs []Ref
}

// Driver is one git host.
type Driver interface {
	// Repository normalizes what a person typed to the host's full name.
	Repository(input string) (string, error)
	// Receive verifies the signature over the exact body before reading it.
	Receive(secret string, header http.Header, body []byte) (Event, error)
}

// Drivers by the provider name stored on a link.
var Drivers = map[string]Driver{ProviderGitHub: GitHub{}}

// ProviderGitHub is the provider name of the GitHub driver.
const ProviderGitHub = "github"

// GitHub reads repository webhooks.
type GitHub struct{}

var githubName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}$`)

// Repository takes owner/name or the address of the repository.
func (GitHub) Repository(input string) (string, error) {
	name := strings.TrimSpace(input)
	for _, prefix := range []string{"https://github.com/", "http://github.com/", "git@github.com:", "github.com/"} {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			name = rest
			break
		}
	}
	name = strings.TrimSuffix(strings.TrimSuffix(name, "/"), ".git")
	_, repo, _ := strings.Cut(name, "/")
	if !githubName.MatchString(name) || repo == "." || repo == ".." {
		return "", ErrRepository
	}
	return name, nil
}

// Receive checks X-Hub-Signature-256. The content type of the webhook must be
// application/json.
func (GitHub) Receive(secret string, header http.Header, body []byte) (Event, error) {
	given, ok := strings.CutPrefix(header.Get("X-Hub-Signature-256"), "sha256=")
	digest, err := hex.DecodeString(given)
	if !ok || err != nil || secret == "" {
		return Event{}, ErrSignature
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	if !hmac.Equal(mac.Sum(nil), digest) {
		return Event{}, ErrSignature
	}
	var payload struct {
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	event := header.Get("X-GitHub-Event")
	if json.Unmarshal(body, &payload) != nil || event == "" || payload.Repository.FullName == "" {
		return Event{}, ErrPayload
	}
	refs, err := githubRefs(event, body)
	if err != nil {
		return Event{}, ErrPayload
	}
	return Event{Name: event, Repository: payload.Repository.FullName, Refs: refs}, nil
}

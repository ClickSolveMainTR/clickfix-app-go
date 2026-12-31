package usecase

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// FileChange is one file of a change: its new content, or Delete.
type FileChange struct {
	Path    string
	Content []byte
	Delete  bool
}

// DraftPullRequestInput is a change to put on a new branch of a repository.
type DraftPullRequestInput struct {
	Repository string
	// Base is the branch to start from; empty: the default branch.
	Base, Branch  string
	Title, Body   string
	CommitMessage string
	Files         []FileChange
}

// ErrBranchExists: the branch is there already; nothing was written.
var ErrBranchExists = errors.New("github branch already exists")

// DraftPullRequest commits the files on a new branch and opens a draft pull
// request of it (CF-295). It writes only that branch: the token asks for
// contents and pull requests of the one repository, and the branch is created,
// never moved, so an existing one is left as it is. Nothing is merged.
func (s *Service) DraftPullRequest(ctx context.Context, in DraftPullRequestInput) (string, error) {
	if len(in.Files) == 0 || strings.TrimSpace(in.Branch) == "" || strings.TrimSpace(in.Title) == "" {
		return "", ErrInvalidRequest
	}
	token, err := s.RepositoryAccess(ctx, in.Repository, map[string]string{"contents": "write", "pull_requests": "write"})
	if err != nil {
		return "", err
	}
	owner, name, _ := splitRepository(in.Repository)
	repo := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
	base := in.Base
	if base == "" {
		var info struct {
			DefaultBranch string `json:"default_branch"`
		}
		if _, err := s.githubCall(ctx, http.MethodGet, repo, token, nil, &info); err != nil {
			return "", err
		}
		base = info.DefaultBranch
	}
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if _, err := s.githubCall(ctx, http.MethodGet, repo+"/git/ref/heads/"+escapeRef(base), token, nil, &ref); err != nil {
		return "", err
	}
	var commit struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if _, err := s.githubCall(ctx, http.MethodGet, repo+"/git/commits/"+ref.Object.SHA, token, nil, &commit); err != nil {
		return "", err
	}
	entries := make([]map[string]any, 0, len(in.Files))
	for _, f := range in.Files {
		entry := map[string]any{"path": f.Path, "mode": "100644", "type": "blob"}
		if f.Delete {
			entry["sha"] = nil
		} else {
			var blob struct {
				SHA string `json:"sha"`
			}
			body := map[string]any{"content": base64.StdEncoding.EncodeToString(f.Content), "encoding": "base64"}
			if _, err := s.githubCall(ctx, http.MethodPost, repo+"/git/blobs", token, body, &blob); err != nil {
				return "", err
			}
			entry["sha"] = blob.SHA
		}
		entries = append(entries, entry)
	}
	var tree, made struct {
		SHA string `json:"sha"`
	}
	if _, err := s.githubCall(ctx, http.MethodPost, repo+"/git/trees", token, map[string]any{"base_tree": commit.Tree.SHA, "tree": entries}, &tree); err != nil {
		return "", err
	}
	message := in.CommitMessage
	if message == "" {
		message = in.Title
	}
	if _, err := s.githubCall(ctx, http.MethodPost, repo+"/git/commits", token, map[string]any{"message": message, "tree": tree.SHA, "parents": []string{ref.Object.SHA}}, &made); err != nil {
		return "", err
	}
	status, err := s.githubCall(ctx, http.MethodPost, repo+"/git/refs", token, map[string]any{"ref": "refs/heads/" + in.Branch, "sha": made.SHA}, nil)
	if status == http.StatusUnprocessableEntity {
		return "", ErrBranchExists
	}
	if err != nil {
		return "", err
	}
	var pr struct {
		HTMLURL string `json:"html_url"`
	}
	body := map[string]any{"title": in.Title, "head": in.Branch, "base": base, "body": in.Body, "draft": true}
	if _, err := s.githubCall(ctx, http.MethodPost, repo+"/pulls", token, body, &pr); err != nil {
		return "", err
	}
	return pr.HTMLURL, nil
}

// PullRequestDraft tells whether the pull request at the URL of the
// repository is a draft that is still open.
func (s *Service) PullRequestDraft(ctx context.Context, repository, htmlURL string) (bool, error) {
	owner, name, err := splitRepository(repository)
	if err != nil {
		return false, err
	}
	prefix := "https://github.com/" + owner + "/" + name + "/pull/"
	number, ok := strings.CutPrefix(htmlURL, prefix)
	if !ok || number == "" || strings.Trim(number, "0123456789") != "" {
		return false, ErrInvalidRequest
	}
	token, err := s.RepositoryAccess(ctx, repository, map[string]string{"pull_requests": "read"})
	if err != nil {
		return false, err
	}
	var pr struct {
		Draft bool   `json:"draft"`
		State string `json:"state"`
	}
	if _, err := s.githubCall(ctx, http.MethodGet, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name)+"/pulls/"+number, token, nil, &pr); err != nil {
		return false, err
	}
	return pr.Draft && pr.State == "open", nil
}

// Dispatch sends a repository_dispatch event to the repository: a workflow
// the customer added there decides what runs, in their own GitHub Actions.
func (s *Service) Dispatch(ctx context.Context, repository, eventType string, payload map[string]any) error {
	token, err := s.RepositoryAccess(ctx, repository, map[string]string{"contents": "write"})
	if err != nil {
		return err
	}
	owner, name, _ := splitRepository(repository)
	_, err = s.githubCall(ctx, http.MethodPost, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name)+"/dispatches", token,
		map[string]any{"event_type": eventType, "client_payload": payload}, nil)
	return err
}

func escapeRef(ref string) string {
	parts := strings.Split(ref, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

package codemap

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrNotFound: the repository or the branch is not there (or not readable
// with the token).
var ErrNotFound = errors.New("repository or branch not found")

// Snapshot is what an extraction reads from a repository.
type Snapshot struct {
	Branch     string
	Commit     string
	Files      []string
	Codeowners string
	// Truncated: GitHub left files out of a very large tree.
	Truncated bool
}

// GitHub reads a repository with an installation token.
type GitHub struct {
	API  string // https://api.github.com when empty
	HTTP *http.Client
}

// Read lists the files of the branch (the default branch when empty) and
// reads its CODEOWNERS file, if any. Nothing else of the code is read.
func (g GitHub) Read(ctx context.Context, token, repository, branch string) (Snapshot, error) {
	owner, name, _ := strings.Cut(repository, "/")
	base := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
	if branch == "" {
		var repo struct {
			DefaultBranch string `json:"default_branch"`
		}
		if err := g.get(ctx, token, base, &repo); err != nil {
			return Snapshot{}, err
		}
		branch = repo.DefaultBranch
	}
	var head struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	if err := g.get(ctx, token, base+"/branches/"+url.PathEscape(branch), &head); err != nil {
		return Snapshot{}, err
	}
	var tree struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		} `json:"tree"`
		Truncated bool `json:"truncated"`
	}
	if err := g.get(ctx, token, base+"/git/trees/"+url.PathEscape(head.Commit.SHA)+"?recursive=1", &tree); err != nil {
		return Snapshot{}, err
	}
	out := Snapshot{Branch: branch, Commit: head.Commit.SHA, Truncated: tree.Truncated}
	for _, e := range tree.Tree {
		if e.Type == "blob" {
			out.Files = append(out.Files, e.Path)
		}
	}
	for _, p := range []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"} {
		var file struct {
			Content  string `json:"content"`
			Encoding string `json:"encoding"`
		}
		err := g.get(ctx, token, base+"/contents/"+p+"?ref="+url.QueryEscape(head.Commit.SHA), &file)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		if file.Encoding == "base64" {
			raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(file.Content, "\n", ""))
			if err == nil {
				out.Codeowners = string(raw)
			}
		}
		break
	}
	return out, nil
}

func (g GitHub) get(ctx context.Context, token, path string, out any) error {
	api := g.API
	if api == "" {
		api = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(api, "/")+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	client := g.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusConflict {
		// 409: an empty repository has no tree.
		return ErrNotFound
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("github GET %s: %d", strings.SplitN(path, "?", 2)[0], res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(out)
}

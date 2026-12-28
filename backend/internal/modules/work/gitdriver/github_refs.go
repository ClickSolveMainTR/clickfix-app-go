package gitdriver

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Kinds of a Ref.
const (
	KindBranch      = "branch"
	KindCommit      = "commit"
	KindPullRequest = "pull_request"
)

// Ref is a branch, commit or pull request of a delivery.
type Ref struct {
	Kind string
	// ID is the branch name, the commit hash or the pull request number.
	ID    string
	Title string
	// URL is an https address, or empty.
	URL string
	// State is open, draft, merged, closed or deleted; empty for a commit.
	State string
	// Text is where task codes are looked for.
	Text string
	// At is when the host changed it; zero when the delivery does not say.
	At time.Time
}

const maxTitle = 300

func githubRefs(event string, body []byte) ([]Ref, error) {
	var p struct {
		Ref        string `json:"ref"`
		RefType    string `json:"ref_type"`
		Deleted    bool   `json:"deleted"`
		Repository struct {
			HTMLURL string `json:"html_url"`
		} `json:"repository"`
		Commits []struct {
			ID        string    `json:"id"`
			Message   string    `json:"message"`
			URL       string    `json:"url"`
			Timestamp time.Time `json:"timestamp"`
		} `json:"commits"`
		PullRequest *struct {
			Number    int64     `json:"number"`
			Title     string    `json:"title"`
			Body      string    `json:"body"`
			HTMLURL   string    `json:"html_url"`
			State     string    `json:"state"`
			Draft     bool      `json:"draft"`
			Merged    bool      `json:"merged"`
			UpdatedAt time.Time `json:"updated_at"`
			Head      struct {
				Ref string `json:"ref"`
			} `json:"head"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, err
	}
	branch := func(name string, gone bool) Ref {
		r := Ref{Kind: KindBranch, ID: name, Title: cut(name), State: "open", Text: name}
		if base := web(p.Repository.HTMLURL); base != "" {
			r.URL = base + "/tree/" + (&url.URL{Path: name}).EscapedPath()
		}
		if gone {
			r.State = "deleted"
		}
		return r
	}
	var out []Ref
	switch event {
	case "push":
		if name, ok := strings.CutPrefix(p.Ref, "refs/heads/"); ok {
			out = append(out, branch(name, p.Deleted))
		}
		for _, c := range p.Commits {
			title, _, _ := strings.Cut(c.Message, "\n")
			if c.ID != "" {
				out = append(out, Ref{Kind: KindCommit, ID: c.ID, Title: cut(title), URL: web(c.URL), Text: c.Message, At: c.Timestamp})
			}
		}
	case "create", "delete":
		if p.RefType == "branch" && p.Ref != "" {
			out = append(out, branch(p.Ref, event == "delete"))
		}
	case "pull_request":
		if pr := p.PullRequest; pr != nil && pr.Number > 0 {
			state := "open"
			switch {
			case pr.Merged:
				state = "merged"
			case pr.State == "closed":
				state = "closed"
			case pr.Draft:
				state = "draft"
			}
			out = append(out, Ref{
				Kind: KindPullRequest, ID: strconv.FormatInt(pr.Number, 10), Title: cut(pr.Title), URL: web(pr.HTMLURL),
				State: state, Text: pr.Title + "\n" + pr.Body + "\n" + pr.Head.Ref, At: pr.UpdatedAt,
			})
		}
	}
	return out, nil
}

// web keeps only addresses that are safe to show as a link.
func web(raw string) string {
	if u, err := url.Parse(raw); err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return ""
	}
	return raw
}

func cut(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxTitle {
		return string(r[:maxTitle])
	}
	return s
}

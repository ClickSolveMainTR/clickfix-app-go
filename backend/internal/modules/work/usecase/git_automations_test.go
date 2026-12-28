package usecase

import "testing"

func TestGitEvent(t *testing.T) {
	for _, c := range []struct {
		kind, before string
		found        bool
		state, want  string
	}{
		{"branch", "", false, "open", GitBranchCreated},
		{"branch", "open", true, "open", ""},
		{"branch", "", false, "deleted", ""},
		{"pull_request", "", false, "draft", ""},
		{"pull_request", "draft", true, "open", GitPullRequestOpened},
		{"pull_request", "open", true, "open", ""},
		{"pull_request", "open", true, "merged", GitPullRequestMerged},
		{"pull_request", "merged", true, "merged", ""},
		{"pull_request", "open", true, "closed", ""},
		{"commit", "", false, "", ""},
	} {
		if got := gitEvent(c.kind, c.before, c.found, c.state); got != c.want {
			t.Errorf("gitEvent(%q, %q, %v, %q) = %q, want %q", c.kind, c.before, c.found, c.state, got, c.want)
		}
	}
}

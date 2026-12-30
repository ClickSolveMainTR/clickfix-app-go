package usecase

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/gitdriver"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxGitLinkTitle = 200

var (
	gitHubTreeRxp = regexp.MustCompile(`^/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)/tree/(.+)$`)
	gitHubPullRxp = regexp.MustCompile(`^/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)/pull/([1-9][0-9]{0,9})/?$`)
)

// AddGitLink records a branch or pull request someone opened for a task
// (CF-294), such as the AI tool of a developer through MCP. The repository
// must be one linked to the task's project (TMS-54): its webhook keeps the
// state up to date from then on. It needs can_edit on the task.
func (s *Tasks) AddGitLink(ctx context.Context, org, user int64, task uuid.UUID, in model.TaskGitLinkInput) (model.TaskGitLink, bool, error) {
	t, err := s.load(ctx, org, user, task, authz.CanEdit)
	if err != nil {
		return model.TaskGitLink{}, false, err
	}
	repo, kind, id, err := parseGitLink(in.URL)
	if err != nil {
		return model.TaskGitLink{}, false, err
	}
	title := strings.TrimSpace(in.Title)
	if utf8.RuneCountInString(title) > maxGitLinkTitle {
		return model.TaskGitLink{}, false, invalid("title", "too_long", "at most 200 characters")
	}
	if title == "" {
		title = id
		if kind == gitdriver.KindPullRequest {
			title = "#" + id
		}
	}
	repos, err := s.projects.q.ListWorkGitRepositories(ctx, db.ListWorkGitRepositoriesParams{OrganizationID: org, ProjectID: t.ProjectID})
	if err != nil {
		return model.TaskGitLink{}, false, err
	}
	var linked *db.WorkGitRepository
	for i := range repos {
		if strings.EqualFold(repos[i].Repository, repo) {
			linked = &repos[i]
		}
	}
	if linked == nil {
		return model.TaskGitLink{}, false, model.ErrGitRepositoryNotLinked
	}
	now := time.Now().UTC()
	out := model.TaskGitLink{Kind: kind, ExternalID: id, Title: title, URL: canonicalGitLink(linked.Repository, kind, id), Repository: linked.Repository, UpdatedAt: now}
	added := false
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		if _, err := lockOpen(ctx, q, org, t.ProjectID); err != nil {
			return err
		}
		// One the webhook already knows stays as the host told it.
		_, err := q.GetWorkTaskGitLinkState(ctx, db.GetWorkTaskGitLinkStateParams{
			OrganizationID: org, TaskID: t.ID, RepositoryID: linked.ID, Kind: kind, ExternalID: id,
		})
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// The state is not known until the webhook tells it; a delivery of
		// the host from now on overwrites what is written here.
		if added, err = q.UpsertWorkTaskGitLink(ctx, db.UpsertWorkTaskGitLinkParams{
			OrganizationID: org, TaskID: t.ID, RepositoryID: linked.ID, Kind: kind, ExternalID: id,
			Title: title, Url: out.URL, State: "", SourceAt: pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			return err
		}
		if err := enqueueTask(ctx, q, events.WorkTaskUpdated, org, user, t.ID, t.Uuid, "git"); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, taskAudit(user, "git_link_added", t.Uuid, GitLinkPayload(out)))
	})
	return out, added, err
}

// GitLinkPayload is what the audit and activity logs keep of a link added by
// hand.
func GitLinkPayload(l model.TaskGitLink) map[string]any {
	return map[string]any{"repository": l.Repository, "kind": l.Kind, "external_id": l.ExternalID}
}

// parseGitLink reads the address of a GitHub branch or pull request.
func parseGitLink(raw string) (repo, kind, id string, err error) {
	bad := invalid("url", "invalid", "the address of a GitHub branch (…/tree/<branch>) or pull request (…/pull/<number>)")
	u, perr := url.Parse(strings.TrimSpace(raw))
	if perr != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") || u.User != nil || len(raw) > 500 {
		return "", "", "", bad
	}
	if m := gitHubPullRxp.FindStringSubmatch(u.Path); m != nil {
		return m[1], gitdriver.KindPullRequest, m[2], nil
	}
	if m := gitHubTreeRxp.FindStringSubmatch(u.Path); m != nil {
		branch := strings.TrimSuffix(m[2], "/")
		if branch == "" || len(branch) > maxBranch || strings.ContainsAny(branch, " \t\n~^:?*[\\") || strings.Contains(branch, "..") {
			return "", "", "", bad
		}
		return m[1], gitdriver.KindBranch, branch, nil
	}
	return "", "", "", bad
}

func canonicalGitLink(repo, kind, id string) string {
	if kind == gitdriver.KindPullRequest {
		return "https://github.com/" + repo + "/pull/" + id
	}
	return "https://github.com/" + repo + "/tree/" + id
}

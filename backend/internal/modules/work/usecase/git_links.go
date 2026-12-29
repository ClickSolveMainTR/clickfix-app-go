package usecase

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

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

// maxGitCodes bounds how many tasks one branch, commit or pull request reaches.
const maxGitCodes = 50

var codePattern = regexp.MustCompile(`[A-Za-z0-9]+-[0-9]+`)

// taskNumbers are the numbers of the codes with the project key that text
// names, in any letter case: branch names are usually lower case.
func taskNumbers(text, key string) []int64 {
	var out []int64
	for _, at := range codePattern.FindAllStringIndex(text, -1) {
		if at[1] < len(text) && isAlnum(text[at[1]]) {
			continue
		}
		prefix, digits, _ := strings.Cut(text[at[0]:at[1]], "-")
		n, err := strconv.ParseInt(digits, 10, 64)
		if err != nil || !strings.EqualFold(prefix, key) || slices.Contains(out, n) {
			continue
		}
		if out = append(out, n); len(out) == maxGitCodes {
			break
		}
	}
	return out
}

func isAlnum(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// record links the refs of a delivery to the tasks of the repository's project
// they name (TMS-55). Codes of other projects are ignored: who manages this
// repository link has no say over their tasks. An archived project takes none.
func (s *Git) record(ctx context.Context, repo db.WorkGitRepository, refs []gitdriver.Ref) error {
	if len(refs) == 0 {
		return nil
	}
	org := repo.OrganizationID
	err := s.projects.withTx(ctx, func(q *db.Queries) error {
		p, err := lockOpen(ctx, q, org, repo.ProjectID)
		if err != nil {
			return err
		}
		changed := map[int64]uuid.UUID{}
		var entries []audit.Entry
		for _, ref := range refs {
			at := ref.At
			if at.IsZero() {
				at = time.Now()
			}
			stamp := pgtype.Timestamptz{Time: at, Valid: true}
			var tasks []db.ListWorkTasksByNumbersRow
			if numbers := taskNumbers(ref.Text, p.Key); len(numbers) > 0 {
				if tasks, err = q.ListWorkTasksByNumbers(ctx, db.ListWorkTasksByNumbersParams{OrganizationID: org, ProjectID: p.ID, Numbers: numbers}); err != nil {
					return err
				}
			}
			keep := []int64{}
			for _, t := range tasks {
				keep = append(keep, t.ID)
				before, err := q.GetWorkTaskGitLinkState(ctx, db.GetWorkTaskGitLinkStateParams{
					OrganizationID: org, TaskID: t.ID, RepositoryID: repo.ID, Kind: ref.Kind, ExternalID: ref.ID,
				})
				found := err == nil
				if err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				inserted, err := q.UpsertWorkTaskGitLink(ctx, db.UpsertWorkTaskGitLinkParams{
					OrganizationID: org, TaskID: t.ID, RepositoryID: repo.ID, Kind: ref.Kind, ExternalID: ref.ID,
					Title: ref.Title, Url: ref.URL, State: ref.State, SourceAt: stamp,
				})
				if errors.Is(err, pgx.ErrNoRows) { // the same, or older than what we have
					continue
				}
				if err != nil {
					return err
				}
				changed[t.ID] = t.Uuid
				if inserted {
					entries = append(entries, gitAudit("git_linked", t.Uuid, repo, ref))
				}
				// The rules of the project decide what the task does (TMS-56).
				if name := gitEvent(ref.Kind, before, found, ref.State); name != "" {
					task := db.WorkTask{ID: t.ID, Uuid: t.Uuid, OrganizationID: org}
					if err := ExternalTaskEvent(ctx, q, task, repo.Provider, name); err != nil {
						return err
					}
				}
			}
			// A pull request can be edited to name other tasks.
			if ref.Kind == gitdriver.KindPullRequest {
				gone, err := q.DeleteOtherWorkTaskGitLinks(ctx, db.DeleteOtherWorkTaskGitLinksParams{
					OrganizationID: org, RepositoryID: repo.ID, Kind: ref.Kind, ExternalID: ref.ID, SourceAt: stamp, KeepTaskIds: keep,
				})
				if err != nil {
					return err
				}
				for _, id := range gone {
					uid, err := q.GetWorkTaskUUID(ctx, db.GetWorkTaskUUIDParams{OrganizationID: org, ID: id})
					if err != nil {
						return err
					}
					changed[id] = uid
					entries = append(entries, gitAudit("git_unlinked", uid, repo, ref))
				}
			}
		}
		for id, uid := range changed {
			if err := enqueueTask(ctx, q, events.WorkTaskUpdated, org, 0, id, uid, "git"); err != nil {
				return err
			}
		}
		return audit.Append(ctx, q, org, entries...)
	})
	if errors.Is(err, model.ErrArchived) {
		return nil
	}
	return err
}

func gitAudit(action string, task uuid.UUID, repo db.WorkGitRepository, ref gitdriver.Ref) audit.Entry {
	return audit.Entry{
		Actor: audit.System(), Action: model.TaskResource + "." + action, Resource: model.TaskResource, ResourceUUID: task,
		Payload: map[string]any{"repository": repo.Repository, "kind": ref.Kind, "external_id": ref.ID},
	}
}

// GitLinks are the branches, commits and pull requests of a task, for who sees it.
func (s *Tasks) GitLinks(ctx context.Context, org, user int64, task uuid.UUID) ([]model.TaskGitLink, error) {
	t, err := s.load(ctx, org, user, task, authz.CanView)
	if err != nil {
		return nil, err
	}
	rows, err := s.projects.q.ListWorkTaskGitLinks(ctx, db.ListWorkTaskGitLinksParams{OrganizationID: org, TaskID: t.ID})
	if err != nil {
		return nil, err
	}
	out := make([]model.TaskGitLink, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.TaskGitLink{
			Kind: r.Kind, ExternalID: r.ExternalID, Title: r.Title, URL: r.Url, State: r.State,
			Repository: r.Repository, UpdatedAt: r.SourceAt.Time,
		})
	}
	return out, nil
}

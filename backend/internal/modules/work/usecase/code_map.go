package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	githubusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/integrations/github/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/codemap"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/gitdriver"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// codeSettingsKind is the changed field of the settings of the organization.
	codeSettingsKind = "code_map"
	// codeKind is the changed field of a project, task or request.
	codeKind = "code_map"

	maxModuleName        = 120
	maxModuleDescription = 2000
	maxModulePaths       = 50
	maxModuleOwners      = 20
	maxModulePath        = 300
	maxModuleOwner       = 100
	maxBranch            = 250
)

// CodeReader reads the files of a repository. It answers model errors only.
type CodeReader interface {
	Read(ctx context.Context, repository, branch string) (codemap.Snapshot, error)
}

// RepositoryAccess gives a short-lived token for one repository.
// *githubusecase.Service satisfies it.
type RepositoryAccess interface {
	RepositoryAccess(ctx context.Context, repository string, permissions map[string]string) (string, error)
}

// GitHubCodeReader reads through the platform's GitHub App: only repositories
// on which the customer installed the App can be read, and only read.
type GitHubCodeReader struct {
	Access RepositoryAccess
	GitHub codemap.GitHub
}

// Read implements CodeReader.
func (r GitHubCodeReader) Read(ctx context.Context, repository, branch string) (codemap.Snapshot, error) {
	if r.Access == nil {
		return codemap.Snapshot{}, model.ErrCodeAppUnavailable
	}
	token, err := r.Access.RepositoryAccess(ctx, repository, map[string]string{"contents": "read"})
	switch {
	case errors.Is(err, githubusecase.ErrAppNotInstalled):
		return codemap.Snapshot{}, model.ErrCodeAppNotInstalled
	case errors.Is(err, githubusecase.ErrNotConfigured):
		return codemap.Snapshot{}, model.ErrCodeAppUnavailable
	case err != nil:
		return codemap.Snapshot{}, fmt.Errorf("repository access: %w", err)
	}
	snap, err := r.GitHub.Read(ctx, token, repository, branch)
	if errors.Is(err, codemap.ErrNotFound) {
		return snap, model.ErrCodeRepositoryUnreadable
	}
	return snap, err
}

// Code is the code map of projects (CF-292): the repository of a project and
// the modules of its software, which tasks and requests can be filed under.
// The organization turns it on; while it is off nothing of it answers.
type Code struct {
	projects *Projects
	tasks    *Tasks
	requests *Requests
	reader   CodeReader
}

// NewCode builds the use case. Without a reader nothing can be extracted;
// the map can still be kept by hand.
func NewCode(projects *Projects, tasks *Tasks, requests *Requests, reader CodeReader) *Code {
	return &Code{projects: projects, tasks: tasks, requests: requests, reader: reader}
}

func (s *Code) q() *db.Queries { return s.projects.q }

func codeEnabled(ctx context.Context, q *db.Queries, org int64) (bool, error) {
	on, err := q.GetWorkCodeSettings(ctx, org)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return on, err
}

// gate is ErrCodeMapDisabled while the organization has not turned it on.
func (s *Code) gate(ctx context.Context, org int64) error {
	on, err := codeEnabled(ctx, s.q(), org)
	if err == nil && !on {
		err = model.ErrCodeMapDisabled
	}
	return err
}

// Settings returns the switch. Every user of the module may read it.
func (s *Code) Settings(ctx context.Context, org orgctx.Scope) (model.CodeSettings, error) {
	on, err := codeEnabled(ctx, s.q(), org.ID)
	return model.CodeSettings{Enabled: on, CanManage: org.Has(rbac.PermTenantWorkAdmin)}, err
}

// SaveSettings turns the code map on or off; it needs tenant.work.admin.
// Turning it off keeps the map, which comes back when it is turned on.
func (s *Code) SaveSettings(ctx context.Context, org orgctx.Scope, user int64, in model.CodeSettingsInput) (model.CodeSettings, bool, error) {
	out := model.CodeSettings{CanManage: true}
	if !org.Has(rbac.PermTenantWorkAdmin) {
		return model.CodeSettings{}, false, model.ErrForbidden
	}
	if in.Enabled == nil {
		return out, false, invalid("enabled", "required", "enabled is required")
	}
	changed := false
	err := s.projects.withTx(ctx, func(q *db.Queries) error {
		if err := q.LockWorkConfig(ctx, org.ID); err != nil {
			return err
		}
		cur, err := codeEnabled(ctx, q, org.ID)
		if err != nil {
			return err
		}
		out.Enabled = cur
		if cur == *in.Enabled {
			return nil
		}
		changed = true
		if out.Enabled, err = q.SaveWorkCodeSettings(ctx, db.SaveWorkCodeSettingsParams{OrganizationID: org.ID, Enabled: *in.Enabled, UpdatedBy: int8Of(user)}); err != nil {
			return err
		}
		ev, err := events.NewDomain(events.WorkConfigUpdated, org.ID, events.WorkPayload{EntityUUID: org.UUID, ChangedFields: []string{codeSettingsKind}})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity(authz.TypeOrganization, &org.ID, &org.UUID).WithActor(user)); err != nil {
			return err
		}
		return audit.Append(ctx, q, org.ID, audit.Entry{
			Actor: audit.User(user), Action: model.ConfigResource + ".updated", Resource: model.ConfigResource, ResourceUUID: org.UUID,
			Payload: map[string]any{"scope": authz.TypeOrganization, "kind": codeSettingsKind, "enabled": out.Enabled},
		})
	})
	return out, changed, err
}

// project loads a project of an organization that has the code map on.
func (s *Code) project(ctx context.Context, org, user int64, id uuid.UUID, relation string) (db.WorkProject, error) {
	if err := s.gate(ctx, org); err != nil {
		return db.WorkProject{}, err
	}
	return s.projects.load(ctx, org, user, id, relation)
}

func (s *Code) canManage(ctx context.Context, org, user, project int64) (bool, error) {
	return s.projects.check.Check(ctx, org, authz.User(user), authz.CanManage, object(project))
}

// Map returns the repository and the modules of a project; seeing the project
// is enough.
func (s *Code) Map(ctx context.Context, org, user int64, project uuid.UUID) (model.CodeMap, error) {
	p, err := s.project(ctx, org, user, project, authz.CanView)
	if err != nil {
		return model.CodeMap{}, err
	}
	return s.read(ctx, s.q(), org, user, p)
}

func (s *Code) read(ctx context.Context, q *db.Queries, org, user int64, p db.WorkProject) (model.CodeMap, error) {
	out := model.CodeMap{Modules: []model.CodeModule{}}
	repo, err := q.GetWorkCodeRepository(ctx, db.GetWorkCodeRepositoryParams{OrganizationID: org, ProjectID: p.ID})
	switch {
	case err == nil:
		r := toCodeRepository(repo)
		out.Repository = &r
	case !errors.Is(err, pgx.ErrNoRows):
		return out, err
	}
	rows, err := q.ListWorkCodeModules(ctx, db.ListWorkCodeModulesParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return out, err
	}
	for _, m := range rows {
		out.Modules = append(out.Modules, toCodeModule(m))
	}
	out.CanManage, err = s.canManage(ctx, org, user, p.ID)
	return out, err
}

// LinkRepository links the repository of the project, replacing the one there
// was. It reads nothing yet; Extract does.
func (s *Code) LinkRepository(ctx context.Context, org, user int64, project uuid.UUID, in model.CodeRepositoryInput) (model.CodeRepository, error) {
	p, err := s.project(ctx, org, user, project, authz.CanManage)
	if err != nil {
		return model.CodeRepository{}, err
	}
	name, err := gitdriver.Drivers[gitdriver.ProviderGitHub].Repository(in.Repository)
	if err != nil {
		return model.CodeRepository{}, invalid("repository", "invalid", "owner/name or the address of a GitHub repository")
	}
	branch := strings.TrimSpace(in.Branch)
	if len(branch) > maxBranch || strings.ContainsAny(branch, " \t\n~^:?*[\\") || strings.Contains(branch, "..") {
		return model.CodeRepository{}, invalid("branch", "invalid", "a branch name; empty for the default branch")
	}
	var row db.WorkCodeRepository
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "code_repository_linked", p.Uuid, map[string]any{"repository": row.Repository, "branch": row.Branch})}
	}
	err = s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		row, err = q.SaveWorkCodeRepository(ctx, db.SaveWorkCodeRepositoryParams{
			OrganizationID: org, ProjectID: p.ID, Provider: gitdriver.ProviderGitHub, Repository: name, Branch: branch, CreatedBy: int8Of(user),
		})
		if err != nil {
			return "", nil, err
		}
		return events.WorkProjectUpdated, []string{codeKind}, nil
	})
	return toCodeRepository(row), err
}

// UnlinkRepository forgets the repository; the modules stay.
func (s *Code) UnlinkRepository(ctx context.Context, org, user int64, project uuid.UUID) error {
	p, err := s.project(ctx, org, user, project, authz.CanManage)
	if err != nil {
		return err
	}
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "code_repository_unlinked", p.Uuid, map[string]any{})}
	}
	return s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		n, err := q.DeleteWorkCodeRepository(ctx, db.DeleteWorkCodeRepositoryParams{OrganizationID: org, ProjectID: p.ID})
		if err != nil {
			return "", nil, err
		}
		if n == 0 {
			return "", nil, model.ErrCodeRepositoryNotFound
		}
		return events.WorkProjectUpdated, []string{codeKind}, nil
	})
}

// Extract reads the folders and CODEOWNERS of the repository and brings the
// extracted modules up to date. Modules people made or edited stay as they
// are.
func (s *Code) Extract(ctx context.Context, org, user int64, project uuid.UUID) (model.CodeExtraction, error) {
	var out model.CodeExtraction
	p, err := s.project(ctx, org, user, project, authz.CanManage)
	if err != nil {
		return out, err
	}
	repo, err := s.q().GetWorkCodeRepository(ctx, db.GetWorkCodeRepositoryParams{OrganizationID: org, ProjectID: p.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, model.ErrCodeRepositoryNotFound
	}
	if err != nil {
		return out, err
	}
	if s.reader == nil {
		return out, model.ErrCodeAppUnavailable
	}
	snap, err := s.reader.Read(ctx, repo.Repository, repo.Branch)
	if err != nil {
		return out, err
	}
	derived := codemap.Derive(snap.Files, snap.Codeowners)
	out.Truncated = snap.Truncated
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "code_map_extracted", p.Uuid, map[string]any{
			"repository": repo.Repository, "commit": snap.Commit,
			"added": out.Added, "updated": out.Updated, "removed": out.Removed, "kept": out.Kept,
		})}
	}
	err = s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, cur db.WorkProject) (string, []string, error) {
		// The repository may have changed while it was read.
		now, err := q.GetWorkCodeRepository(ctx, db.GetWorkCodeRepositoryParams{OrganizationID: org, ProjectID: p.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil, model.ErrCodeRepositoryNotFound
		}
		if err != nil {
			return "", nil, err
		}
		if now.ID != repo.ID || !strings.EqualFold(now.Repository, repo.Repository) || now.Branch != repo.Branch {
			return "", nil, model.ErrCodeRepositoryUnreadable
		}
		rows, err := q.ListWorkCodeModules(ctx, db.ListWorkCodeModulesParams{OrganizationID: org, ProjectID: p.ID})
		if err != nil {
			return "", nil, err
		}
		if err := mergeModules(ctx, q, org, p.ID, rows, derived, &out); err != nil {
			return "", nil, err
		}
		if err := q.MarkWorkCodeExtracted(ctx, db.MarkWorkCodeExtractedParams{OrganizationID: org, ID: repo.ID, ExtractedCommit: snap.Commit}); err != nil {
			return "", nil, err
		}
		if out.CodeMap, err = s.read(ctx, q, org, user, cur); err != nil {
			return "", nil, err
		}
		return events.WorkProjectUpdated, []string{codeKind}, nil
	})
	return out, err
}

// mergeModules applies an extraction: extracted modules nobody edited follow
// the repository, edited ones are kept, manual ones are not touched.
func mergeModules(ctx context.Context, q *db.Queries, org, project int64, rows []db.WorkCodeModule, derived []codemap.Module, out *model.CodeExtraction) error {
	wanted := make(map[string]codemap.Module, len(derived))
	for i, m := range derived {
		// Folders are kept as people write them: no slash around.
		paths := make([]string, 0, len(m.Paths))
		for _, p := range m.Paths {
			paths = append(paths, strings.Trim(p, "/"))
		}
		derived[i].Paths = paths
		wanted[m.Key] = derived[i]
	}
	byKey := map[string]db.WorkCodeModule{}
	names := map[string]int64{}
	for _, r := range rows {
		if r.ExtractKey.Valid {
			byKey[r.ExtractKey.String] = r
		}
		names[strings.ToLower(r.Name)] = r.ID
	}
	// Removals first, so their names are free.
	for key, r := range byKey {
		if _, ok := wanted[key]; ok {
			continue
		}
		if r.Edited {
			out.Kept++
			continue
		}
		if _, err := q.DeleteWorkCodeModule(ctx, db.DeleteWorkCodeModuleParams{OrganizationID: org, ID: r.ID}); err != nil {
			return err
		}
		delete(names, strings.ToLower(r.Name))
		out.Removed++
	}
	for _, m := range derived {
		r, ok := byKey[m.Key]
		switch {
		case ok && r.Edited:
			out.Kept++
		case ok:
			name := r.Name
			if id, taken := names[strings.ToLower(m.Name)]; !taken || id == r.ID {
				delete(names, strings.ToLower(r.Name))
				name = m.Name
				names[strings.ToLower(name)] = r.ID
			}
			if name == r.Name && slices.Equal(r.Paths, m.Paths) && slices.Equal(r.Owners, nonNil(m.Owners)) {
				continue
			}
			if _, err := q.UpdateWorkCodeModule(ctx, db.UpdateWorkCodeModuleParams{
				OrganizationID: org, ID: r.ID, Name: name, Description: r.Description, Paths: m.Paths, Owners: nonNil(m.Owners), Edited: false,
			}); err != nil {
				return err
			}
			out.Updated++
		default:
			name := freeName(names, m.Name)
			row, err := q.CreateWorkCodeModule(ctx, db.CreateWorkCodeModuleParams{
				OrganizationID: org, ProjectID: project, Name: name, Description: "", Paths: m.Paths, Owners: nonNil(m.Owners),
				Source: model.CodeModuleExtracted, ExtractKey: pgtype.Text{String: m.Key, Valid: true},
			})
			if err != nil {
				return err
			}
			names[strings.ToLower(name)] = row.ID
			out.Added++
		}
	}
	return nil
}

// freeName is name, or name with the first free number after it.
func freeName(names map[string]int64, name string) string {
	if _, taken := names[strings.ToLower(name)]; !taken {
		return name
	}
	for i := 2; ; i++ {
		n := fmt.Sprintf("%s (%d)", name, i)
		if _, taken := names[strings.ToLower(n)]; !taken {
			return n
		}
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// CreateModule adds a module by hand.
func (s *Code) CreateModule(ctx context.Context, org, user int64, project uuid.UUID, in model.CodeModuleInput) (model.CodeModule, error) {
	p, err := s.project(ctx, org, user, project, authz.CanManage)
	if err != nil {
		return model.CodeModule{}, err
	}
	if err := normalizeModule(&in); err != nil {
		return model.CodeModule{}, err
	}
	var row db.WorkCodeModule
	entry := func() []audit.Entry {
		return []audit.Entry{codeModuleAudit(user, "created", row.Uuid, map[string]any{"project_uuid": p.Uuid.String(), "name": row.Name})}
	}
	err = s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		row, err = q.CreateWorkCodeModule(ctx, db.CreateWorkCodeModuleParams{
			OrganizationID: org, ProjectID: p.ID, Name: in.Name, Description: in.Description, Paths: in.Paths, Owners: in.Owners,
			Source: model.CodeModuleManual,
		})
		if err != nil {
			return "", nil, mapCodeError(err)
		}
		return events.WorkProjectUpdated, []string{codeKind}, nil
	})
	return toCodeModule(row), err
}

// module loads a module and its project with the relation on the project.
func (s *Code) module(ctx context.Context, org, user int64, id uuid.UUID, relation string) (db.WorkCodeModule, db.WorkProject, error) {
	if err := s.gate(ctx, org); err != nil {
		return db.WorkCodeModule{}, db.WorkProject{}, err
	}
	m, err := s.q().GetWorkCodeModule(ctx, db.GetWorkCodeModuleParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return m, db.WorkProject{}, model.ErrCodeModuleNotFound
	}
	if err != nil {
		return m, db.WorkProject{}, err
	}
	p, err := s.q().GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: m.ProjectID})
	if err != nil {
		return m, p, err
	}
	if err := s.projects.allow(ctx, org, user, p.ID, relation); err != nil {
		if errors.Is(err, model.ErrProjectNotFound) {
			err = model.ErrCodeModuleNotFound
		}
		return m, p, err
	}
	return m, p, nil
}

// UpdateModule replaces a module. An extracted module is marked edited, so
// extracting again leaves it as it is.
func (s *Code) UpdateModule(ctx context.Context, org, user int64, id uuid.UUID, in model.CodeModuleInput) (model.CodeModule, bool, error) {
	m, p, err := s.module(ctx, org, user, id, authz.CanManage)
	if err != nil {
		return model.CodeModule{}, false, err
	}
	if err := normalizeModule(&in); err != nil {
		return model.CodeModule{}, false, err
	}
	row, changed := m, false
	entry := func() []audit.Entry {
		return []audit.Entry{codeModuleAudit(user, "updated", m.Uuid, map[string]any{"name": row.Name})}
	}
	err = s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		if m.Name == in.Name && m.Description == in.Description && slices.Equal(m.Paths, in.Paths) && slices.Equal(m.Owners, in.Owners) {
			return "", nil, nil
		}
		changed = true
		row, err = q.UpdateWorkCodeModule(ctx, db.UpdateWorkCodeModuleParams{
			OrganizationID: org, ID: m.ID, Name: in.Name, Description: in.Description, Paths: in.Paths, Owners: in.Owners,
			Edited: m.Source == model.CodeModuleExtracted,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil, model.ErrCodeModuleNotFound
		}
		if err != nil {
			return "", nil, mapCodeError(err)
		}
		return events.WorkProjectUpdated, []string{codeKind}, nil
	})
	return toCodeModule(row), changed, err
}

func codeModuleAudit(user int64, action string, module uuid.UUID, payload map[string]any) audit.Entry {
	return audit.Entry{Actor: audit.User(user), Action: model.CodeModuleResource + "." + action, Resource: model.CodeModuleResource, ResourceUUID: module, Payload: payload}
}

// DeleteModule removes a module; tasks and requests filed under it lose it.
// An extracted module comes back on the next extraction.
func (s *Code) DeleteModule(ctx context.Context, org, user int64, id uuid.UUID) (string, error) {
	m, p, err := s.module(ctx, org, user, id, authz.CanManage)
	if err != nil {
		return "", err
	}
	entry := func() []audit.Entry {
		return []audit.Entry{codeModuleAudit(user, "deleted", m.Uuid, map[string]any{"name": m.Name})}
	}
	return m.Name, s.projects.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		n, err := q.DeleteWorkCodeModule(ctx, db.DeleteWorkCodeModuleParams{OrganizationID: org, ID: m.ID})
		if err != nil {
			return "", nil, err
		}
		if n == 0 {
			return "", nil, model.ErrCodeModuleNotFound
		}
		return events.WorkProjectUpdated, []string{codeKind}, nil
	})
}

// TaskModule returns the module of a task.
func (s *Code) TaskModule(ctx context.Context, org, user int64, task uuid.UUID) (model.CodeModuleOf, error) {
	if err := s.gate(ctx, org); err != nil {
		return model.CodeModuleOf{}, err
	}
	t, access, err := s.tasks.open(ctx, org, user, task)
	if err != nil {
		return model.CodeModuleOf{}, err
	}
	out := model.CodeModuleOf{CanChange: access.edit}
	m, err := s.q().GetWorkTaskCodeModule(ctx, db.GetWorkTaskCodeModuleParams{OrganizationID: org, TaskID: t.ID})
	switch {
	case err == nil:
		v := toCodeModule(m)
		out.Module = &v
	case !errors.Is(err, pgx.ErrNoRows):
		return out, err
	}
	return out, nil
}

// choice returns the module to set, which must be of the project; nil clears.
func (s *Code) choice(ctx context.Context, q *db.Queries, org, project int64, in model.CodeModuleChoice) (*db.WorkCodeModule, error) {
	if in.ModuleUUID == nil {
		return nil, nil
	}
	m, err := q.GetWorkCodeModule(ctx, db.GetWorkCodeModuleParams{OrganizationID: org, Uuid: *in.ModuleUUID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && m.ProjectID != project) {
		return nil, invalid("module_uuid", "not_found", "no such module on the project")
	}
	return &m, err
}

// SetTaskModule files a task under a module of its project, or clears it.
func (s *Code) SetTaskModule(ctx context.Context, org, user int64, task uuid.UUID, in model.CodeModuleChoice) (model.CodeModuleOf, error) {
	if err := s.gate(ctx, org); err != nil {
		return model.CodeModuleOf{}, err
	}
	t, err := s.tasks.load(ctx, org, user, task, authz.CanEdit)
	if err != nil {
		return model.CodeModuleOf{}, err
	}
	out := model.CodeModuleOf{CanChange: true}
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		if _, err := lockOpen(ctx, q, org, t.ProjectID); err != nil {
			return err
		}
		m, err := s.choice(ctx, q, org, t.ProjectID, in)
		if err != nil {
			return err
		}
		payload := map[string]any{"module_uuid": nil}
		if m == nil {
			err = q.ClearWorkTaskCodeModule(ctx, db.ClearWorkTaskCodeModuleParams{OrganizationID: org, TaskID: t.ID})
		} else {
			err = q.SetWorkTaskCodeModule(ctx, db.SetWorkTaskCodeModuleParams{OrganizationID: org, TaskID: t.ID, ModuleID: m.ID, SetBy: int8Of(user)})
			v := toCodeModule(*m)
			out.Module, payload["module_uuid"] = &v, m.Uuid.String()
		}
		if err != nil {
			return err
		}
		if err := enqueueTask(ctx, q, events.WorkTaskUpdated, org, user, t.ID, t.Uuid, codeKind); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, taskAudit(user, "code_module_set", t.Uuid, payload))
	})
	return out, err
}

// request loads a request of a project the caller sees.
func (s *Code) request(ctx context.Context, org orgctx.Scope, user int64, id uuid.UUID) (db.Conversation, db.WorkProject, Caller, error) {
	c := Caller{Org: org, User: user}
	if err := s.gate(ctx, org.ID); err != nil {
		return db.Conversation{}, db.WorkProject{}, c, err
	}
	conv, p, _, err := s.requests.conversation(ctx, c, id)
	if err != nil {
		return conv, db.WorkProject{}, c, err
	}
	if p == nil {
		return conv, db.WorkProject{}, c, model.ErrProjectRequestNotFound
	}
	if err := s.projects.allow(ctx, org.ID, user, p.ID, authz.CanView); err != nil {
		if errors.Is(err, model.ErrProjectNotFound) {
			err = model.ErrProjectRequestNotFound
		}
		return conv, *p, c, err
	}
	return conv, *p, c, nil
}

// RequestModule returns the module of a request.
func (s *Code) RequestModule(ctx context.Context, org orgctx.Scope, user int64, id uuid.UUID) (model.CodeModuleOf, error) {
	conv, p, _, err := s.request(ctx, org, user, id)
	if err != nil {
		return model.CodeModuleOf{}, err
	}
	var out model.CodeModuleOf
	if out.CanChange, err = s.projects.check.Check(ctx, org.ID, authz.User(user), authz.CanEdit, object(p.ID)); err != nil {
		return out, err
	}
	m, err := s.q().GetWorkRequestCodeModule(ctx, db.GetWorkRequestCodeModuleParams{OrganizationID: org.ID, ConversationID: conv.ID})
	switch {
	case err == nil:
		v := toCodeModule(m)
		out.Module = &v
	case !errors.Is(err, pgx.ErrNoRows):
		return out, err
	}
	return out, nil
}

// SetRequestModule files a request under a module of its project, or clears
// it. It needs can_edit on the project.
func (s *Code) SetRequestModule(ctx context.Context, org orgctx.Scope, user int64, id uuid.UUID, in model.CodeModuleChoice) (model.CodeModuleOf, error) {
	conv, p, c, err := s.request(ctx, org, user, id)
	if err != nil {
		return model.CodeModuleOf{}, err
	}
	if err := s.projects.allow(ctx, org.ID, user, p.ID, authz.CanEdit); err != nil {
		return model.CodeModuleOf{}, err
	}
	out := model.CodeModuleOf{CanChange: true}
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		if _, err := lockOpen(ctx, q, org.ID, p.ID); err != nil {
			return err
		}
		m, err := s.choice(ctx, q, org.ID, p.ID, in)
		if err != nil {
			return err
		}
		change := &model.RequestChange{Action: "code_module_set", Payload: map[string]any{"module_uuid": nil}}
		if m == nil {
			err = q.ClearWorkRequestCodeModule(ctx, db.ClearWorkRequestCodeModuleParams{OrganizationID: org.ID, ConversationID: conv.ID})
		} else {
			err = q.SetWorkRequestCodeModule(ctx, db.SetWorkRequestCodeModuleParams{OrganizationID: org.ID, ConversationID: conv.ID, ModuleID: m.ID, SetBy: int8Of(user)})
			v := toCodeModule(*m)
			out.Module, change.Payload["module_uuid"] = &v, m.Uuid.String()
		}
		if err != nil {
			return mapCodeError(err)
		}
		return s.requests.write(ctx, q, c, conv, events.WorkRequestUpdated, change, codeKind)
	})
	return out, err
}

// normalizeModule trims a module and checks its limits.
func normalizeModule(in *model.CodeModuleInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(in.Name); n == 0 || n > maxModuleName {
		return invalid("name", "invalid", fmt.Sprintf("1-%d characters", maxModuleName))
	}
	in.Description = strings.TrimSpace(in.Description)
	if utf8.RuneCountInString(in.Description) > maxModuleDescription {
		return invalid("description", "too_long", fmt.Sprintf("at most %d characters", maxModuleDescription))
	}
	paths := []string{}
	for _, raw := range in.Paths {
		p := strings.Trim(strings.TrimSpace(raw), "/")
		if p == "" || slices.Contains(paths, p) {
			continue
		}
		if len(p) > maxModulePath || slices.Contains(strings.Split(p, "/"), "..") {
			return invalid("paths", "invalid", fmt.Sprintf("folders of the repository, at most %d characters each", maxModulePath))
		}
		paths = append(paths, p)
	}
	if len(paths) > maxModulePaths {
		return invalid("paths", "too_many", fmt.Sprintf("at most %d folders", maxModulePaths))
	}
	owners := []string{}
	for _, raw := range in.Owners {
		o := strings.TrimSpace(raw)
		if o == "" || slices.Contains(owners, o) {
			continue
		}
		if utf8.RuneCountInString(o) > maxModuleOwner || strings.ContainsAny(o, " \t\n") {
			return invalid("owners", "invalid", fmt.Sprintf("@user, @org/team or e-mail addresses, at most %d characters each", maxModuleOwner))
		}
		owners = append(owners, o)
	}
	if len(owners) > maxModuleOwners {
		return invalid("owners", "too_many", fmt.Sprintf("at most %d owners", maxModuleOwners))
	}
	in.Paths, in.Owners = paths, owners
	return nil
}

func mapCodeError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch {
		case pg.Code == "23505" && pg.ConstraintName == "uq_work_code_modules_name":
			return model.ErrCodeModuleTaken
		case pg.Code == "23503" && strings.HasPrefix(pg.ConstraintName, "fk_work_request_code_modules"):
			return model.ErrProjectRequestNotFound // the request left the project meanwhile
		}
	}
	return err
}

func toCodeRepository(r db.WorkCodeRepository) model.CodeRepository {
	out := model.CodeRepository{UUID: r.Uuid, Provider: r.Provider, Repository: r.Repository, Branch: r.Branch, Commit: r.ExtractedCommit}
	if r.ExtractedAt.Valid {
		t := r.ExtractedAt.Time
		out.ExtractedAt = &t
	}
	return out
}

func toCodeModule(m db.WorkCodeModule) model.CodeModule {
	return model.CodeModule{
		UUID: m.Uuid, Name: m.Name, Description: m.Description, Paths: nonNil(m.Paths), Owners: nonNil(m.Owners),
		Source: m.Source, Edited: m.Edited,
	}
}

package usecase

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	private        = "private" // only people named on the project and the owner (TMS-10)
	maxName        = 120
	maxDescription = 10000
	maxEnvName     = 80
	maxURL         = 2000
)

var (
	keyRE        = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)
	privacies    = []string{"internal", "restricted", private}
	projectRoles = []string{authz.Viewer, authz.Editor, authz.Manager}
	envKinds     = []string{"prod", "stage", "dev"}
)

// ValidationError is one field-level problem (422 VALIDATION_ERROR).
type ValidationError struct{ Field, Code, Message string }

func (e *ValidationError) Error() string { return e.Field + ": " + e.Message }

func invalid(field, code, message string) error {
	return &ValidationError{Field: field, Code: code, Message: message}
}

// Projects is the project use case (TMS-20). Every method takes the caller's
// organization and user id and decides access through authz.
type Projects struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	check  authz.Checker
	tuples authz.Writer
}

// NewProjects builds the project use case.
func NewProjects(pool *pgxpool.Pool, q *db.Queries, check authz.Checker, tuples authz.Writer) *Projects {
	return &Projects{pool: pool, q: q, check: check, tuples: tuples}
}

func object(id int64) authz.Object { return authz.Object{Type: authz.TypeProject, ID: id} }

// owner links a project to its owner department, whose roles reach it.
func owner(project, department int64) []authz.Tuple {
	return []authz.Tuple{{Object: object(project), Relation: authz.Parent, Subject: authz.Subject{Type: authz.TypeDepartment, ID: department}}}
}

// load returns the project when the user has the relation on it: not found
// when they may not see it, forbidden when they may only see it.
func (s *Projects) load(ctx context.Context, org, user int64, id uuid.UUID, relation string) (db.WorkProject, error) {
	p, err := s.q.GetWorkProjectByUUID(ctx, db.GetWorkProjectByUUIDParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return p, model.ErrProjectNotFound
	}
	if err != nil {
		return p, err
	}
	return p, s.allow(ctx, org, user, p.ID, relation)
}

// allow is nil when the user has the relation on the project.
func (s *Projects) allow(ctx context.Context, org, user, project int64, relation string) error {
	for _, step := range []struct {
		relation string
		denied   error
	}{{authz.CanView, model.ErrProjectNotFound}, {relation, model.ErrForbidden}} {
		ok, err := s.check.Check(ctx, org, authz.User(user), step.relation, object(project))
		if err != nil {
			return err
		}
		if !ok {
			return step.denied
		}
	}
	return nil
}

// department returns the id of a department on which the user has the relation
// for good: owning a project there gives lasting access (TMS-12).
func (s *Projects) department(ctx context.Context, org, user int64, id uuid.UUID, relation string) (int64, error) {
	d, err := s.q.GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, invalid("owner_department_uuid", "not_found", "department not found")
	}
	if err != nil {
		return 0, err
	}
	return d.ID, s.hasUntil(ctx, org, user, relation, authz.Object{Type: authz.TypeDepartment, ID: d.ID}, time.Time{})
}

// managesUntil is ErrForbidden unless the user manages the object at least
// until the given time; the zero time is for good.
func (s *Projects) managesUntil(ctx context.Context, org, user int64, o authz.Object, until time.Time) error {
	return s.hasUntil(ctx, org, user, authz.CanManage, o, until)
}

// hasUntil is managesUntil for any relation.
func (s *Projects) hasUntil(ctx context.Context, org, user int64, relation string, o authz.Object, until time.Time) error {
	ok, err := s.check.CheckUntil(ctx, org, authz.User(user), relation, o, until)
	if err == nil && !ok {
		err = model.ErrForbidden
	}
	return err
}

// List returns the projects the user may see.
func (s *Projects) List(ctx context.Context, org, user int64, f model.ProjectFilter) ([]model.Project, int64, error) {
	ids, err := s.check.ListObjects(ctx, org, authz.User(user), authz.CanView, authz.TypeProject)
	if err != nil {
		return nil, 0, err
	}
	dept := pgtype.UUID{}
	if f.Department != nil {
		dept = pgtype.UUID{Bytes: *f.Department, Valid: true}
	}
	search := strings.TrimSpace(f.Q)
	rows, err := s.q.ListWorkProjects(ctx, db.ListWorkProjectsParams{
		OrganizationID: org, Ids: ids, Archived: f.Archived, Search: search, Department: dept, LimitCount: f.Limit, OffsetCount: f.Offset,
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkProjects(ctx, db.CountWorkProjectsParams{
		OrganizationID: org, Ids: ids, Archived: f.Archived, Search: search, Department: dept,
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.Project, 0, len(rows))
	for _, r := range rows {
		out = append(out, toProject(r))
	}
	return out, total, nil
}

// effectiveAI is WorkProjectAIEnabled for a row already read.
func effectiveAI(privacy string, own pgtype.Bool) bool {
	if own.Valid {
		return own.Bool
	}
	return privacy != private
}

func toProject(r db.ListWorkProjectsRow) model.Project {
	p := model.Project{
		UUID: r.Uuid, Key: r.Key, Name: r.Name, Description: r.Description, Privacy: r.Privacy, LabelRequired: r.LabelRequired, Version: r.Version,
		OwnerDepartment: model.DepartmentRef{UUID: r.DepartmentUuid, Name: r.DepartmentName, Color: r.DepartmentColor},
		CreatedAt:       r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	p.EffectiveEstimationMeasure = r.EffectiveEstimationMeasure
	if r.EstimationMeasure.Valid {
		p.EstimationMeasure = &r.EstimationMeasure.String
	}
	p.EffectiveAIEnabled = effectiveAI(r.Privacy, r.AiEnabled)
	if r.AiEnabled.Valid {
		p.AIEnabled = &r.AiEnabled.Bool
	}
	if r.ArchivedAt.Valid {
		p.ArchivedAt = &r.ArchivedAt.Time
	}
	return p
}

// Get returns one project.
func (s *Projects) Get(ctx context.Context, org, user int64, id uuid.UUID) (model.ProjectDetail, error) {
	p, err := s.load(ctx, org, user, id, authz.CanView)
	if err != nil {
		return model.ProjectDetail{}, err
	}
	return s.detail(ctx, org, user, p.ID)
}

func (s *Projects) detail(ctx context.Context, org, user, id int64) (model.ProjectDetail, error) {
	out := model.ProjectDetail{Departments: []model.DepartmentRef{}, Environments: []model.Environment{}}
	p, err := s.q.GetWorkProjectView(ctx, db.GetWorkProjectViewParams{OrganizationID: org, ID: id})
	if err != nil {
		return out, err
	}
	out.Project = toProject(db.ListWorkProjectsRow(p))
	departments, err := s.q.ListWorkProjectDepartments(ctx, db.ListWorkProjectDepartmentsParams{OrganizationID: org, ProjectID: id})
	if err != nil {
		return out, err
	}
	for _, d := range departments {
		out.Departments = append(out.Departments, model.DepartmentRef{UUID: d.Uuid, Name: d.Name, Color: d.Color})
	}
	environments, err := s.q.ListWorkProjectEnvironments(ctx, db.ListWorkProjectEnvironmentsParams{OrganizationID: org, ProjectID: id})
	if err != nil {
		return out, err
	}
	for _, e := range environments {
		out.Environments = append(out.Environments, toEnvironment(e))
	}
	if out.HasTasks, err = s.q.WorkProjectHasTasks(ctx, db.WorkProjectHasTasksParams{OrganizationID: org, ProjectID: id}); err != nil {
		return out, err
	}
	for relation, may := range map[string]*bool{
		authz.CanEdit: &out.CanEdit, authz.CanEditSettings: &out.CanEditSettings,
		authz.CanManageMembers: &out.CanManageMembers, authz.CanManage: &out.CanManage,
	} {
		if *may, err = s.check.Check(ctx, org, authz.User(user), relation, object(id)); err != nil {
			return out, err
		}
	}
	return out, nil
}

// Create opens a project in a department where the user may do so and makes the
// user its first manager.
func (s *Projects) Create(ctx context.Context, org, user int64, in model.ProjectInput) (model.ProjectDetail, error) {
	switch {
	case in.Name == nil:
		return model.ProjectDetail{}, invalid("name", "required", "name is required")
	case in.Key == nil:
		return model.ProjectDetail{}, invalid("key", "required", "key is required")
	case in.OwnerDepartmentUUID == nil:
		return model.ProjectDetail{}, invalid("owner_department_uuid", "required", "owner_department_uuid is required")
	}
	next := db.WorkProject{Privacy: privacies[0]}
	if _, err := apply(&next, in); err != nil {
		return model.ProjectDetail{}, err
	}
	department, err := s.department(ctx, org, user, *in.OwnerDepartmentUUID, authz.CanCreateProjects)
	if err != nil {
		return model.ProjectDetail{}, err
	}
	var created db.WorkProject
	err = s.withTx(ctx, func(q *db.Queries) error {
		created, err = q.CreateWorkProject(ctx, db.CreateWorkProjectParams{
			OrganizationID: org, OwnerDepartmentID: department, Key: next.Key, Name: next.Name,
			Description: next.Description, Privacy: next.Privacy, LabelRequired: next.LabelRequired, AiEnabled: next.AiEnabled, CreatedBy: pgtype.Int8{Int64: user, Valid: true},
		})
		if err != nil {
			return mapDBError(err)
		}
		if err := s.tuples.Write(ctx, q, org, owner(created.ID, department), nil); err != nil {
			return err
		}
		if err := s.setRole(ctx, q, org, created.ID, user, user, "", authz.Manager, authz.Window{}); err != nil {
			return err
		}
		if err := enqueue(ctx, q, events.WorkProjectCreated, org, user, created); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, projectAudit(user, "created", created.Uuid, map[string]any{"key": created.Key, aiKind: effectiveAI(created.Privacy, created.AiEnabled)}))
	})
	if err != nil {
		return model.ProjectDetail{}, err
	}
	return s.detail(ctx, org, user, created.ID)
}

// apply validates the input, writes it to p and returns the changed fields.
// The owner department is resolved by the caller.
func apply(p *db.WorkProject, in model.ProjectInput) ([]string, error) {
	changed := []string{}
	set := func(field string, dst *string, v string) {
		if *dst != v {
			*dst = v
			changed = append(changed, field)
		}
	}
	if in.Key != nil {
		key := strings.TrimSpace(*in.Key)
		if !keyRE.MatchString(key) {
			return nil, invalid("key", "invalid", "2-10 characters: A-Z and 0-9, starting with a letter")
		}
		set("key", &p.Key, key)
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if n := utf8.RuneCountInString(name); n == 0 || n > maxName {
			return nil, invalid("name", "invalid", fmt.Sprintf("1-%d characters", maxName))
		}
		set("name", &p.Name, name)
	}
	if in.Description != nil {
		if utf8.RuneCountInString(*in.Description) > maxDescription {
			return nil, invalid("description", "too_long", fmt.Sprintf("at most %d characters", maxDescription))
		}
		set("description", &p.Description, *in.Description)
	}
	if in.Privacy != nil {
		if !slices.Contains(privacies, *in.Privacy) {
			return nil, invalid("privacy", "invalid", "one of "+strings.Join(privacies, ", "))
		}
		set("privacy", &p.Privacy, *in.Privacy)
	}
	if in.LabelRequired != nil && *in.LabelRequired != p.LabelRequired {
		p.LabelRequired = *in.LabelRequired
		changed = append(changed, "label_required")
	}
	if in.EstimationMeasure.Set {
		if err := checkMeasure("estimation_measure", in.EstimationMeasure.Value); err != nil {
			return nil, err
		}
		next := pgtype.Text{}
		if v := in.EstimationMeasure.Value; v != nil {
			next = pgtype.Text{String: *v, Valid: true}
		}
		if next != p.EstimationMeasure {
			p.EstimationMeasure = next
			changed = append(changed, "estimation_measure")
		}
	}
	// Work that becomes private does not keep going to AI because the project
	// was open before; the manager decides again. Closed stays closed (TMS-72).
	ai := p.AiEnabled
	if slices.Contains(changed, "privacy") && p.Privacy == private && ai.Bool {
		ai = pgtype.Bool{}
	}
	if in.AIEnabled.Set {
		ai = pgtype.Bool{}
		if v := in.AIEnabled.Value; v != nil {
			ai = pgtype.Bool{Bool: *v, Valid: true}
		}
	}
	if ai != p.AiEnabled {
		p.AiEnabled = ai
		changed = append(changed, aiKind)
	}
	return changed, nil
}

// Update changes a project. The name and description need can_edit_settings;
// changing anything else needs can_manage (TMS-9). Moving it to another department needs the right to
// manage both the project and that department for good. So does opening a
// private project: the lasting roles it pauses, maybe the user's own, count again.
func (s *Projects) Update(ctx context.Context, org, user int64, id uuid.UUID, in model.ProjectInput) (model.ProjectDetail, error) {
	p, err := s.load(ctx, org, user, id, authz.CanEditSettings)
	if err != nil {
		return model.ProjectDetail{}, err
	}
	manages, err := s.check.Check(ctx, org, authz.User(user), authz.CanManage, object(p.ID))
	if err != nil {
		return model.ProjectDetail{}, err
	}
	department := int64(0)
	if in.OwnerDepartmentUUID != nil {
		d, err := s.q.GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org, Uuid: *in.OwnerDepartmentUUID})
		if err != nil || d.ID != p.OwnerDepartmentID {
			if department, err = s.department(ctx, org, user, *in.OwnerDepartmentUUID, authz.CanManage); err != nil {
				return model.ProjectDetail{}, err
			}
			if err := s.managesUntil(ctx, org, user, object(p.ID), time.Time{}); err != nil {
				return model.ProjectDetail{}, err
			}
		}
	}
	mayOpen := true
	if in.Privacy != nil && *in.Privacy != private {
		err := s.managesUntil(ctx, org, user, object(p.ID), time.Time{})
		if err != nil && !errors.Is(err, model.ErrForbidden) {
			return model.ProjectDetail{}, err
		}
		mayOpen = err == nil
	}
	payload := map[string]any{"key": p.Key}
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "updated", p.Uuid, payload)}
	}
	update := func(q *db.Queries, cur db.WorkProject) (string, []string, error) {
		wasPrivate := cur.Privacy == private
		changed, err := apply(&cur, in)
		if err != nil {
			return "", nil, err
		}
		// The form sends every field, so only real changes count.
		if !manages && (slices.Contains(changed, "key") || slices.Contains(changed, "privacy") || slices.Contains(changed, "estimation_measure") || slices.Contains(changed, aiKind)) {
			return "", nil, model.ErrForbidden
		}
		if slices.Contains(changed, "key") {
			used, err := q.WorkProjectHasTasks(ctx, db.WorkProjectHasTasksParams{OrganizationID: org, ProjectID: cur.ID})
			if err != nil {
				return "", nil, err
			}
			if used {
				return "", nil, model.ErrKeyLocked
			}
		}
		if wasPrivate && cur.Privacy != private && !mayOpen {
			return "", nil, model.ErrForbidden
		}
		// Roles that reach a private project from outside are paused (TMS-10), so
		// without a direct manager only the organization owner could manage it.
		if slices.Contains(changed, "privacy") && cur.Privacy == private {
			n, err := q.CountOtherWorkProjectManagers(ctx, db.CountOtherWorkProjectManagersParams{OrganizationID: org, ProjectID: cur.ID})
			if err != nil {
				return "", nil, err
			}
			if n == 0 {
				return "", nil, model.ErrLastManager
			}
		}
		if department != 0 && department != cur.OwnerDepartmentID {
			if err := s.tuples.Write(ctx, q, org, owner(cur.ID, department), owner(cur.ID, cur.OwnerDepartmentID)); err != nil {
				return "", nil, err
			}
			cur.OwnerDepartmentID = department
			changed = append(changed, "owner_department")
			if err := moveProjectTasks(ctx, q, cur, in.Replacements); err != nil {
				return "", nil, err
			}
		}
		if len(changed) == 0 {
			return "", nil, nil
		}
		payload["key"] = cur.Key
		// Who opened a private project to AI must be traceable (TMS-72).
		payload[aiKind] = effectiveAI(cur.Privacy, cur.AiEnabled)
		return events.WorkProjectUpdated, changed, mapDBError(q.UpdateWorkProject(ctx, db.UpdateWorkProjectParams{
			OrganizationID: org, ID: cur.ID, OwnerDepartmentID: cur.OwnerDepartmentID, Key: cur.Key,
			Name: cur.Name, Description: cur.Description, Privacy: cur.Privacy, LabelRequired: cur.LabelRequired,
			EstimationMeasure: cur.EstimationMeasure, AiEnabled: cur.AiEnabled,
		}))
	}
	err = s.withTx(ctx, func(q *db.Queries) error {
		// Another department may mean other statuses for the tasks.
		if department != 0 || in.EstimationMeasure.Set {
			if err := q.LockWorkConfig(ctx, org); err != nil {
				return err
			}
		}
		return s.changeIn(ctx, q, org, user, p.ID, entry, update)
	})
	if err != nil {
		return model.ProjectDetail{}, err
	}
	return s.detail(ctx, org, user, p.ID)
}

// SetArchived archives a project (read-only) or opens it again. It reports
// whether anything changed.
func (s *Projects) SetArchived(ctx context.Context, org, user int64, id uuid.UUID, archived bool) (model.ProjectDetail, bool, error) {
	p, err := s.load(ctx, org, user, id, authz.CanManage)
	if err != nil {
		return model.ProjectDetail{}, false, err
	}
	changed := false
	err = s.withTx(ctx, func(q *db.Queries) error {
		row, err := q.SetWorkProjectArchived(ctx, db.SetWorkProjectArchivedParams{OrganizationID: org, ID: p.ID, Archived: archived})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		changed = true
		name, action := events.WorkProjectUnarchived, "unarchived"
		if archived {
			name, action = events.WorkProjectArchived, "archived"
		}
		if err := enqueue(ctx, q, name, org, user, row); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, projectAudit(user, action, row.Uuid, map[string]any{"key": row.Key}))
	})
	if err != nil {
		return model.ProjectDetail{}, false, err
	}
	out, err := s.detail(ctx, org, user, p.ID)
	return out, changed, err
}

// Members lists the direct members of a project.
func (s *Projects) Members(ctx context.Context, org, user int64, id uuid.UUID, limit, offset int32) ([]model.ProjectMember, int64, error) {
	p, err := s.load(ctx, org, user, id, authz.CanView)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.q.ListWorkProjectMembers(ctx, db.ListWorkProjectMembersParams{OrganizationID: org, ProjectID: p.ID, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkProjectMembers(ctx, db.CountWorkProjectMembersParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.ProjectMember, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.ProjectMember{UUID: r.Uuid, Email: r.Email, Name: r.Name, Surname: r.Surname, Status: r.Status, Role: r.Role, JoinedAt: r.CreatedAt.Time, StartsAt: timePtr(r.StartsAt), ExpiresAt: timePtr(r.ExpiresAt)})
	}
	return out, total, nil
}

// SetMember adds an organization member to the project or changes their role,
// with an end when in.Temporary is set. It reports whether anything changed.
// The caller must manage the members for at least as long and have at least the
// access of the given and of the replaced role (TMS-9).
func (s *Projects) SetMember(ctx context.Context, org, user int64, id, member uuid.UUID, in model.MemberInput) (authz.Window, bool, error) {
	if !slices.Contains(projectRoles, in.Role) {
		return authz.Window{}, false, invalid("role", "invalid", "one of "+strings.Join(projectRoles, ", "))
	}
	w, err := accessWindow(ctx, s.q, in.Temporary)
	if err != nil {
		return w, false, err
	}
	changed, err := s.changeMember(ctx, org, user, id, member, in.Role, w, nil)
	return w, changed, err
}

// RemoveMember ends a project membership.
func (s *Projects) RemoveMember(ctx context.Context, org, user int64, id, member uuid.UUID) error {
	changed, err := s.changeMember(ctx, org, user, id, member, "", authz.Window{}, nil)
	if err == nil && !changed {
		return model.ErrMemberNotFound
	}
	return err
}

// changeMember sets or, with an empty role, ends a membership. also, when set,
// runs in the same transaction before the change, with the membership so far;
// its audit entries go before the one of the change.
func (s *Projects) changeMember(ctx context.Context, org, user int64, id, member uuid.UUID, role string, w authz.Window, also func(q *db.Queries, cur db.GetWorkProjectMemberRow) ([]audit.Entry, error)) (bool, error) {
	p, err := s.load(ctx, org, user, id, authz.CanManageMembers)
	if err != nil {
		return false, err
	}
	if role != "" {
		for _, relation := range []string{authz.CanManageMembers, authz.RoleRelation(role)} {
			if err := s.hasUntil(ctx, org, user, relation, object(p.ID), w.ExpiresAt); err != nil {
				return false, err
			}
		}
	}
	// covers says which roles the caller may replace or take away.
	covers := map[string]bool{"": true}
	for _, r := range projectRoles {
		if covers[r], err = s.check.Check(ctx, org, authz.User(user), authz.RoleRelation(r), object(p.ID)); err != nil {
			return false, err
		}
	}
	memberID, err := s.q.GetOrganizationMemberUserID(ctx, db.GetOrganizationMemberUserIDParams{OrganizationID: org, UserUuid: member})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, model.ErrMemberNotFound
	}
	if err != nil {
		return false, err
	}
	done := false
	var first []audit.Entry
	entry := func() []audit.Entry {
		if role == "" {
			return append(first, projectAudit(user, "member_removed", p.Uuid, map[string]any{"user_uuid": member.String()}))
		}
		return append(first, projectAudit(user, "member_set", p.Uuid, WithWindow(map[string]any{"user_uuid": member.String(), "role": role}, w)))
	}
	err = s.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		cur, err := q.GetWorkProjectMember(ctx, db.GetWorkProjectMemberParams{OrganizationID: org, ProjectID: p.ID, UserID: memberID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", nil, err
		}
		old, permanent := cur.Role, cur.Role != "" && !cur.ExpiresAt.Valid
		if !covers[old] {
			return "", nil, model.ErrForbidden
		}
		if role != "" && permanent && !w.Permanent() {
			return "", nil, model.ErrPermanentAccess
		}
		if old == role && (role == "" || permanent) {
			return "", nil, nil
		}
		if old == authz.Manager && permanent {
			n, err := q.CountOtherWorkProjectManagers(ctx, db.CountOtherWorkProjectManagersParams{OrganizationID: org, ProjectID: p.ID, UserID: memberID})
			if err != nil {
				return "", nil, err
			}
			if n == 0 {
				return "", nil, model.ErrLastManager
			}
		}
		if also != nil {
			if first, err = also(q, cur); err != nil {
				return "", nil, err
			}
		}
		done = true
		if err := s.setRole(ctx, q, org, p.ID, memberID, user, old, role, w); err != nil {
			return "", nil, err
		}
		if err := q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: p.ID}); err != nil {
			return "", nil, err
		}
		if role == "" {
			return events.WorkProjectMemberRemoved, []string{"members"}, nil
		}
		return events.WorkProjectMemberSet, []string{"members"}, nil
	})
	return done && err == nil, err
}

// setRole moves a member from the old to the new role ("" is no membership)
// in the table and in the permission tuples.
func (s *Projects) setRole(ctx context.Context, q *db.Queries, org, project, member, actor int64, old, role string, w authz.Window) error {
	tuple := func(relation string) authz.Tuple {
		return authz.Tuple{Object: object(project), Relation: relation, Subject: authz.User(member)}
	}
	// The table first: leaving the organization locks in the same order.
	removeOld := func() error {
		if old == "" || old == role {
			return nil
		}
		return s.tuples.Write(ctx, q, org, nil, []authz.Tuple{tuple(old)})
	}
	if role == "" {
		_, err := q.RemoveWorkProjectMember(ctx, db.RemoveWorkProjectMemberParams{OrganizationID: org, ProjectID: project, UserID: member})
		if err != nil {
			return err
		}
		return removeOld()
	}
	starts, expires := timestamps(w)
	if err := q.SetWorkProjectMember(ctx, db.SetWorkProjectMemberParams{
		OrganizationID: org, ProjectID: project, UserID: member, Role: role, AddedBy: pgtype.Int8{Int64: actor, Valid: true},
		StartsAt: starts, ExpiresAt: expires,
	}); err != nil {
		return err
	}
	if err := removeOld(); err != nil {
		return err
	}
	given, err := s.tuples.Grant(ctx, q, org, tuple(role), w)
	if err == nil && !given && !w.Permanent() {
		err = model.ErrPermanentAccess
	}
	return err
}

// SetDepartments replaces the contributing departments. They get no access by
// contributing; only the roles of the owner department reach the project.
func (s *Projects) SetDepartments(ctx context.Context, org, user int64, id uuid.UUID, in model.DepartmentsInput) (model.ProjectDetail, error) {
	p, err := s.load(ctx, org, user, id, authz.CanEditSettings)
	if err != nil {
		return model.ProjectDetail{}, err
	}
	ids := slices.Clone(in.DepartmentUUIDs)
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	ids = slices.Compact(ids)
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "departments_set", p.Uuid, map[string]any{"department_uuids": in.DepartmentUUIDs})}
	}
	err = s.change(ctx, org, user, p.ID, entry, func(q *db.Queries, cur db.WorkProject) (string, []string, error) {
		if err := q.ClearWorkProjectDepartments(ctx, db.ClearWorkProjectDepartmentsParams{OrganizationID: org, ProjectID: p.ID}); err != nil {
			return "", nil, err
		}
		n, err := q.AddWorkProjectDepartments(ctx, db.AddWorkProjectDepartmentsParams{OrganizationID: org, ProjectID: p.ID, Uuids: ids})
		if err != nil {
			return "", nil, err
		}
		if int(n) != len(ids) {
			return "", nil, invalid("department_uuids", "not_found", "department not found")
		}
		return events.WorkProjectUpdated, []string{"departments"}, q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: cur.ID})
	})
	if err != nil {
		return model.ProjectDetail{}, err
	}
	return s.detail(ctx, org, user, p.ID)
}

// CreateEnvironment adds an environment.
func (s *Projects) CreateEnvironment(ctx context.Context, org, user int64, id uuid.UUID, in model.EnvironmentInput) (model.Environment, error) {
	if in.Kind == nil {
		return model.Environment{}, invalid("kind", "required", "kind is required")
	}
	if in.Name == nil {
		return model.Environment{}, invalid("name", "required", "name is required")
	}
	return s.changeEnvironment(ctx, org, user, id, in, "environment_created", func(q *db.Queries, project int64) (db.WorkProjectEnvironment, error) {
		link := ""
		if in.URL != nil {
			link = *in.URL
		}
		return q.CreateWorkProjectEnvironment(ctx, db.CreateWorkProjectEnvironmentParams{OrganizationID: org, ProjectID: project, Kind: *in.Kind, Name: *in.Name, Url: link})
	})
}

// UpdateEnvironment changes an environment.
func (s *Projects) UpdateEnvironment(ctx context.Context, org, user int64, id, env uuid.UUID, in model.EnvironmentInput) (model.Environment, error) {
	text := func(v *string) pgtype.Text {
		if v == nil {
			return pgtype.Text{}
		}
		return pgtype.Text{String: *v, Valid: true}
	}
	return s.changeEnvironment(ctx, org, user, id, in, "environment_updated", func(q *db.Queries, project int64) (db.WorkProjectEnvironment, error) {
		return q.UpdateWorkProjectEnvironment(ctx, db.UpdateWorkProjectEnvironmentParams{OrganizationID: org, ProjectID: project, Uuid: env, Kind: text(in.Kind), Name: text(in.Name), Url: text(in.URL)})
	})
}

// DeleteEnvironment removes an environment.
func (s *Projects) DeleteEnvironment(ctx context.Context, org, user int64, id, env uuid.UUID) error {
	_, err := s.changeEnvironment(ctx, org, user, id, model.EnvironmentInput{}, "environment_deleted", func(q *db.Queries, project int64) (db.WorkProjectEnvironment, error) {
		n, err := q.DeleteWorkProjectEnvironment(ctx, db.DeleteWorkProjectEnvironmentParams{OrganizationID: org, ProjectID: project, Uuid: env})
		if err == nil && n == 0 {
			err = pgx.ErrNoRows
		}
		return db.WorkProjectEnvironment{Uuid: env}, err
	})
	return err
}

func (s *Projects) changeEnvironment(ctx context.Context, org, user int64, id uuid.UUID, in model.EnvironmentInput, action string, fn func(q *db.Queries, project int64) (db.WorkProjectEnvironment, error)) (model.Environment, error) {
	p, err := s.load(ctx, org, user, id, authz.CanEditSettings)
	if err != nil {
		return model.Environment{}, err
	}
	if err := normalizeEnvironment(in); err != nil {
		return model.Environment{}, err
	}
	var row db.WorkProjectEnvironment
	entry := func() []audit.Entry {
		payload := map[string]any{"environment_uuid": row.Uuid.String()}
		if action == "environment_created" {
			payload["kind"] = row.Kind
		}
		return []audit.Entry{projectAudit(user, action, p.Uuid, payload)}
	}
	err = s.change(ctx, org, user, p.ID, entry, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		if row, err = fn(q, p.ID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				err = model.ErrEnvironmentNotFound
			}
			return "", nil, mapDBError(err)
		}
		return events.WorkProjectUpdated, []string{"environments"}, q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: p.ID})
	})
	return toEnvironment(row), err
}

// normalizeEnvironment validates the given fields and trims them in place.
func normalizeEnvironment(in model.EnvironmentInput) error {
	if in.Kind != nil && !slices.Contains(envKinds, *in.Kind) {
		return invalid("kind", "invalid", "one of "+strings.Join(envKinds, ", "))
	}
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if n := utf8.RuneCountInString(*in.Name); n == 0 || n > maxEnvName {
			return invalid("name", "invalid", fmt.Sprintf("1-%d characters", maxEnvName))
		}
	}
	if in.URL != nil {
		*in.URL = strings.TrimSpace(*in.URL)
		if *in.URL == "" {
			return nil
		}
		// Shown as a link, so only web addresses; no password in the address.
		u, err := url.Parse(*in.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || len(*in.URL) > maxURL {
			return invalid("url", "invalid", "an http or https address without a user name")
		}
	}
	return nil
}

func toEnvironment(e db.WorkProjectEnvironment) model.Environment {
	return model.Environment{UUID: e.Uuid, Kind: e.Kind, Name: e.Name, URL: e.Url}
}

// change runs fn on the locked project and writes the event it returns and
// then the audit entries in the same transaction. Archived projects are
// read-only. An empty event name means nothing changed. entries is called after
// fn.
func (s *Projects) change(ctx context.Context, org, user, id int64, entries func() []audit.Entry, fn func(q *db.Queries, cur db.WorkProject) (event string, changed []string, err error)) error {
	return s.withTx(ctx, func(q *db.Queries) error { return s.changeIn(ctx, q, org, user, id, entries, fn) })
}

// changeIn is change in the caller's transaction.
func (s *Projects) changeIn(ctx context.Context, q *db.Queries, org, user, id int64, entries func() []audit.Entry, fn func(q *db.Queries, cur db.WorkProject) (event string, changed []string, err error)) error {
	cur, err := lockOpen(ctx, q, org, id)
	if err != nil {
		return err
	}
	name, changed, err := fn(q, cur)
	if err != nil || name == "" {
		return err
	}
	if err := enqueue(ctx, q, name, org, user, cur, changed...); err != nil {
		return err
	}
	return audit.Append(ctx, q, org, entries()...)
}

// lockOpen locks a project that is not archived until the transaction ends.
func lockOpen(ctx context.Context, q *db.Queries, org, id int64) (db.WorkProject, error) {
	p, err := q.LockWorkProject(ctx, db.LockWorkProjectParams{OrganizationID: org, ID: id})
	if err == nil && p.ArchivedAt.Valid {
		err = model.ErrArchived
	}
	return p, err
}

func projectAudit(user int64, action string, project uuid.UUID, payload map[string]any) audit.Entry {
	return audit.Entry{Actor: audit.User(user), Action: model.Resource + "." + action, Resource: model.Resource, ResourceUUID: project, Payload: payload}
}

func enqueue(ctx context.Context, q *db.Queries, name string, org, user int64, p db.WorkProject, changed ...string) error {
	ev, err := events.NewDomain(name, org, events.WorkPayload{EntityUUID: p.Uuid, ChangedFields: changed})
	if err != nil {
		return err
	}
	if user > 0 { // 0: a customer accepted an invitation
		ev = ev.WithActor(user)
	}
	return outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_project", &p.ID, &p.Uuid))
}

func (s *Projects) withTx(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func mapDBError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		switch pg.ConstraintName {
		case "uq_work_projects_org_key":
			return model.ErrKeyTaken
		case "uq_work_project_environments_name":
			return model.ErrEnvironmentTaken
		case "uq_work_git_repositories_project":
			return model.ErrGitRepositoryTaken
		case "uq_work_environment_monitors_clickfix", "uq_work_environment_monitors_external":
			return model.ErrMonitorTaken
		}
	}
	return err
}

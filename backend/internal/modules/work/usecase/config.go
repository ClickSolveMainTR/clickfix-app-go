package usecase

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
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
	maxConfigName  = 60
	maxConfigItems = 100
)

var (
	configKinds = []string{model.ConfigStatus, model.ConfigLabel, model.ConfigPriority, model.ConfigRequestStatus, model.ConfigRequestCategory}
	// kindCategories are the categories of the kinds that have them.
	kindCategories = map[string][]string{
		model.ConfigStatus:        {model.CategoryTodo, model.CategoryInProgress, model.CategoryInReview, model.CategoryDone, model.CategoryCancelled},
		model.ConfigRequestStatus: {model.CategoryOpen, model.CategoryPending, model.CategoryResolved},
	}
	colorRE = regexp.MustCompile(`^#[0-9a-f]{6}$`)
)

// Config is the use case of statuses, labels and priorities (TMS-21), of tasks
// and of requests (TMS-46). A set
// belongs to the organization, a department or a project. A scope without a set
// of its own inherits the nearest one above it, as a whole.
type Config struct {
	projects *Projects
}

// NewConfig builds the use case.
func NewConfig(projects *Projects) *Config { return &Config{projects: projects} }

// configScope is where a set belongs. The ids are the columns of the set;
// both are NULL for the organization.
type configScope struct {
	org                 int64
	object              authz.Object
	uuid                uuid.UUID
	department, project pgtype.Int8
	// owner is the department a project inherits from.
	owner pgtype.Int8
}

func projectScope(p db.WorkProject) configScope {
	return configScope{
		org: p.OrganizationID, object: object(p.ID), uuid: p.Uuid, project: int8Of(p.ID), owner: int8Of(p.OwnerDepartmentID),
	}
}

func int8Of(id int64) pgtype.Int8 { return pgtype.Int8{Int64: id, Valid: true} }

// Project returns what counts for a project the caller may see.
func (s *Config) Project(ctx context.Context, org, user int64, id uuid.UUID) (model.Config, error) {
	p, err := s.projects.load(ctx, org, user, id, authz.CanView)
	if err != nil {
		return model.Config{}, err
	}
	manage, err := s.projects.check.Check(ctx, org, authz.User(user), authz.CanManage, object(p.ID))
	if err != nil {
		return model.Config{}, err
	}
	return s.read(ctx, projectScope(p), manage)
}

// SetProject saves a set of the project. The first save ends the inheritance.
func (s *Config) SetProject(ctx context.Context, org, user int64, id uuid.UUID, kind string, in model.ConfigSetInput) (model.Config, bool, error) {
	items, err := normalizeConfig(kind, in.Items)
	if err != nil {
		return model.Config{}, false, err
	}
	return s.changeProject(ctx, org, user, id, kind, "updated", func(q *db.Queries, scope configScope) (bool, error) {
		return saveConfig(ctx, q, scope, kind, in, items)
	})
}

// ResetProject removes a set of the project, so that it inherits again.
func (s *Config) ResetProject(ctx context.Context, org, user int64, id uuid.UUID, kind string, in model.ConfigResetInput) (model.Config, bool, error) {
	if !slices.Contains(configKinds, kind) {
		return model.Config{}, false, model.ErrConfigKindNotFound
	}
	return s.changeProject(ctx, org, user, id, kind, "reset", func(q *db.Queries, scope configScope) (bool, error) {
		return resetConfig(ctx, q, scope, kind, in.Replacements)
	})
}

func (s *Config) changeProject(ctx context.Context, org, user int64, id uuid.UUID, kind, action string, fn func(q *db.Queries, scope configScope) (bool, error)) (model.Config, bool, error) {
	p, err := s.projects.load(ctx, org, user, id, authz.CanManage)
	if err != nil {
		return model.Config{}, false, err
	}
	changed := false
	entry := func() []audit.Entry { return []audit.Entry{configAudit(user, action, kind, projectScope(p))} }
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		if err := q.LockWorkConfig(ctx, org); err != nil {
			return err
		}
		return s.projects.changeIn(ctx, q, org, user, p.ID, entry, func(q *db.Queries, cur db.WorkProject) (string, []string, error) {
			p = cur
			if changed, err = fn(q, projectScope(cur)); err != nil || !changed {
				return "", nil, err
			}
			return events.WorkConfigUpdated, []string{kind}, nil
		})
	})
	if err != nil {
		return model.Config{}, false, mapConfigError(err)
	}
	out, err := s.read(ctx, projectScope(p), true)
	return out, changed, err
}

func configAudit(user int64, action, kind string, scope configScope) audit.Entry {
	return audit.Entry{
		Actor: audit.User(user), Action: model.ConfigResource + "." + action, Resource: model.ConfigResource, ResourceUUID: scope.uuid,
		Payload: map[string]any{"scope": scope.object.Type, "kind": kind},
	}
}

// Scope returns what counts for the organization or a department. Every user
// of the module may read it: projects show the same names.
func (s *Config) Scope(ctx context.Context, org orgctx.Scope, user int64, typ string, id uuid.UUID) (model.Config, error) {
	scope, manage, err := s.scope(ctx, org, user, typ, id)
	if err != nil {
		return model.Config{}, err
	}
	return s.read(ctx, scope, manage)
}

// SetScope saves a set of the organization or a department.
func (s *Config) SetScope(ctx context.Context, org orgctx.Scope, user int64, typ string, id uuid.UUID, kind string, in model.ConfigSetInput) (model.Config, bool, error) {
	items, err := normalizeConfig(kind, in.Items)
	if err != nil {
		return model.Config{}, false, err
	}
	return s.changeScope(ctx, org, user, typ, id, kind, "updated", func(q *db.Queries, scope configScope) (bool, error) {
		return saveConfig(ctx, q, scope, kind, in, items)
	})
}

// ResetScope removes a set of a department, so that it inherits again.
func (s *Config) ResetScope(ctx context.Context, org orgctx.Scope, user int64, typ string, id uuid.UUID, kind string, in model.ConfigResetInput) (model.Config, bool, error) {
	if !slices.Contains(configKinds, kind) {
		return model.Config{}, false, model.ErrConfigKindNotFound
	}
	return s.changeScope(ctx, org, user, typ, id, kind, "reset", func(q *db.Queries, scope configScope) (bool, error) {
		if scope.object.Type == authz.TypeOrganization {
			return false, model.ErrConfigRequired
		}
		return resetConfig(ctx, q, scope, kind, in.Replacements)
	})
}

func (s *Config) changeScope(ctx context.Context, org orgctx.Scope, user int64, typ string, id uuid.UUID, kind, action string, fn func(q *db.Queries, scope configScope) (bool, error)) (model.Config, bool, error) {
	scope, manage, err := s.scope(ctx, org, user, typ, id)
	if err != nil {
		return model.Config{}, false, err
	}
	if !manage {
		return model.Config{}, false, model.ErrForbidden
	}
	changed := false
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		if err := q.LockWorkConfig(ctx, org.ID); err != nil {
			return err
		}
		if changed, err = fn(q, scope); err != nil || !changed {
			return err
		}
		ev, err := events.NewDomain(events.WorkConfigUpdated, org.ID, events.WorkPayload{EntityUUID: scope.uuid, ChangedFields: []string{kind}})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity(scope.object.Type, &scope.object.ID, &scope.uuid).WithActor(user)); err != nil {
			return err
		}
		return audit.Append(ctx, q, org.ID, configAudit(user, action, kind, scope))
	})
	if err != nil {
		return model.Config{}, false, mapConfigError(err)
	}
	out, err := s.read(ctx, scope, true)
	return out, changed, err
}

// scope resolves the organization or a department and whether the caller
// manages it: a work manager there or above, or tenant.work.admin.
func (s *Config) scope(ctx context.Context, org orgctx.Scope, user int64, typ string, id uuid.UUID) (configScope, bool, error) {
	out := configScope{org: org.ID, uuid: id, object: authz.Object{Type: typ}}
	switch typ {
	case authz.TypeOrganization:
		if id != org.UUID {
			return out, false, model.ErrScopeNotFound
		}
		out.object.ID = org.ID
	case authz.TypeDepartment:
		d, err := s.projects.q.GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org.ID, Uuid: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return out, false, model.ErrScopeNotFound
		}
		if err != nil {
			return out, false, err
		}
		out.object.ID, out.department = d.ID, int8Of(d.ID)
	default:
		return out, false, model.ErrScopeNotFound
	}
	if org.Has(rbac.PermTenantWorkAdmin) {
		return out, true, nil
	}
	manage, err := s.projects.check.Check(ctx, org.ID, authz.User(user), authz.CanManage, out.object)
	return out, manage, err
}

func (s *Config) read(ctx context.Context, scope configScope, manage bool) (model.Config, error) {
	out := model.Config{CanManage: manage}
	department := scope.department
	if scope.project.Valid {
		department = scope.owner
	}
	sets, rows, err := effectiveSets(ctx, s.projects.q, scope.org, department, scope.project)
	if err != nil {
		return out, err
	}
	for _, set := range sets {
		view := model.ConfigSet{Source: authz.TypeOrganization, Items: []model.ConfigItem{}}
		switch {
		case set.ProjectID.Valid:
			view.Source = authz.TypeProject
		case set.DepartmentID.Valid:
			view.Source = authz.TypeDepartment
		}
		if view.Source == scope.object.Type {
			view.Version = set.Version
		}
		for _, r := range rows {
			if r.SetID != set.ID {
				continue
			}
			item := model.ConfigItem{UUID: r.Uuid, Name: r.Name, Color: r.Color, IsDefault: r.IsDefault}
			if r.Category.Valid {
				item.Category = &r.Category.String
			}
			view.Items = append(view.Items, item)
		}
		switch set.Kind {
		case model.ConfigStatus:
			out.Statuses = view
		case model.ConfigLabel:
			out.Labels = view
		case model.ConfigPriority:
			out.Priorities = view
		case model.ConfigRequestStatus:
			out.RequestStatuses = view
		case model.ConfigRequestCategory:
			out.RequestCategories = view
		}
	}
	return out, nil
}

// effectiveSets returns the set of each kind that counts and all their items,
// in order.
func effectiveSets(ctx context.Context, q *db.Queries, org int64, department, project pgtype.Int8) ([]db.WorkConfigSet, []db.WorkConfigItem, error) {
	sets, err := q.WorkConfigSets(ctx, db.WorkConfigSetsParams{OrganizationID: org, DepartmentID: department, ProjectID: project})
	if err != nil {
		return nil, nil, err
	}
	ids := make([]int64, 0, len(sets))
	for _, set := range sets {
		ids = append(ids, set.ID)
	}
	rows, err := q.WorkConfigItems(ctx, db.WorkConfigItemsParams{OrganizationID: org, SetIds: ids})
	return sets, rows, err
}

// normalizeConfig checks a whole set and returns its items trimmed.
func normalizeConfig(kind string, in []model.ConfigItemInput) ([]model.ConfigItemInput, error) {
	if !slices.Contains(configKinds, kind) {
		return nil, model.ErrConfigKindNotFound
	}
	if len(in) > maxConfigItems {
		return nil, invalid("items", "too_many", fmt.Sprintf("at most %d items", maxConfigItems))
	}
	items := slices.Clone(in)
	names, ids, categories, defaults := map[string]bool{}, map[uuid.UUID]bool{}, map[string]bool{}, 0
	for i := range items {
		it := &items[i]
		field := func(name string) string { return fmt.Sprintf("items.%d.%s", i, name) }
		it.Name, it.Color = strings.TrimSpace(it.Name), strings.ToLower(strings.TrimSpace(it.Color))
		if n := utf8.RuneCountInString(it.Name); n == 0 || n > maxConfigName {
			return nil, invalid(field("name"), "invalid", fmt.Sprintf("1-%d characters", maxConfigName))
		}
		key := strings.ToLower(it.Name)
		if names[key] {
			return nil, invalid(field("name"), "taken", "the name is already in the set")
		}
		names[key] = true
		if !colorRE.MatchString(it.Color) {
			return nil, invalid(field("color"), "invalid", "a color like #3b82f6")
		}
		if it.UUID != nil {
			if ids[*it.UUID] {
				return nil, invalid(field("uuid"), "duplicate", "the item is in the set twice")
			}
			ids[*it.UUID] = true
		}
		if allowed := kindCategories[kind]; allowed != nil {
			if it.Category == nil || !slices.Contains(allowed, *it.Category) {
				return nil, invalid(field("category"), "invalid", "one of "+strings.Join(allowed, ", "))
			}
			categories[*it.Category] = true
		} else if it.Category != nil {
			return nil, invalid(field("category"), "invalid", "only statuses have a category")
		}
		if it.IsDefault {
			if kind != model.ConfigPriority {
				return nil, invalid(field("is_default"), "invalid", "only priorities have a default")
			}
			defaults++
		}
	}
	switch {
	case kind == model.ConfigStatus && (!categories[model.CategoryTodo] || !categories[model.CategoryDone]):
		return nil, invalid("items", "category_required", "at least one todo and one done status")
	// Whatever state a conversation gets into, its request needs a status.
	case kind == model.ConfigRequestStatus && len(categories) != len(kindCategories[kind]):
		return nil, invalid("items", "category_required", "at least one open, one pending and one resolved status")
	case kind == model.ConfigPriority && defaults != 1:
		return nil, invalid("items", "default_required", "exactly one default priority")
	}
	return items, nil
}

// saveConfig makes the set of the scope equal to items and reports whether
// that changed anything. in.Version is what the caller has seen; 0 means the
// scope had no set of its own. Tasks of items that no longer count move.
func saveConfig(ctx context.Context, q *db.Queries, scope configScope, kind string, in model.ConfigSetInput, items []model.ConfigItemInput) (bool, error) {
	version := in.Version
	if err := q.AddWorkConfigSet(ctx, db.AddWorkConfigSetParams{OrganizationID: scope.org, Kind: kind, DepartmentID: scope.department, ProjectID: scope.project}); err != nil {
		return false, err
	}
	set, err := q.LockWorkConfigSet(ctx, db.LockWorkConfigSetParams{OrganizationID: scope.org, Kind: kind, DepartmentID: scope.department, ProjectID: scope.project})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && set.Version != version) {
		return false, model.ErrConfigChanged
	}
	if err != nil {
		return false, err
	}
	rows, err := q.WorkConfigItems(ctx, db.WorkConfigItemsParams{OrganizationID: scope.org, SetIds: []int64{set.ID}})
	if err != nil {
		return false, err
	}
	old := make(map[uuid.UUID]db.WorkConfigItem, len(rows))
	for _, r := range rows {
		old[r.Uuid] = r
	}
	var added []db.AddWorkConfigItemParams
	var updated []db.UpdateWorkConfigItemParams
	for i, it := range items {
		category := pgtype.Text{}
		if it.Category != nil {
			category = pgtype.Text{String: *it.Category, Valid: true}
		}
		order := int32(i) //nolint:gosec // at most maxConfigItems
		if it.UUID == nil {
			added = append(added, db.AddWorkConfigItemParams{
				OrganizationID: scope.org, SetID: set.ID, Kind: kind, Name: it.Name, Color: it.Color, Category: category, IsDefault: it.IsDefault, SortOrder: order,
			})
			continue
		}
		cur, ok := old[*it.UUID]
		if !ok {
			return false, invalid(fmt.Sprintf("items.%d.uuid", i), "not_found", "the item is not in this set")
		}
		delete(old, *it.UUID)
		next := cur
		next.Name, next.Color, next.Category, next.IsDefault, next.SortOrder = it.Name, it.Color, category, it.IsDefault, order
		if next != cur {
			updated = append(updated, db.UpdateWorkConfigItemParams{
				OrganizationID: scope.org, SetID: set.ID, ID: cur.ID, Name: it.Name, Color: it.Color, Category: category, IsDefault: it.IsDefault, SortOrder: order,
			})
		}
	}
	// A new set is a change even when it is empty: the scope stops inheriting.
	if version != 0 && len(added)+len(updated)+len(old) == 0 {
		return false, nil
	}
	if len(updated)+len(added) > 0 {
		if err := moveDefault(ctx, q, scope.org, set.ID, rows, items); err != nil {
			return false, err
		}
	}
	for _, u := range updated {
		if err := q.UpdateWorkConfigItem(ctx, u); err != nil {
			return false, err
		}
	}
	for _, a := range added {
		if err := q.AddWorkConfigItem(ctx, a); err != nil {
			return false, err
		}
	}
	if version == 0 || len(old) > 0 {
		rows, err := q.WorkConfigItems(ctx, db.WorkConfigItemsParams{OrganizationID: scope.org, SetIds: []int64{set.ID}})
		if err != nil {
			return false, err
		}
		rows = slices.DeleteFunc(rows, func(r db.WorkConfigItem) bool { _, gone := old[r.Uuid]; return gone })
		if err := moveScopeTasks(ctx, q, scope, kind, rows, in.Replacements); err != nil {
			return false, err
		}
	}
	for _, r := range old {
		if err := q.DeleteWorkConfigItem(ctx, db.DeleteWorkConfigItemParams{OrganizationID: scope.org, SetID: set.ID, ID: r.ID}); err != nil {
			return false, err
		}
	}
	return true, q.TouchWorkConfigSet(ctx, db.TouchWorkConfigSetParams{OrganizationID: scope.org, ID: set.ID})
}

// moveDefault clears the default when another item takes it over: the old one
// must let go before the new one gets it.
func moveDefault(ctx context.Context, q *db.Queries, org, set int64, rows []db.WorkConfigItem, items []model.ConfigItemInput) error {
	i := slices.IndexFunc(rows, func(r db.WorkConfigItem) bool { return r.IsDefault })
	if i < 0 || slices.ContainsFunc(items, func(it model.ConfigItemInput) bool { return it.IsDefault && it.UUID != nil && *it.UUID == rows[i].Uuid }) {
		return nil
	}
	return q.ClearWorkConfigDefault(ctx, db.ClearWorkConfigDefaultParams{OrganizationID: org, SetID: set})
}

// resetConfig moves the tasks to what the scope inherits and removes its set.
func resetConfig(ctx context.Context, q *db.Queries, scope configScope, kind string, replacements []model.Replacement) (bool, error) {
	_, err := q.LockWorkConfigSet(ctx, db.LockWorkConfigSetParams{OrganizationID: scope.org, Kind: kind, DepartmentID: scope.department, ProjectID: scope.project})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// scope.owner is the department above a project and empty for a department.
	sets, rows, err := effectiveSets(ctx, q, scope.org, scope.owner, pgtype.Int8{})
	if err != nil {
		return false, err
	}
	if err := moveScopeTasks(ctx, q, scope, kind, itemsOf(sets, rows, kind), replacements); err != nil {
		return false, err
	}
	n, err := q.DeleteWorkConfigSet(ctx, db.DeleteWorkConfigSetParams{OrganizationID: scope.org, Kind: kind, DepartmentID: scope.department, ProjectID: scope.project})
	return n > 0, err
}

// mapConfigError names the two database refusals a save can meet: a name the
// database finds equal to another one, and a department deleted meanwhile.
func mapConfigError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.ConstraintName {
		case "ex_work_config_items_name":
			return invalid("items", "taken", "two items have the same name")
		case "fk_work_config_sets_department":
			return model.ErrScopeNotFound
		}
	}
	return err
}

package usecase

import (
	"context"
	"errors"
	"slices"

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
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// maxGoalDepth is how many goals may stand below one another.
	maxGoalDepth = 5
	maxGoals     = 500
)

// Goals is the use case of goals (TMS-34). Organization and department goals
// are seen by everyone who uses work management and set up by the work manager
// of that scope; a project goal follows its project.
type Goals struct {
	tasks *Tasks
}

// NewGoals builds the use case.
func NewGoals(tasks *Tasks) *Goals { return &Goals{tasks: tasks} }

func (s *Goals) q() *db.Queries { return s.tasks.projects.q }

// goalTree is the goals of an organization with what is linked to them.
type goalTree struct {
	rows       []db.ListWorkGoalsRow
	byID       map[int64]db.ListWorkGoalsRow
	children   map[int64][]int64
	tasks      map[int64][]db.ListWorkGoalTasksRow
	milestones map[int64][]db.ListWorkGoalMilestonesRow

	visible map[int64]bool // projects the caller sees
	manage  map[authz.Object]bool
}

func (s *Goals) tree(ctx context.Context, org orgctx.Scope, user int64) (*goalTree, error) {
	t := &goalTree{
		byID: map[int64]db.ListWorkGoalsRow{}, children: map[int64][]int64{},
		tasks: map[int64][]db.ListWorkGoalTasksRow{}, milestones: map[int64][]db.ListWorkGoalMilestonesRow{},
		visible: map[int64]bool{}, manage: map[authz.Object]bool{},
	}
	var err error
	if t.rows, err = s.q().ListWorkGoals(ctx, org.ID); err != nil {
		return nil, err
	}
	for _, r := range t.rows {
		t.byID[r.WorkGoal.ID] = r
		if r.WorkGoal.ParentID.Valid {
			t.children[r.WorkGoal.ParentID.Int64] = append(t.children[r.WorkGoal.ParentID.Int64], r.WorkGoal.ID)
		}
	}
	tasks, err := s.q().ListWorkGoalTasks(ctx, org.ID)
	if err != nil {
		return nil, err
	}
	for _, r := range tasks {
		t.tasks[r.GoalID] = append(t.tasks[r.GoalID], r)
	}
	milestones, err := s.q().ListWorkGoalMilestones(ctx, org.ID)
	if err != nil {
		return nil, err
	}
	for _, r := range milestones {
		t.milestones[r.GoalID] = append(t.milestones[r.GoalID], r)
	}
	ids, err := s.tasks.projects.check.ListObjects(ctx, org.ID, authz.User(user), authz.CanView, authz.TypeProject)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		t.visible[id] = true
	}
	return t, nil
}

func (t *goalTree) sees(g db.WorkGoal) bool {
	return !g.ProjectID.Valid || t.visible[g.ProjectID.Int64]
}

func percent(done, total int64) int {
	if total == 0 {
		return 0
	}
	return int(done * 100 / total)
}

// progress is the mean of the goal's parts and how many parts there are. The
// tree has no cycles: a parent is set once, when the goal is made.
func (t *goalTree) progress(id int64) (int, int) {
	sum, parts := 0, 0
	for _, task := range t.tasks[id] {
		parts++
		if task.Done {
			sum += 100
		}
	}
	for _, m := range t.milestones[id] {
		parts++
		sum += percent(m.DoneTasks, m.Tasks)
	}
	for _, child := range t.children[id] {
		parts++
		p, _ := t.progress(child)
		sum += p
	}
	if parts == 0 {
		return 0, 0
	}
	return sum / parts, parts
}

// canManage asks once per scope whether the caller sets up goals there.
func (s *Goals) canManage(ctx context.Context, org orgctx.Scope, user int64, t *goalTree, department, project pgtype.Int8) (bool, error) {
	o := authz.Object{Type: authz.TypeOrganization, ID: org.ID}
	switch {
	case project.Valid:
		o = object(project.Int64)
	case department.Valid:
		o = authz.Object{Type: authz.TypeDepartment, ID: department.Int64}
	}
	// The organization permission never opens a project.
	if !project.Valid && org.Has(rbac.PermTenantWorkAdmin) {
		return true, nil
	}
	if known, ok := t.manage[o]; ok {
		return known, nil
	}
	ok, err := s.tasks.projects.check.Check(ctx, org.ID, authz.User(user), authz.CanManage, o)
	if err != nil {
		return false, err
	}
	t.manage[o] = ok
	return ok, nil
}

func (s *Goals) toGoal(ctx context.Context, org orgctx.Scope, user int64, t *goalTree, r db.ListWorkGoalsRow) (model.Goal, error) {
	g := r.WorkGoal
	out := model.Goal{UUID: g.Uuid, Scope: model.GoalOrganization, Name: g.Name, Description: g.Description}
	if parent, ok := t.byID[g.ParentID.Int64]; ok && g.ParentID.Valid && t.sees(parent.WorkGoal) {
		id := parent.WorkGoal.Uuid
		out.ParentUUID = &id
	}
	if r.DepartmentUuid.Valid {
		out.Scope = model.GoalDepartment
		out.Department = &model.GoalRef{UUID: uuid.UUID(r.DepartmentUuid.Bytes), Name: r.DepartmentName.String}
	}
	if r.ProjectUuid.Valid {
		out.Scope = model.GoalProject
		out.Project = &model.GoalRef{UUID: uuid.UUID(r.ProjectUuid.Bytes), Name: r.ProjectName.String}
	}
	if g.DueDate.Valid {
		day := g.DueDate.Time.Format("2006-01-02")
		out.DueDate = &day
	}
	out.Progress, out.PartCount = t.progress(g.ID)
	var err error
	out.CanManage, err = s.canManage(ctx, org, user, t, g.DepartmentID, g.ProjectID)
	return out, err
}

// List returns the goals the caller sees.
func (s *Goals) List(ctx context.Context, org orgctx.Scope, user int64) (model.GoalList, error) {
	out := model.GoalList{Items: []model.Goal{}}
	t, err := s.tree(ctx, org, user)
	if err != nil {
		return out, err
	}
	for _, r := range t.rows {
		if !t.sees(r.WorkGoal) {
			continue
		}
		g, err := s.toGoal(ctx, org, user, t, r)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, g)
	}
	out.CanCreateOrganization, err = s.canManage(ctx, org, user, t, pgtype.Int8{}, pgtype.Int8{})
	return out, err
}

// find returns the tree and one goal of it that the caller sees.
func (s *Goals) find(ctx context.Context, org orgctx.Scope, user int64, id uuid.UUID) (*goalTree, db.ListWorkGoalsRow, error) {
	t, err := s.tree(ctx, org, user)
	if err != nil {
		return nil, db.ListWorkGoalsRow{}, err
	}
	i := slices.IndexFunc(t.rows, func(r db.ListWorkGoalsRow) bool { return r.WorkGoal.Uuid == id })
	if i < 0 || !t.sees(t.rows[i].WorkGoal) {
		return nil, db.ListWorkGoalsRow{}, model.ErrGoalNotFound
	}
	return t, t.rows[i], nil
}

// managed is find for a change: the caller has to manage the goal's scope.
func (s *Goals) managed(ctx context.Context, org orgctx.Scope, user int64, id uuid.UUID) (*goalTree, db.ListWorkGoalsRow, error) {
	t, r, err := s.find(ctx, org, user, id)
	if err != nil {
		return t, r, err
	}
	ok, err := s.canManage(ctx, org, user, t, r.WorkGoal.DepartmentID, r.WorkGoal.ProjectID)
	if err == nil && !ok {
		err = model.ErrForbidden
	}
	return t, r, err
}

// Get returns a goal with what is linked to it.
func (s *Goals) Get(ctx context.Context, org orgctx.Scope, user int64, id uuid.UUID) (model.GoalDetail, error) {
	out := model.GoalDetail{Tasks: []model.GoalTask{}, Milestones: []model.GoalMilestone{}}
	t, r, err := s.find(ctx, org, user, id)
	if err != nil {
		return out, err
	}
	if out.Goal, err = s.toGoal(ctx, org, user, t, r); err != nil {
		return out, err
	}
	for _, task := range t.tasks[r.WorkGoal.ID] {
		if !t.visible[task.ProjectID] {
			out.HiddenCount++
			continue
		}
		out.Tasks = append(out.Tasks, model.GoalTask{UUID: task.Uuid, Code: taskCode(task.ProjectKey, task.Number), Title: task.Title, Done: task.Done})
	}
	for _, m := range t.milestones[r.WorkGoal.ID] {
		if !t.visible[m.ProjectID] {
			out.HiddenCount++
			continue
		}
		out.Milestones = append(out.Milestones, model.GoalMilestone{UUID: m.Uuid, Name: m.Name, ProjectName: m.ProjectName, Progress: percent(m.DoneTasks, m.Tasks)})
	}
	return out, nil
}

// write runs fn in a transaction that holds the goal tree of the organization.
func (s *Goals) write(ctx context.Context, org int64, fn func(q *db.Queries) error) error {
	return pgx.BeginFunc(ctx, s.tasks.projects.pool, func(tx pgx.Tx) error {
		q := s.q().WithTx(tx)
		if err := q.LockWorkGoalOrganization(ctx, org); err != nil {
			return err
		}
		return fn(q)
	})
}

// place resolves where a new goal belongs and checks that it may stand below
// its parent: a goal is as wide as its parent or narrower.
func (s *Goals) place(ctx context.Context, org orgctx.Scope, user int64, t *goalTree, in model.GoalInput) (db.CreateWorkGoalParams, error) {
	out := db.CreateWorkGoalParams{OrganizationID: org.ID, CreatedBy: int8Of(user)}
	var projectDepartment int64
	switch in.Scope {
	case model.GoalOrganization:
	case model.GoalDepartment:
		if in.DepartmentUUID == nil {
			return out, invalid("department_uuid", "required", "department_uuid is required")
		}
		d, err := s.q().GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org.ID, Uuid: *in.DepartmentUUID})
		if errors.Is(err, pgx.ErrNoRows) {
			return out, invalid("department_uuid", "not_found", "department not found")
		}
		if err != nil {
			return out, err
		}
		out.DepartmentID = int8Of(d.ID)
	case model.GoalProject:
		if in.ProjectUUID == nil {
			return out, invalid("project_uuid", "required", "project_uuid is required")
		}
		p, err := s.tasks.projects.load(ctx, org.ID, user, *in.ProjectUUID, authz.CanView)
		if err != nil {
			return out, err
		}
		if p.ArchivedAt.Valid {
			return out, model.ErrArchived
		}
		out.ProjectID, projectDepartment = int8Of(p.ID), p.OwnerDepartmentID
	default:
		return out, invalid("scope", "invalid", "scope is organization, department or project")
	}
	if in.ParentUUID == nil {
		return out, nil
	}
	i := slices.IndexFunc(t.rows, func(r db.ListWorkGoalsRow) bool { return r.WorkGoal.Uuid == *in.ParentUUID })
	if i < 0 || !t.sees(t.rows[i].WorkGoal) {
		return out, invalid("parent_uuid", "not_found", "no such goal")
	}
	parent := t.rows[i].WorkGoal
	fits := true
	switch {
	case parent.ProjectID.Valid:
		fits = out.ProjectID == parent.ProjectID
	case parent.DepartmentID.Valid:
		fits = out.DepartmentID == parent.DepartmentID || (out.ProjectID.Valid && projectDepartment == parent.DepartmentID.Int64)
	}
	if !fits {
		return out, invalid("parent_uuid", "scope", "a goal cannot be wider than the goal above it")
	}
	depth := 1
	for g := parent; g.ParentID.Valid; g = t.byID[g.ParentID.Int64].WorkGoal {
		depth++
	}
	if depth >= maxGoalDepth {
		return out, invalid("parent_uuid", "too_deep", "goals go at most 5 levels deep")
	}
	out.ParentID = int8Of(parent.ID)
	return out, nil
}

// Create adds a goal.
func (s *Goals) Create(ctx context.Context, org orgctx.Scope, user int64, in model.GoalInput) (model.Goal, error) {
	if in.Name == nil {
		return model.Goal{}, invalid("name", "required", "name is required")
	}
	// The fields are those of a milestone, with the same rules.
	var next db.WorkMilestone
	if _, err := applyMilestone(&next, model.MilestoneInput{Name: in.Name, Description: in.Description, DueDate: in.DueDate}); err != nil {
		return model.Goal{}, err
	}
	t, err := s.tree(ctx, org, user)
	if err != nil {
		return model.Goal{}, err
	}
	params, err := s.place(ctx, org, user, t, in)
	if err != nil {
		return model.Goal{}, err
	}
	ok, err := s.canManage(ctx, org, user, t, params.DepartmentID, params.ProjectID)
	if err != nil {
		return model.Goal{}, err
	}
	if !ok {
		return model.Goal{}, model.ErrForbidden
	}
	params.Name, params.Description, params.DueDate = next.Name, next.Description, next.DueDate
	var created db.WorkGoal
	err = s.write(ctx, org.ID, func(q *db.Queries) error {
		n, err := q.CountWorkGoals(ctx, org.ID)
		if err != nil {
			return err
		}
		if n >= maxGoals {
			return invalid("name", "limit", "an organization has at most 500 goals")
		}
		if created, err = q.CreateWorkGoal(ctx, params); err != nil {
			return err
		}
		return recordGoal(ctx, q, events.WorkGoalCreated, "created", org.ID, user, created, map[string]any{})
	})
	if err != nil {
		return model.Goal{}, err
	}
	out, err := s.Get(ctx, org, user, created.Uuid)
	return out.Goal, err
}

// Update changes the name, the description and the date of a goal.
func (s *Goals) Update(ctx context.Context, org orgctx.Scope, user int64, id uuid.UUID, in model.GoalInput) (model.Goal, error) {
	_, r, err := s.managed(ctx, org, user, id)
	if err != nil {
		return model.Goal{}, err
	}
	g := r.WorkGoal
	next := db.WorkMilestone{Name: g.Name, Description: g.Description, DueDate: g.DueDate}
	changed, err := applyMilestone(&next, model.MilestoneInput{Name: in.Name, Description: in.Description, DueDate: in.DueDate})
	if err != nil {
		return model.Goal{}, err
	}
	if len(changed) > 0 {
		err = s.write(ctx, org.ID, func(q *db.Queries) error {
			if err := q.UpdateWorkGoal(ctx, db.UpdateWorkGoalParams{
				OrganizationID: org.ID, ID: g.ID, Name: next.Name, Description: next.Description, DueDate: next.DueDate,
			}); err != nil {
				return err
			}
			return recordGoal(ctx, q, events.WorkGoalUpdated, "updated", org.ID, user, g, map[string]any{"changed_fields": changed})
		})
		if err != nil {
			return model.Goal{}, err
		}
	}
	out, err := s.Get(ctx, org, user, id)
	return out.Goal, err
}

// Delete removes a goal and the goals below it. A goal with project goals the
// caller cannot see below it is not deleted over their heads.
func (s *Goals) Delete(ctx context.Context, org orgctx.Scope, user int64, id uuid.UUID) error {
	t, r, err := s.managed(ctx, org, user, id)
	if err != nil {
		return err
	}
	for below := []int64{r.WorkGoal.ID}; len(below) > 0; below = below[1:] {
		g := t.byID[below[0]].WorkGoal
		ok, err := s.canManage(ctx, org, user, t, g.DepartmentID, g.ProjectID)
		if err != nil {
			return err
		}
		if !ok {
			return model.ErrForbidden
		}
		below = append(below, t.children[g.ID]...)
	}
	return s.write(ctx, org.ID, func(q *db.Queries) error {
		if err := q.DeleteWorkGoal(ctx, db.DeleteWorkGoalParams{OrganizationID: org.ID, ID: r.WorkGoal.ID}); err != nil {
			return err
		}
		return recordGoal(ctx, q, events.WorkGoalDeleted, "deleted", org.ID, user, r.WorkGoal, map[string]any{})
	})
}

// link adds or removes one link and records it when something changed.
func (s *Goals) link(ctx context.Context, org orgctx.Scope, user int64, g db.WorkGoal, field string, fn func(q *db.Queries) (int64, error)) error {
	return s.write(ctx, org.ID, func(q *db.Queries) error {
		n, err := fn(q)
		if err != nil || n == 0 {
			return err
		}
		return recordGoal(ctx, q, events.WorkGoalUpdated, "updated", org.ID, user, g, map[string]any{"changed_fields": []string{field}})
	})
}

// SetTask links a task to a goal, or unlinks it. The caller manages the goal
// and sees the task's project; a project goal takes its own project only.
func (s *Goals) SetTask(ctx context.Context, org orgctx.Scope, user int64, goal, task uuid.UUID, linked bool) error {
	_, r, err := s.managed(ctx, org, user, goal)
	if err != nil {
		return err
	}
	g := r.WorkGoal
	cur, err := s.tasks.load(ctx, org.ID, user, task, authz.CanView)
	if err != nil {
		return err
	}
	if linked && g.ProjectID.Valid && g.ProjectID.Int64 != cur.ProjectID {
		return invalid("task_uuid", "scope", "a project goal takes tasks of its project")
	}
	return s.link(ctx, org, user, g, "tasks", func(q *db.Queries) (int64, error) {
		if linked {
			return q.AddWorkGoalTask(ctx, db.AddWorkGoalTaskParams{OrganizationID: org.ID, GoalID: g.ID, TaskID: cur.ID})
		}
		return q.RemoveWorkGoalTask(ctx, db.RemoveWorkGoalTaskParams{OrganizationID: org.ID, GoalID: g.ID, TaskID: cur.ID})
	})
}

// SetMilestone is SetTask for a milestone.
func (s *Goals) SetMilestone(ctx context.Context, org orgctx.Scope, user int64, goal, milestone uuid.UUID, linked bool) error {
	_, r, err := s.managed(ctx, org, user, goal)
	if err != nil {
		return err
	}
	g := r.WorkGoal
	m, err := getMilestone(ctx, s.q(), org.ID, milestone)
	if err != nil {
		return err
	}
	if err := s.tasks.projects.allow(ctx, org.ID, user, m.ProjectID, authz.CanView); err != nil {
		if errors.Is(err, model.ErrProjectNotFound) {
			return model.ErrMilestoneNotFound
		}
		return err
	}
	if linked && g.ProjectID.Valid && g.ProjectID.Int64 != m.ProjectID {
		return invalid("milestone_uuid", "scope", "a project goal takes milestones of its project")
	}
	return s.link(ctx, org, user, g, "milestones", func(q *db.Queries) (int64, error) {
		if linked {
			return q.AddWorkGoalMilestone(ctx, db.AddWorkGoalMilestoneParams{OrganizationID: org.ID, GoalID: g.ID, MilestoneID: m.ID})
		}
		return q.RemoveWorkGoalMilestone(ctx, db.RemoveWorkGoalMilestoneParams{OrganizationID: org.ID, GoalID: g.ID, MilestoneID: m.ID})
	})
}

// recordGoal writes the event and the audit record. Name and description are
// free text and stay out of both.
func recordGoal(ctx context.Context, q *db.Queries, event, action string, org, user int64, g db.WorkGoal, payload map[string]any) error {
	ev, err := events.NewDomain(event, org, events.WorkPayload{EntityUUID: g.Uuid})
	if err != nil {
		return err
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_goal", &g.ID, &g.Uuid).WithActor(user)); err != nil {
		return err
	}
	return audit.Append(ctx, q, org, audit.Entry{
		Actor: audit.User(user), Action: model.GoalResource + "." + action, Resource: model.GoalResource,
		ResourceUUID: g.Uuid, Payload: payload,
	})
}

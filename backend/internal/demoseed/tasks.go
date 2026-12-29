package demoseed

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	automation "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/automation/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
)

type demoTask struct {
	project, title, status, priority string
	// parent is the title of an earlier task of the project.
	parent   string
	assignee string
	labels   []string
	// due is in days from now; 0 is no date.
	due int
}

// demoTasks use the statuses of their project: the mobile app has its own.
var demoTasks = []demoTask{
	{project: "MP", title: "Fatura listesinde tarih filtresi", status: "Devam ediyor", priority: "Yüksek", assignee: "burak.sahin", labels: []string{"Müşteri isteği"}, due: 5},
	{project: "MP", title: "Talep ekranını sadeleştir", status: "Yapılacak", priority: "Normal", assignee: "elif.kara", labels: []string{"Tasarım", "İyileştirme"}, due: 12},
	{project: "MP", title: "Yeni talep formunun taslağı", parent: "Talep ekranını sadeleştir", status: "İncelemede", priority: "Normal", assignee: "burak.sahin", labels: []string{"Tasarım"}, due: 6},
	{project: "MP", title: "PDF indirme bazı faturalarda hata veriyor", status: "Yapılacak", priority: "Acil", assignee: "selin.arslan", labels: []string{"Hata"}, due: 1},
	{project: "MP", title: "Portal giriş metinleri", status: "Bitti", priority: "Düşük", assignee: "elif.kara"},
	{project: "MU", title: "Bildirimlere dokununca doğru ekran açılsın", status: "Test ediliyor", priority: "Yüksek", assignee: "burak.sahin", labels: []string{"Hata"}, due: 3},
	{project: "MU", title: "3.0 sürümü", status: "Devam ediyor", priority: "Yüksek", assignee: "mert.demir", due: 20},
	{project: "MU", title: "Karanlık tema", parent: "3.0 sürümü", status: "Devam ediyor", priority: "Normal", assignee: "deniz.yildiz", labels: []string{"Tasarım"}, due: 10},
	{project: "MU", title: "Tema seçimini ayarlara ekle", parent: "Karanlık tema", status: "Yapılacak", priority: "Normal", assignee: "deniz.yildiz", due: 9},
	{project: "MU", title: "Mağaza görsellerini yenile", parent: "3.0 sürümü", status: "Mağaza onayında", priority: "Düşük", labels: []string{"Tasarım"}},
	{project: "EF", title: "E-fatura entegratörünü seç", status: "Yapılacak", priority: "Normal", assignee: "emre.koc", due: 15},
}

// demoMilestones link demoTasks by title (TMS-33); due is in days from now.
var demoMilestones = []struct {
	project, name, description string
	due                        int
	tasks                      []string
}{
	{project: "MP", name: "Yeni talep ekranı", description: "Talep ekranı ve formu yayına hazır.", due: 14,
		tasks: []string{"Talep ekranını sadeleştir", "Yeni talep formunun taslağı", "Portal giriş metinleri"}},
	{project: "MU", name: "3.0 yayını", due: 21, tasks: []string{"3.0 sürümü", "Karanlık tema", "Mağaza görsellerini yenile"}},
}

// demoGoals are an organization goal and one project goal below it (TMS-34).
const (
	demoOrganizationGoal = "Müşteri memnuniyetini artır"
	demoProjectGoal      = "Portal talep akışını iyileştir"
)

// demoAutomations are rules of a project or, without one, of the department
// (TMS-28). They act with the rights of the first manager of the project.
var demoAutomations = []struct {
	project    string
	department bool
	name       string
	trigger    string
	conditions automation.Condition
	assignee   string
	actions    []automation.Action
}{
	{project: "MP", name: "Hataları Selin'e ata", trigger: model.TriggerLabelAdded, assignee: "selin.arslan",
		conditions: automation.Condition{Field: "added_labels", Operator: "contains", Value: "Hata"}},
	{project: "MP", department: true, name: "Hatanın önceliği yüksek olur", trigger: model.TriggerLabelAdded,
		conditions: automation.Condition{Field: "added_labels", Operator: "contains", Value: "Hata"},
		actions:    []automation.Action{{Type: model.ActionSetPriority, Value: "Yüksek"}}},
}

// demoTaskViews are saved views (TMS-26); without an owner they are shared.
var demoTaskViews = []struct {
	project, name, owner string
	labels               []string
	filters              model.TaskViewFilters
}{
	{project: "MP", name: "Hatalar", labels: []string{"Hata"}, filters: model.TaskViewFilters{Sort: "priority"}},
	{project: "MP", name: "Bana atananlar", owner: "elif.kara", filters: model.TaskViewFilters{Assignee: []string{model.AssigneeMe}, Sort: "due_date"}},
}

// demoDependencies are titles of demoTasks: the first blocks the second.
var demoDependencies = [][2]string{
	{"Yeni talep formunun taslağı", "Talep ekranını sadeleştir"},
	{"Tema seçimini ayarlara ekle", "Mağaza görsellerini yenile"},
}

// demoComments are on demoTasks, oldest first. mentions are written as @names.
var demoComments = []struct {
	task, author, body string
	mentions           []string
	// before is the text it had before it was edited.
	before string
}{
	{task: "PDF indirme bazı faturalarda hata veriyor", author: "elif.kara", body: "@Selin Arslan bugün iki müşteri daha yazdı, bakabilir misin?", mentions: []string{"selin.arslan"}},
	{task: "PDF indirme bazı faturalarda hata veriyor", author: "selin.arslan", body: "Hata yalnız **2025 öncesi** faturalarda çıkıyor.", before: "Hata eski faturalarda çıkıyor."},
	{task: "Yeni talep formunun taslağı", author: "burak.sahin", body: "Taslak hazır, incelemeye aldım."},
}

// demoDispatches give a task to a department that does not see its project
// (TMS-61).
var demoDispatches = []struct{ task, department string }{
	{"Mağaza görsellerini yenile", "Finans"},
}

// seedTasks adds the tasks of the work management module and what belongs to
// them (TMS-22 to TMS-24). The creator is the first manager of the project.
func (s *seeder) seedTasks(ctx context.Context) error {
	rows, codes, record := map[string]db.WorkTask{}, map[string]string{}, []audit.Entry{}
	labelUUIDs := map[string]uuid.UUID{}
	for _, t := range demoTasks {
		project := s.projects[t.project]
		sets, err := s.q.WorkConfigSets(ctx, db.WorkConfigSetsParams{OrganizationID: s.org.ID, DepartmentID: i8(project.OwnerDepartmentID), ProjectID: i8(project.ID)})
		if err != nil {
			return err
		}
		setIDs := make([]int64, 0, len(sets))
		for _, set := range sets {
			setIDs = append(setIDs, set.ID)
		}
		items, err := s.q.WorkConfigItems(ctx, db.WorkConfigItemsParams{OrganizationID: s.org.ID, SetIds: setIDs})
		if err != nil {
			return err
		}
		item := func(kind, name string) (int64, error) {
			i := slices.IndexFunc(items, func(it db.WorkConfigItem) bool { return it.Kind == kind && it.Name == name })
			if i < 0 {
				return 0, fmt.Errorf("task %q: no %s %q", t.title, kind, name)
			}
			return items[i].ID, nil
		}
		status, err := item(model.ConfigStatus, t.status)
		if err != nil {
			return err
		}
		priority, err := item(model.ConfigPriority, t.priority)
		if err != nil {
			return err
		}
		labels := []int64{}
		for _, name := range t.labels {
			id, err := item(model.ConfigLabel, name)
			if err != nil {
				return err
			}
			labels = append(labels, id)
			labelUUIDs[name] = items[slices.IndexFunc(items, func(it db.WorkConfigItem) bool { return it.ID == id })].Uuid
		}
		due := pgtype.Date{}
		if t.due != 0 {
			due = pgtype.Date{Time: time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, t.due), Valid: true}
		}
		row, err := s.q.CreateWorkTask(ctx, db.CreateWorkTaskParams{
			OrganizationID: s.org.ID, ProjectID: project.ID, ParentID: i8(rows[t.parent].ID), Title: t.title, StatusID: status, PriorityID: priority,
			AssigneeUserID: i8(s.users[t.assignee].ID), DueDate: due, CreatedBy: project.CreatedBy,
		})
		if err != nil {
			return err
		}
		rows[t.title], codes[t.title] = row, fmt.Sprintf("%s-%d", project.Key, row.Number)
		if err := s.q.SetWorkTaskLabels(ctx, db.SetWorkTaskLabelsParams{OrganizationID: s.org.ID, TaskID: row.ID, LabelIds: labels}); err != nil {
			return err
		}
		record = append(record, audit.Entry{
			Actor: audit.User(project.CreatedBy.Int64), Action: model.TaskResource + ".created", Resource: model.TaskResource,
			ResourceUUID: row.Uuid, Payload: map[string]any{"code": codes[t.title]},
		})
	}
	s.tasks = rows
	var goalMilestone int64
	for _, m := range demoMilestones {
		project := s.projects[m.project]
		row, err := s.q.CreateWorkMilestone(ctx, db.CreateWorkMilestoneParams{
			OrganizationID: s.org.ID, ProjectID: project.ID, Name: m.name, Description: m.description,
			DueDate:   pgtype.Date{Time: time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, m.due), Valid: true},
			CreatedBy: project.CreatedBy,
		})
		if err != nil {
			return err
		}
		for _, title := range m.tasks {
			if err := s.q.SetWorkTaskMilestone(ctx, db.SetWorkTaskMilestoneParams{OrganizationID: s.org.ID, ID: rows[title].ID, MilestoneID: i8(row.ID)}); err != nil {
				return err
			}
		}
		if m.project == "MP" {
			goalMilestone = row.ID
		}
		record = append(record, audit.Entry{
			Actor: audit.User(project.CreatedBy.Int64), Action: model.MilestoneResource + ".created", Resource: model.MilestoneResource,
			ResourceUUID: row.Uuid, Payload: map[string]any{},
		})
	}
	portal := s.projects["MP"]
	top, err := s.q.CreateWorkGoal(ctx, db.CreateWorkGoalParams{
		OrganizationID: s.org.ID, Name: demoOrganizationGoal, CreatedBy: portal.CreatedBy,
	})
	if err != nil {
		return err
	}
	below, err := s.q.CreateWorkGoal(ctx, db.CreateWorkGoalParams{
		OrganizationID: s.org.ID, ParentID: i8(top.ID), ProjectID: i8(portal.ID), Name: demoProjectGoal, CreatedBy: portal.CreatedBy,
	})
	if err != nil {
		return err
	}
	if _, err := s.q.AddWorkGoalMilestone(ctx, db.AddWorkGoalMilestoneParams{OrganizationID: s.org.ID, GoalID: below.ID, MilestoneID: goalMilestone}); err != nil {
		return err
	}
	for _, goal := range []db.WorkGoal{top, below} {
		record = append(record, audit.Entry{
			Actor: audit.User(portal.CreatedBy.Int64), Action: model.GoalResource + ".created", Resource: model.GoalResource,
			ResourceUUID: goal.Uuid, Payload: map[string]any{},
		})
	}
	for _, a := range demoAutomations {
		project, actions := s.projects[a.project], a.actions
		if a.assignee != "" {
			actions = append(actions, automation.Action{Type: model.ActionAssign, TargetUUID: s.users[a.assignee].Uuid})
		}
		conditions, err := json.Marshal(a.conditions)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(actions)
		if err != nil {
			return err
		}
		in := db.CreateWorkAutomationParams{
			OrganizationID: s.org.ID, CreatedBy: project.CreatedBy.Int64, Name: a.name, TriggerEvent: a.trigger, Conditions: conditions, Actions: raw, Enabled: true,
		}
		scope := "project"
		if a.department {
			scope, in.WorkDepartmentID = "department", i8(project.OwnerDepartmentID)
		} else {
			in.WorkProjectID = i8(project.ID)
		}
		row, err := s.q.CreateWorkAutomation(ctx, in)
		if err != nil {
			return err
		}
		record = append(record, audit.Entry{
			Actor: audit.User(project.CreatedBy.Int64), Action: model.AutomationResource + ".created", Resource: model.AutomationResource,
			ResourceUUID: row.Uuid, Payload: map[string]any{"scope": scope},
		})
	}
	for _, v := range demoTaskViews {
		filters := v.filters
		for _, name := range v.labels {
			filters.Label = append(filters.Label, labelUUIDs[name])
		}
		raw, err := json.Marshal(filters)
		if err != nil {
			return err
		}
		project := s.projects[v.project]
		row, err := s.q.CreateWorkTaskView(ctx, db.CreateWorkTaskViewParams{
			OrganizationID: s.org.ID, ProjectID: project.ID, OwnerUserID: i8(s.users[v.owner].ID), Name: v.name, Filters: raw,
		})
		if err != nil {
			return err
		}
		if v.owner == "" {
			record = append(record, audit.Entry{
				Actor: audit.User(project.CreatedBy.Int64), Action: model.Resource + ".task_view_created", Resource: model.Resource,
				ResourceUUID: project.Uuid, Payload: map[string]any{"view_uuid": row.Uuid},
			})
		}
	}
	for _, d := range demoDependencies {
		blocker, blocked := rows[d[0]], rows[d[1]]
		if _, err := s.q.AddWorkTaskDependency(ctx, db.AddWorkTaskDependencyParams{OrganizationID: s.org.ID, ProjectID: blocked.ProjectID, BlockedID: blocked.ID, BlockerID: blocker.ID}); err != nil {
			return err
		}
		record = append(record, audit.Entry{
			Actor: audit.User(blocked.CreatedBy.Int64), Action: model.TaskResource + ".dependency_added", Resource: model.TaskResource,
			ResourceUUID: blocked.Uuid, Payload: map[string]any{"blocker": codes[d[0]], "blocked": codes[d[1]]},
		})
	}
	for _, d := range demoDispatches {
		task, department := rows[d.task], s.departments[d.department]
		if _, err := s.q.DispatchWorkTask(ctx, db.DispatchWorkTaskParams{OrganizationID: s.org.ID, TaskID: task.ID, DepartmentID: department.ID, DispatchedBy: task.CreatedBy}); err != nil {
			return err
		}
		record = append(record, audit.Entry{
			Actor: audit.User(task.CreatedBy.Int64), Action: model.TaskResource + ".dispatched", Resource: model.TaskResource,
			ResourceUUID: task.Uuid, Payload: map[string]any{"code": codes[d.task], "department_uuid": department.Uuid},
		})
	}
	for _, c := range demoComments {
		task, author := rows[c.task], s.users[c.author]
		body := c.body
		if c.before != "" {
			body = c.before
		}
		row, err := s.q.CreateWorkComment(ctx, db.CreateWorkCommentParams{OrganizationID: s.org.ID, TaskID: task.ID, AuthorUserID: i8(author.ID), Body: body})
		if err != nil {
			return err
		}
		entry := audit.Entry{
			Actor: audit.User(author.ID), Action: model.TaskResource + ".comment_added", Resource: model.TaskResource,
			ResourceUUID: task.Uuid, Payload: map[string]any{"code": codes[c.task], "comment_uuid": row.Uuid},
		}
		record = append(record, entry)
		if c.before != "" {
			if err := s.q.EditWorkComment(ctx, db.EditWorkCommentParams{OrganizationID: s.org.ID, ID: row.ID, Body: c.body}); err != nil {
				return err
			}
			entry.Action = model.TaskResource + ".comment_edited"
			record = append(record, entry)
		}
		people := []int64{}
		for _, name := range c.mentions {
			people = append(people, s.users[name].ID)
		}
		if err := s.q.SetWorkCommentMentions(ctx, db.SetWorkCommentMentionsParams{OrganizationID: s.org.ID, CommentID: row.ID, UserIds: people}); err != nil {
			return err
		}
	}
	return audit.Append(ctx, s.q, s.org.ID, record...)
}

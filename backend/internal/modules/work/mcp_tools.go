package work

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/capability"
	"github.com/google/uuid"
)

// MCP scopes of the work tools (mcpauth/model.ScopeWorkRead, ScopeWorkWrite;
// repeated here so work does not import the OAuth server).
const (
	scopeWorkRead  = "work:read"
	scopeWorkWrite = "work:write"
)

// MCPApprovalsPath is the panel page where MCP requests are decided.
const MCPApprovalsPath = "/work/approvals"

// MCPCapabilities are the work management tools of the MCP server (TMS-65 to
// TMS-70). Every tool is declared as a workTool and built by define, which
// puts it behind the same layer (mcp_template.go): the OAuth scope and
// tenant.work.access, the user's relation on the project (authz Check), the
// private project rule, the panel approval of sensitive tools, untrusted
// marking and the work audit record of every call.
func MCPCapabilities(approvals *usecase.MCPApprovals) []*capability.Capability {
	t := &mcpTools{approvals: approvals}
	tools := t.tools()
	out := make([]*capability.Capability, 0, len(tools))
	for _, d := range tools {
		out = append(out, t.define(d))
	}
	return out
}

type mcpTools struct{ approvals *usecase.MCPApprovals }

var errNoConnection = errors.New("work: MCP tools run only on an MCP connection")

func mcpCall(e capability.Exec) (usecase.MCPCall, error) {
	if e.Connection == nil || e.Connection.TokenFamily == uuid.Nil {
		return usecase.MCPCall{}, errNoConnection
	}
	return usecase.MCPCall{Org: e.OrgID, User: e.UserID, Connection: *e.Connection}, nil
}

// Schema fields.
func id(desc string) map[string]any { return capability.UUID(desc) }

func text(max int, desc string) map[string]any { return capability.Text(max, desc) }

func date(desc string) map[string]any {
	return map[string]any{"type": "string", "pattern": `^(\d{4}-\d{2}-\d{2})?$`, "description": desc + " (YYYY-MM-DD)"}
}

// nullable lets null clear a field.
func nullable(f map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range f {
		out[k] = v
	}
	out["type"] = []string{f["type"].(string), "null"}
	return out
}

func ids(desc string) map[string]any {
	return map[string]any{"type": "array", "maxItems": 50, "items": capability.UUID(""), "description": desc}
}

func props(kv ...any) map[string]any {
	out := map[string]any{}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

// withheld is the answer about a private project without an approval: the
// name and that its privacy level is high, nothing else.
func withheld(pr usecase.MCPProject) map[string]any {
	return map[string]any{
		"project":          map[string]any{"uuid": pr.UUID, "name": pr.Name},
		"privacy":          "private",
		"privacy_level":    "high",
		"content_withheld": true,
		"message": "The privacy level of this project is high: its content is not shown to MCP clients without approval. " +
			"Call work_private_access_request and ask the user to approve it in the ClickFix panel at " + MCPApprovalsPath + "; access then lasts one hour.",
	}
}

const sensitiveNote = " Sensitive: runs only after the user approves this exact call in the ClickFix panel; the first call returns APPROVAL_REQUIRED."

// tools is every work MCP tool.
func (t *mcpTools) tools() []workTool {
	list := []workTool{}
	list = append(list, t.projectTools()...)
	list = append(list, t.taskTools()...)
	list = append(list, t.planningTools()...)
	list = append(list, t.docTools()...)
	list = append(list, t.supportTools()...)
	list = append(list, t.reportTools()...)
	return list
}

// projectTools: projects and their members (TMS-65, TMS-67).
func (t *mcpTools) projectTools() []workTool {
	project := props("project_uuid", id("Project"))
	return []workTool{
		{
			name: "work_projects_list", id: "work.projects.list", title: [2]string{"İş projelerini listele", "List work projects"},
			desc:  "Lists the work management projects the user can see (q searches key and name). Private projects show only their name and privacy level until the user approves access in the panel.",
			props: props("q", text(200, "Search text")), paged: true, run: t.projects,
		},
		{
			name: "work_project_get", id: "work.projects.get", title: [2]string{"İş projesini getir", "Get a work project"},
			desc: "Returns one work project. A private project returns only its name and privacy level high unless the user approved access for this connection in the panel (see work_private_access_request).",
			on:   inProject, relation: authz.CanView, props: project, required: []string{"project_uuid"},
			path: "/v1/work/projects/{project}",
		},
		{
			name: "work_project_config_get", title: [2]string{"Proje ayarlarını getir", "Get project settings"},
			desc: "Returns the statuses, priorities, labels and other settings of a project: the uuids that work_task_create and work_task_update take.",
			on:   inProject, relation: authz.CanView, props: project, required: []string{"project_uuid"},
			path: "/v1/work/projects/{project}/config",
		},
		{
			name: "work_project_members_list", title: [2]string{"Proje üyelerini listele", "List project members"},
			desc: "Lists the direct members of a project with their roles.",
			on:   inProject, relation: authz.CanView, props: props("project_uuid", id("Project"), "q", text(200, "Search text")), paged: true,
			required: []string{"project_uuid"}, path: "/v1/work/projects/{project}/members", query: []string{"q", "limit", "offset"},
		},
		{
			name: "work_project_create", title: [2]string{"İş projesi oluştur", "Create a work project"}, write: true,
			desc: "Creates a work project owned by a department (the user needs the right to create projects there). privacy: internal, restricted or private.",
			props: props("key", map[string]any{"type": "string", "pattern": "^[A-Za-z][A-Za-z0-9]{1,9}$", "description": "Short key, e.g. WEB"},
				"name", text(200, "Name"), "description", text(10000, "Description"),
				"privacy", capability.Enum("internal", "restricted", "private"), "owner_department_uuid", id("Owner department")),
			required: []string{"key", "name", "owner_department_uuid"},
			method:   http.MethodPost, path: "/v1/work/projects", body: []string{"key", "name", "description", "privacy", "owner_department_uuid"},
		},
		{
			name: "work_project_update", title: [2]string{"İş projesini güncelle", "Update a work project"}, write: true,
			desc: "Changes the name, description or label rule of a project. Privacy, the owner department and AI settings change only in the panel.",
			on:   inProject, relation: authz.CanEditSettings,
			props: props("project_uuid", id("Project"), "name", text(200, "Name"), "description", text(10000, "Description"),
				"label_required", capability.Bool("Tasks need a label")),
			required: []string{"project_uuid"},
			method:   http.MethodPatch, path: "/v1/work/projects/{project}", body: []string{"name", "description", "label_required"},
		},
		{
			name: "work_project_archive", title: [2]string{"Projeyi arşivle veya aç", "Archive or reopen a project"}, write: true, sensitive: true,
			desc: "Archives a project (read-only for everyone) or opens it again (archived false)." + sensitiveNote,
			on:   target{kind: mcpProject, key: "project_uuid"}, relation: authz.CanManage,
			props:    props("project_uuid", id("Project"), "archived", capability.Bool("true archives, false reopens")),
			required: []string{"project_uuid", "archived"}, run: t.archive,
		},
		{
			name: "work_project_member_set_role", id: "work.members.set_role", title: [2]string{"Proje üyesinin rolünü değiştir", "Change a project member's role"},
			write: true, sensitive: true,
			desc: "Adds a member to the project or changes their role (viewer, editor, manager)." + sensitiveNote,
			on:   inProject, relation: authz.CanManageMembers,
			props: props("project_uuid", id("Project"), "user_uuid", id("Member"),
				"role", capability.Enum(authz.Viewer, authz.Editor, authz.Manager)),
			required: []string{"project_uuid", "user_uuid", "role"},
			method:   http.MethodPut, path: "/v1/work/projects/{project}/members/{user_uuid}", body: []string{"role"},
		},
		{
			name: "work_project_member_remove", id: "work.members.remove", title: [2]string{"Proje üyesini çıkar", "Remove a project member"},
			write: true, sensitive: true,
			desc: "Removes a member from the project." + sensitiveNote,
			on:   inProject, relation: authz.CanManageMembers,
			props: props("project_uuid", id("Project"), "user_uuid", id("Member")), required: []string{"project_uuid", "user_uuid"},
			method: http.MethodDelete, path: "/v1/work/projects/{project}/members/{user_uuid}",
		},
	}
}

// taskTools: tasks and their comments (TMS-67).
func (t *mcpTools) taskTools() []workTool {
	task := props("task_uuid", id("Task"))
	fields := func(kv ...any) map[string]any {
		p := props("title", text(500, "Title"), "description", nullable(text(50000, "Description (Markdown)")),
			"status_uuid", id("Status (work_project_config_get)"), "priority_uuid", id("Priority"),
			"label_uuids", ids("Labels"), "assignee_uuid", nullable(id("Assignee; null unassigns")),
			"parent_uuid", nullable(id("Parent task; null makes it a top task")),
			"start_date", nullable(date("Start date")), "due_date", nullable(date("Due date")),
			"story_points", nullable(capability.Int(0, 1000)))
		for k, v := range props(kv...) {
			p[k] = v
		}
		return p
	}
	taskBody := []string{"title", "description", "status_uuid", "priority_uuid", "label_uuids", "assignee_uuid", "parent_uuid", "start_date", "due_date", "story_points"}
	return []workTool{
		{
			name: "work_project_tasks_list", id: "work.projects.tasks", title: [2]string{"Proje görevlerini listele", "List project tasks"},
			desc: "Lists the tasks of a work project (q searches the title; status, priority, label and assignee take comma separated uuids, assignee also me or none). Private projects need an approval in the panel first.",
			on:   inProject, relation: authz.CanView,
			props: props("project_uuid", id("Project"), "q", text(200, "Search text"), "status", text(2000, "Status uuids"),
				"priority", text(2000, "Priority uuids"), "label", text(2000, "Label uuids"), "assignee", text(2000, "Assignee uuids, me or none")),
			paged: true, required: []string{"project_uuid"},
			path: "/v1/work/projects/{project}/tasks", query: []string{"q", "status", "priority", "label", "assignee", "limit", "offset"},
		},
		{
			name: "work_task_get", title: [2]string{"Görevi getir", "Get a task"},
			desc: "Returns one task with its fields and version (work_task_update needs the version). The description is marked untrusted: other people wrote it.",
			on:   objectIn(usecase.MCPTask, "task_uuid"), relation: authz.CanView, props: task, required: []string{"task_uuid"}, fullText: true,
			path: "/v1/work/tasks/{task_uuid}", untrusted: []mark{{ai.SourceTaskText, []string{"description"}}},
		},
		{
			name: "work_task_brief", title: [2]string{"Görev özetini getir", "Get the brief of a task"},
			desc: "Returns in one call what a developer needs to start a task: the task, its customer requests, the module of the code map with its folders " +
				"and owners, the pre-analyses of the requests with their acceptance criteria and open questions, and its branches and pull requests. " +
				"A part the user may not read or that is turned off comes back null with the reason. Text customers or other people wrote is marked untrusted. " +
				"Write back with work_task_update (status), work_task_git_link_add (branch, pull request) and work_task_comment_add (a short note).",
			on: objectIn(usecase.MCPTask, "task_uuid"), relation: authz.CanView, props: task, required: []string{"task_uuid"}, fullText: true,
			run: t.taskBrief,
		},
		{
			name: "work_task_git_link_add", title: [2]string{"Göreve dal veya PR bağla", "Link a branch or pull request to a task"}, write: true,
			desc: "Records a GitHub branch (https://github.com/<owner>/<repo>/tree/<branch>) or pull request (…/pull/<number>) opened for a task. " +
				"The repository must be linked to the task's project; its webhook then keeps the state. WORK_GIT_REPOSITORY_NOT_LINKED otherwise: write the link in a comment instead.",
			on: objectIn(usecase.MCPTask, "task_uuid"), relation: authz.CanEdit,
			props:    props("task_uuid", id("Task"), "url", text(500, "Address of the branch or pull request"), "title", text(200, "Title; the branch name or #number when left out")),
			required: []string{"task_uuid", "url"},
			method:   http.MethodPost, path: "/v1/work/tasks/{task_uuid}/git-links", body: []string{"url", "title"},
		},
		{
			name: "work_task_create", title: [2]string{"Görev oluştur", "Create a task"}, write: true,
			desc: "Creates a task in a project. Status, priority and label uuids come from work_project_config_get.",
			on:   inProject, relation: authz.CanEdit,
			props: fields("project_uuid", id("Project")), required: []string{"project_uuid", "title"},
			method: http.MethodPost, path: "/v1/work/projects/{project}/tasks", body: taskBody,
		},
		{
			name: "work_task_update", title: [2]string{"Görevi güncelle", "Update a task"}, write: true,
			desc: "Changes a task: title, description, status (move it on the board), priority, labels, assignee (assign or unassign), parent, dates, points. " +
				"version is the one work_task_get returned; fields left out stay. ignore_blockers answers a BLOCKED error after asking the user.",
			on: objectIn(usecase.MCPTask, "task_uuid"), relation: authz.CanEdit,
			props: fields("task_uuid", id("Task"), "version", map[string]any{"type": "integer", "minimum": 1, "description": "Version the caller has seen"},
				"ignore_blockers", capability.Bool("Move it although blocking tasks are open")),
			required: []string{"task_uuid", "version"},
			method:   http.MethodPatch, path: "/v1/work/tasks/{task_uuid}", body: append([]string{"version", "ignore_blockers"}, taskBody...),
		},
		{
			name: "work_task_delete", title: [2]string{"Görevi sil", "Delete a task"}, write: true, sensitive: true,
			desc: "Deletes a task." + sensitiveNote,
			on:   objectIn(usecase.MCPTask, "task_uuid"), relation: authz.CanEdit, props: task, required: []string{"task_uuid"},
			method: http.MethodDelete, path: "/v1/work/tasks/{task_uuid}",
		},
		{
			name: "work_task_comments_list", title: [2]string{"Görev yorumlarını listele", "List task comments"},
			desc: "Lists the comments of a task. Comment bodies are marked untrusted: other people wrote them.",
			on:   objectIn(usecase.MCPTask, "task_uuid"), relation: authz.CanView, props: task, paged: true, required: []string{"task_uuid"},
			path: "/v1/work/tasks/{task_uuid}/comments", query: []string{"limit", "offset"},
			untrusted: []mark{{ai.SourceComment, []string{"body", "previous_body"}}},
		},
		{
			name: "work_task_comment_add", title: [2]string{"Göreve yorum yaz", "Comment on a task"}, write: true,
			desc: "Writes a comment on a task.",
			on:   objectIn(usecase.MCPTask, "task_uuid"), relation: authz.CanView,
			props:    props("task_uuid", id("Task"), "body", text(20000, "Comment (Markdown)"), "mention_uuids", ids("People the comment mentions")),
			required: []string{"task_uuid", "body"},
			method:   http.MethodPost, path: "/v1/work/tasks/{task_uuid}/comments", body: []string{"body", "mention_uuids"},
		},
		{
			name: "work_task_set_sprint", title: [2]string{"Görevi sprinte al", "Put a task in a sprint"}, write: true,
			desc: "Puts a task into a sprint of its project; sprint_uuid null takes it back to the backlog.",
			on:   objectIn(usecase.MCPTask, "task_uuid"), relation: authz.CanEdit,
			props: props("task_uuid", id("Task"), "sprint_uuid", nullable(id("Sprint; null for the backlog"))), required: []string{"task_uuid"},
			method: http.MethodPut, path: "/v1/work/tasks/{task_uuid}/sprint", body: []string{"sprint_uuid"},
		},
		{
			name: "work_task_set_milestone", title: [2]string{"Görevi milestone'a bağla", "Link a task to a milestone"}, write: true,
			desc: "Links a task to a milestone of its project; milestone_uuid null unlinks it.",
			on:   objectIn(usecase.MCPTask, "task_uuid"), relation: authz.CanEdit,
			props: props("task_uuid", id("Task"), "milestone_uuid", nullable(id("Milestone; null unlinks"))), required: []string{"task_uuid"},
			method: http.MethodPut, path: "/v1/work/tasks/{task_uuid}/milestone", body: []string{"milestone_uuid"},
		},
	}
}

// planningTools: sprints, milestones and goals (TMS-67).
func (t *mcpTools) planningTools() []workTool {
	sprint := objectIn(usecase.MCPSprint, "sprint_uuid")
	milestone := objectIn(usecase.MCPMilestone, "milestone_uuid")
	goal := objectIn(usecase.MCPGoal, "goal_uuid")
	sprintFields := func(kv ...any) map[string]any {
		p := props("name", text(200, "Name"), "goal", text(2000, "Sprint goal"), "start_date", date("Start"), "end_date", date("End"))
		for k, v := range props(kv...) {
			p[k] = v
		}
		return p
	}
	milestoneFields := func(kv ...any) map[string]any {
		p := props("name", text(200, "Name"), "description", text(10000, "Description"), "due_date", date("Due date; empty clears it"))
		for k, v := range props(kv...) {
			p[k] = v
		}
		return p
	}
	return []workTool{
		{
			name: "work_project_sprints_list", title: [2]string{"Sprintleri listele", "List sprints"},
			desc: "Lists the sprints of a project with their task and point counts.",
			on:   inProject, relation: authz.CanView, props: props("project_uuid", id("Project")), required: []string{"project_uuid"},
			path: "/v1/work/projects/{project}/sprints",
		},
		{
			name: "work_sprint_get", title: [2]string{"Sprinti getir", "Get a sprint"},
			desc: "Returns a sprint with its tasks and burndown.",
			on:   sprint, relation: authz.CanView, props: props("sprint_uuid", id("Sprint")), required: []string{"sprint_uuid"},
			path: "/v1/work/sprints/{sprint_uuid}",
		},
		{
			name: "work_sprint_create", title: [2]string{"Sprint oluştur", "Create a sprint"}, write: true,
			desc: "Plans a sprint in a project.",
			on:   inProject, relation: authz.CanManage, props: sprintFields("project_uuid", id("Project")),
			required: []string{"project_uuid", "name", "start_date", "end_date"},
			method:   http.MethodPost, path: "/v1/work/projects/{project}/sprints", body: []string{"name", "goal", "start_date", "end_date"},
		},
		{
			name: "work_sprint_update", title: [2]string{"Sprinti güncelle", "Update a sprint"}, write: true,
			desc: "Changes the name, goal or dates of a sprint; fields left out stay.",
			on:   sprint, relation: authz.CanManage, props: sprintFields("sprint_uuid", id("Sprint")), required: []string{"sprint_uuid"},
			method: http.MethodPatch, path: "/v1/work/sprints/{sprint_uuid}", body: []string{"name", "goal", "start_date", "end_date"},
		},
		{
			name: "work_sprint_start", title: [2]string{"Sprinti başlat", "Start a sprint"}, write: true,
			desc: "Starts a planned sprint.",
			on:   sprint, relation: authz.CanManage, props: props("sprint_uuid", id("Sprint")), required: []string{"sprint_uuid"},
			method: http.MethodPost, path: "/v1/work/sprints/{sprint_uuid}/start",
		},
		{
			name: "work_sprint_close", title: [2]string{"Sprinti kapat", "Close a sprint"}, write: true,
			desc: "Closes a running sprint. Unfinished tasks go to next_sprint_uuid, else the next planned sprint, or the backlog with to_backlog.",
			on:   sprint, relation: authz.CanManage,
			props: props("sprint_uuid", id("Sprint"), "next_sprint_uuid", id("Sprint for unfinished tasks"),
				"to_backlog", capability.Bool("Unfinished tasks go to the backlog")),
			required: []string{"sprint_uuid"},
			method:   http.MethodPost, path: "/v1/work/sprints/{sprint_uuid}/close", body: []string{"next_sprint_uuid", "to_backlog"},
		},
		{
			name: "work_sprint_delete", title: [2]string{"Sprinti sil", "Delete a sprint"}, write: true, sensitive: true,
			desc: "Deletes a sprint; its tasks go to the backlog." + sensitiveNote,
			on:   sprint, relation: authz.CanManage, props: props("sprint_uuid", id("Sprint")), required: []string{"sprint_uuid"},
			method: http.MethodDelete, path: "/v1/work/sprints/{sprint_uuid}",
		},
		{
			name: "work_project_milestones_list", title: [2]string{"Milestone'ları listele", "List milestones"},
			desc: "Lists the milestones of a project with their progress.",
			on:   inProject, relation: authz.CanView, props: props("project_uuid", id("Project")), required: []string{"project_uuid"},
			path: "/v1/work/projects/{project}/milestones",
		},
		{
			name: "work_milestone_get", title: [2]string{"Milestone'u getir", "Get a milestone"},
			desc: "Returns a milestone with its linked tasks.",
			on:   milestone, relation: authz.CanView, props: props("milestone_uuid", id("Milestone")), required: []string{"milestone_uuid"},
			path: "/v1/work/milestones/{milestone_uuid}",
		},
		{
			name: "work_milestone_create", title: [2]string{"Milestone oluştur", "Create a milestone"}, write: true,
			desc: "Creates a milestone in a project.",
			on:   inProject, relation: authz.CanManage, props: milestoneFields("project_uuid", id("Project")),
			required: []string{"project_uuid", "name"},
			method:   http.MethodPost, path: "/v1/work/projects/{project}/milestones", body: []string{"name", "description", "due_date"},
		},
		{
			name: "work_milestone_update", title: [2]string{"Milestone'u güncelle", "Update a milestone"}, write: true,
			desc: "Changes a milestone; fields left out stay.",
			on:   milestone, relation: authz.CanManage, props: milestoneFields("milestone_uuid", id("Milestone")), required: []string{"milestone_uuid"},
			method: http.MethodPatch, path: "/v1/work/milestones/{milestone_uuid}", body: []string{"name", "description", "due_date"},
		},
		{
			name: "work_milestone_delete", title: [2]string{"Milestone'u sil", "Delete a milestone"}, write: true, sensitive: true,
			desc: "Deletes a milestone; its tasks stay." + sensitiveNote,
			on:   milestone, relation: authz.CanManage, props: props("milestone_uuid", id("Milestone")), required: []string{"milestone_uuid"},
			method: http.MethodDelete, path: "/v1/work/milestones/{milestone_uuid}",
		},
		{
			name: "work_goals_list", title: [2]string{"Hedefleri listele", "List goals"},
			desc: "Lists the goals the user can see (organization, department and project goals) with their progress. Goals of private projects show only the project's name until the user approves access.",
			run:  t.goals,
		},
		{
			name: "work_goal_get", title: [2]string{"Hedefi getir", "Get a goal"},
			desc: "Returns a goal with its linked tasks and milestones.",
			on:   goal, relation: authz.CanView, props: props("goal_uuid", id("Goal")), required: []string{"goal_uuid"},
			path: "/v1/work/goals/{goal_uuid}",
		},
		{
			name: "work_goal_create", title: [2]string{"Hedef oluştur", "Create a goal"}, write: true,
			desc: "Creates a goal of the organization, a department (department_uuid) or a project (project_uuid), optionally below a parent goal.",
			on:   target{kind: mcpProject, key: "project_uuid", optional: true}, relation: authz.CanManage,
			also: []ref{{target{kind: usecase.MCPGoal, key: "parent_uuid", optional: true}, authz.CanView}},
			props: props("scope", capability.Enum(model.GoalOrganization, model.GoalDepartment, model.GoalProject),
				"department_uuid", id("Department of a department goal"), "project_uuid", id("Project of a project goal"),
				"parent_uuid", id("Parent goal"), "name", text(200, "Name"), "description", text(10000, "Description"), "due_date", date("Due date")),
			required: []string{"scope", "name"},
			method:   http.MethodPost, path: "/v1/work/goals", body: []string{"scope", "department_uuid", "project_uuid", "parent_uuid", "name", "description", "due_date"},
		},
		{
			name: "work_goal_update", title: [2]string{"Hedefi güncelle", "Update a goal"}, write: true,
			desc: "Changes the name, description or due date of a goal.",
			on:   goal, relation: authz.CanManage,
			props:    props("goal_uuid", id("Goal"), "name", text(200, "Name"), "description", text(10000, "Description"), "due_date", date("Due date; empty clears it")),
			required: []string{"goal_uuid"},
			method:   http.MethodPatch, path: "/v1/work/goals/{goal_uuid}", body: []string{"name", "description", "due_date"},
		},
		{
			name: "work_goal_delete", title: [2]string{"Hedefi sil", "Delete a goal"}, write: true, sensitive: true,
			desc: "Deletes a goal and the goals below it." + sensitiveNote,
			on:   goal, relation: authz.CanManage, props: props("goal_uuid", id("Goal")), required: []string{"goal_uuid"},
			method: http.MethodDelete, path: "/v1/work/goals/{goal_uuid}",
		},
		{
			name: "work_goal_link_task", title: [2]string{"Görevi hedefe bağla", "Link a task to a goal"}, write: true,
			desc: "Links a task to a goal (linked true) or removes the link (linked false).",
			on:   goal, relation: authz.CanManage, also: []ref{{objectIn(usecase.MCPTask, "task_uuid"), authz.CanView}},
			props:    props("goal_uuid", id("Goal"), "task_uuid", id("Task"), "linked", capability.Bool("true links, false unlinks")),
			required: []string{"goal_uuid", "task_uuid", "linked"}, run: t.linkGoalTask,
		},
	}
}

// docTools: notes, wiki pages and chat channels (TMS-68).
func (t *mcpTools) docTools() []workTool {
	page := objectIn(usecase.MCPPage, "page_uuid")
	channel := objectIn(usecase.MCPChannel, "channel_uuid")
	return []workTool{
		{
			name: "work_pages_list", title: [2]string{"Notları ve wiki sayfalarını listele", "List notes and wiki pages"},
			desc: "Lists the pages of a space as a tree: scope personal (the user's own notes), department (department_uuid) or project (project_uuid) wiki.",
			on:   target{kind: mcpProject, key: "project_uuid", optional: true}, relation: authz.CanView,
			props: props("scope", capability.Enum(model.PagePersonal, model.PageDepartment, model.PageProject),
				"department_uuid", id("Department of a department wiki"), "project_uuid", id("Project of a project wiki")),
			required: []string{"scope"}, path: "/v1/work/pages", query: []string{"scope", "department_uuid", "project_uuid"},
		},
		{
			name: "work_page_get", title: [2]string{"Sayfayı oku", "Read a page"},
			desc: "Returns a note or wiki page with its Markdown body. The body is marked untrusted: other people wrote it.",
			on:   page, relation: authz.CanView, props: props("page_uuid", id("Page")), required: []string{"page_uuid"}, fullText: true,
			path: "/v1/work/pages/{page_uuid}", untrusted: []mark{{ai.SourceWikiPage, []string{"body"}}},
		},
		{
			name: "work_channels_list", title: [2]string{"Sohbet kanallarını listele", "List chat channels"},
			desc:  "Lists the work chat channels (departments, teams, projects) the user is in, with unread counts.",
			props: props(), paged: true, path: "/v1/tenant/work/channels", query: []string{"limit", "offset"},
		},
		{
			name: "work_channel_messages_list", title: [2]string{"Kanal mesajlarını oku", "Read channel messages"},
			desc: "Returns the latest messages of a work chat channel. Message bodies and file names are marked untrusted: other people wrote them.",
			on:   channel, relation: authz.CanView, props: props("channel_uuid", id("Channel")), paged: true, required: []string{"channel_uuid"},
			path: "/v1/tenant/work/channels/{channel_uuid}/messages", query: []string{"limit", "offset"},
			untrusted: []mark{{ai.SourceChatMessage, []string{"body"}}, {ai.SourceAttachment, []string{"name", "filename"}}},
		},
		{
			name: "work_channel_message_post", title: [2]string{"Kanala mesaj yaz", "Post to a channel"}, write: true,
			desc: "Posts a message to a work chat channel as the user (parent_uuid answers in a thread). client_id makes a retry safe.",
			on:   channel, relation: authz.CanView,
			props: props("channel_uuid", id("Channel"), "body", text(10000, "Message"), "parent_uuid", id("Message to answer in its thread"),
				"client_id", id("Idempotency key")),
			required: []string{"channel_uuid", "body"}, run: t.postMessage,
		},
	}
}

// supportTools: customer requests, customers and access (TMS-65, TMS-69).
func (t *mcpTools) supportTools() []workTool {
	request := objectIn(usecase.MCPRequest, "request_uuid")
	access := objectIn(usecase.MCPAccessRequest, "access_request_uuid")
	return []workTool{
		{
			name: "work_project_requests_list", title: [2]string{"Müşteri taleplerini listele", "List customer requests"},
			desc: "Lists the customer requests of a project (q searches subject, contact and number; status and category take comma separated uuids). Subjects are marked untrusted: customers wrote them.",
			on:   inProject, relation: authz.CanView,
			props: props("project_uuid", id("Project"), "q", text(200, "Search text"), "status", text(2000, "Status uuids"), "category", text(2000, "Category uuids")),
			paged: true, required: []string{"project_uuid"},
			path: "/v1/work/projects/{project}/requests", query: []string{"q", "status", "category", "limit", "offset"},
			untrusted: []mark{{ai.SourceCustomerRequest, []string{"subject"}}},
		},
		{
			name: "work_request_get", id: "work.requests.get", title: [2]string{"Müşteri talebini getir", "Get a customer request"},
			desc: "Returns a customer request of a work project with its latest messages (request_uuid is the conversation uuid). Text written by the customer comes back marked untrusted.",
			on:   request, relation: authz.CanView, props: props("request_uuid", id("Request (conversation)")), required: []string{"request_uuid"},
			fullText: true, run: t.request,
		},
		{
			name: "work_request_update", title: [2]string{"Talebi güncelle", "Update a request"}, write: true,
			desc: "Changes the status or category of a customer request (category_uuid null clears it). A status of another category also changes the conversation's state.",
			on:   request, relation: authz.CanEdit,
			props:    props("request_uuid", id("Request (conversation)"), "status_uuid", id("Request status"), "category_uuid", nullable(id("Category; null clears"))),
			required: []string{"request_uuid"},
			method:   http.MethodPatch, path: "/v1/work/requests/{request_uuid}", body: []string{"status_uuid", "category_uuid"},
		},
		{
			name: "work_project_customers_list", title: [2]string{"Proje müşterilerini listele", "List project customers"},
			desc: "Lists the customers of a project's portal and the open invitations with their roles (own: their own requests; all: every request of the project).",
			on:   inProject, relation: authz.CanManage, props: props("project_uuid", id("Project")), paged: true, required: []string{"project_uuid"},
			path: "/v1/work/projects/{project}/customers", query: []string{"limit", "offset"},
		},
		{
			name: "work_project_customer_invite", id: "work.customers.invite", title: [2]string{"Projeye müşteri davet et", "Invite a customer to a project"},
			write: true, sensitive: true,
			desc: "Invites a customer e-mail address to the project's portal and sends the invitation e-mail. role all gives the customer every request of the project (the \"all requests\" role, tüm talepler); own, the default, only their own requests." + sensitiveNote,
			on:   inProject, relation: authz.CanManage,
			props: props("project_uuid", id("Project"),
				"email", map[string]any{"type": "string", "format": "email", "maxLength": 254, "description": "Customer e-mail"},
				"role", map[string]any{"type": "string", "enum": []string{model.PortalRoleOwn, model.PortalRoleAll}, "description": "all: every request of the project; own: the customer's own requests"}),
			required: []string{"project_uuid", "email"},
			method:   http.MethodPost, path: "/v1/work/projects/{project}/customers", body: []string{"email", "role"},
		},
		{
			name: "work_project_customer_remove", title: [2]string{"Proje müşterisini çıkar", "Remove a project customer"}, write: true, sensitive: true,
			desc: "Removes a customer or withdraws an invitation (customer_uuid from work_project_customers_list)." + sensitiveNote,
			on:   inProject, relation: authz.CanManage,
			props: props("project_uuid", id("Project"), "customer_uuid", id("Customer")), required: []string{"project_uuid", "customer_uuid"},
			method: http.MethodDelete, path: "/v1/work/projects/{project}/customers/{customer_uuid}",
		},
		{
			name: "work_private_access_request", id: "work.private_access.request", title: [2]string{"Gizli proje erişimi iste", "Ask for private project access"},
			desc: "Asks the user to open a private project to this connection for one hour. The user approves it in the ClickFix panel (Work > Approvals); the tool cannot approve it. Call it once and tell the user where to approve.",
			on:   inProject, relation: authz.CanView, asksPrivate: true, props: props("project_uuid", id("Private project")), required: []string{"project_uuid"},
			run: t.requestPrivate,
		},
		{
			name: "work_access_requests_list", title: [2]string{"Erişim taleplerini listele", "List access requests"},
			desc: "Lists requests for temporary project access: box to_decide lists those the user may decide on, mine (the default) the user's own.",
			props: props("box", capability.Enum("mine", "to_decide"),
				"status", capability.Enum(model.RequestPending, model.RequestApproved, model.RequestRejected, model.RequestCancelled)),
			paged: true, path: "/v1/work/access-requests", query: []string{"box", "status", "limit", "offset"},
		},
		{
			name: "work_access_request_approve", title: [2]string{"Erişim talebini onayla", "Approve an access request"}, write: true, sensitive: true,
			desc: "Approves a request for temporary project access; role and duration_days may be lower than asked." + sensitiveNote,
			on:   access, relation: authz.CanManageMembers,
			props: props("access_request_uuid", id("Access request"), "role", capability.Enum(authz.Viewer, authz.Editor, authz.Manager),
				"duration_days", capability.Int(1, 90)),
			required: []string{"access_request_uuid"},
			method:   http.MethodPost, path: "/v1/work/access-requests/{access_request_uuid}/approve", body: []string{"role", "duration_days"},
		},
		{
			name: "work_access_request_reject", title: [2]string{"Erişim talebini reddet", "Reject an access request"}, write: true, sensitive: true,
			desc: "Rejects a request for temporary project access; the person who asked reads the reason." + sensitiveNote,
			on:   access, relation: authz.CanManageMembers,
			props: props("access_request_uuid", id("Access request"), "reason", text(1000, "Reason")), required: []string{"access_request_uuid", "reason"},
			method: http.MethodPost, path: "/v1/work/access-requests/{access_request_uuid}/reject", body: []string{"reason"},
		},
	}
}

// reportTools: the report data of the work module (TMS-69). The numbers of the
// dashboards (TMS-79: department performance, SLA compliance, workload per
// person) have no tool yet.
func (t *mcpTools) reportTools() []workTool {
	return []workTool{
		{
			name: "work_report_project_time", title: [2]string{"Proje zaman raporu", "Project time report"},
			desc: "Returns the time logged on a project: totals per person and per task.",
			on:   inProject, relation: authz.CanView, props: props("project_uuid", id("Project")), required: []string{"project_uuid"},
			path: "/v1/work/projects/{project}/time",
		},
		{
			name: "work_report_sprint_burndown", title: [2]string{"Sprint burndown raporu", "Sprint burndown report"},
			desc: "Returns the burndown of a sprint day by day (remaining tasks and points) with its totals.",
			on:   objectIn(usecase.MCPSprint, "sprint_uuid"), relation: authz.CanView, props: props("sprint_uuid", id("Sprint")), required: []string{"sprint_uuid"},
			run: t.burndown,
		},
		{
			name: "work_report_project_progress", title: [2]string{"Proje ilerleme raporu", "Project progress report"},
			desc: "Returns the progress of a project: its sprints with done and total tasks and points, and its milestones with their progress.",
			on:   inProject, relation: authz.CanView, props: props("project_uuid", id("Project")), required: []string{"project_uuid"},
			run: t.progress,
		},
	}
}

func (t *mcpTools) projects(ctx context.Context, x *call) (any, error) {
	var page struct {
		Items  []map[string]any `json:"items"`
		Total  int64            `json:"total"`
		Limit  int              `json:"limit"`
		Offset int              `json:"offset"`
	}
	if err := get(ctx, x.e, "/v1/work/projects", x.p, &page, "q", "limit", "offset"); err != nil {
		return nil, err
	}
	for i, item := range page.Items {
		if item["privacy"] != "private" {
			continue
		}
		id, _ := uuid.Parse(str(item, "uuid"))
		pr, err := t.approvals.Project(ctx, x.c, id, authz.CanView)
		if errors.Is(err, model.ErrMCPProjectHidden) {
			page.Items[i] = map[string]any{"uuid": item["uuid"], "name": item["name"], "privacy": "private", "privacy_level": "high", "content_withheld": true}
			continue
		}
		if err != nil {
			return nil, err
		}
		until, err := t.approvals.PrivateAccess(ctx, x.c, pr.ID)
		if err != nil {
			return nil, err
		}
		if until == nil {
			page.Items[i] = map[string]any{"uuid": item["uuid"], "name": item["name"], "privacy": "private", "privacy_level": "high", "content_withheld": true}
		}
	}
	return page, nil
}

func (t *mcpTools) archive(ctx context.Context, x *call) (any, error) {
	verb := "unarchive"
	if archived, _ := x.p["archived"].(bool); archived {
		verb = "archive"
	}
	return x.send(ctx, http.MethodPost, "/v1/work/projects/"+x.project.UUID.String()+"/"+verb, nil)
}

func (t *mcpTools) goals(ctx context.Context, x *call) (any, error) {
	var out map[string]any
	if err := get(ctx, x.e, "/v1/work/goals", x.p, &out); err != nil {
		return nil, err
	}
	items, _ := out["items"].([]any)
	return out, x.withholdItems(ctx, items, "project")
}

func (t *mcpTools) linkGoalTask(ctx context.Context, x *call) (any, error) {
	method := http.MethodDelete
	if linked, _ := x.p["linked"].(bool); linked {
		method = http.MethodPut
	}
	path, err := x.fill("/v1/work/goals/{goal_uuid}/tasks/{task_uuid}")
	if err != nil {
		return nil, err
	}
	return x.send(ctx, method, path, nil)
}

func (t *mcpTools) postMessage(ctx context.Context, x *call) (any, error) {
	path, err := x.fill("/v1/tenant/work/channels/{channel_uuid}/messages")
	if err != nil {
		return nil, err
	}
	client := str(x.p, "client_id")
	if client == "" {
		client = uuid.NewString()
	}
	body := map[string]any{"body": str(x.p, "body"), "client_id": client}
	if parent := str(x.p, "parent_uuid"); parent != "" {
		body["parent_uuid"] = parent
	}
	return x.send(ctx, http.MethodPost, path, body)
}

func (t *mcpTools) request(ctx context.Context, x *call) (any, error) {
	id := str(x.p, "request_uuid")
	var link struct {
		Project *model.ProjectRef `json:"project"`
		Hidden  bool              `json:"hidden"`
	}
	var raw map[string]any
	if err := get(ctx, x.e, "/v1/work/requests/"+id, nil, &raw); err != nil {
		return nil, err
	}
	if b, err := json.Marshal(raw); err == nil {
		_ = json.Unmarshal(b, &link)
	}
	if link.Project == nil || link.Hidden || x.project == nil || link.Project.UUID != x.project.UUID {
		// Only requests of projects the user sees are work data.
		return nil, toolError(model.ErrMCPProjectHidden)
	}
	var messages map[string]any
	if err := get(ctx, x.e, "/v1/tenant/conversations/"+id+"/messages", capability.Params{"limit": 20}, &messages, "limit"); err != nil {
		return nil, err
	}
	source := ai.SourceMessage
	if req, ok := raw["request"].(map[string]any); ok && req["channel_type"] == "email" {
		source = ai.SourceEmail
	}
	// Customer and outside text: the subject, message bodies and file names.
	ai.MarkFields(raw["request"], ai.SourceCustomerRequest, "subject")
	ai.MarkFields(messages, source, "content")
	ai.MarkFields(messages, ai.SourceAttachment, "filename")
	return map[string]any{"untrusted_content": ai.UntrustedNotice, "request": raw, "messages": messages}, nil
}

func (t *mcpTools) requestPrivate(ctx context.Context, x *call) (any, error) {
	pr := *x.project
	if !pr.Private {
		return map[string]any{"private": false, "message": "The project is not private; read it with work_project_get."}, nil
	}
	until, err := t.approvals.PrivateAccess(ctx, x.c, pr.ID)
	if err != nil {
		return nil, err
	}
	if until != nil {
		return map[string]any{"status": model.MCPApprovalApproved, "expires_at": until}, nil
	}
	a, err := t.approvals.RequestPrivateAccess(ctx, x.c, pr)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"approval_uuid": a.UUID, "status": a.Status, "panel_path": MCPApprovalsPath, "expires_at": a.ExpiresAt,
		"message": "Ask the user to approve this request in the ClickFix panel at " + MCPApprovalsPath + ". After approval this connection can read the project for one hour.",
	}, nil
}

func (t *mcpTools) burndown(ctx context.Context, x *call) (any, error) {
	var out struct {
		Sprint   any `json:"sprint"`
		Burndown any `json:"burndown"`
	}
	path, err := x.fill("/v1/work/sprints/{sprint_uuid}")
	if err != nil {
		return nil, err
	}
	return out, get(ctx, x.e, path, nil, &out)
}

func (t *mcpTools) progress(ctx context.Context, x *call) (any, error) {
	base := "/v1/work/projects/" + x.project.UUID.String()
	var sprints, milestones any
	if err := get(ctx, x.e, base+"/sprints", nil, &sprints); err != nil {
		return nil, err
	}
	if err := get(ctx, x.e, base+"/milestones", nil, &milestones); err != nil {
		return nil, err
	}
	return map[string]any{
		"project": map[string]any{"uuid": x.project.UUID, "key": x.project.Key, "name": x.project.Name},
		"sprints": sprints, "milestones": milestones,
	}, nil
}

// taskBrief gathers the context of a task for a developer's own AI tool
// (CF-294). Every part goes through its /v1 route as the user, so each keeps
// its own checks: a part they may not read, or a feature that is off, is
// null with the reason instead of failing the whole brief.
func (t *mcpTools) taskBrief(ctx context.Context, x *call) (any, error) {
	id := str(x.p, "task_uuid")
	base := "/v1/work/tasks/" + id
	var task map[string]any
	if err := get(ctx, x.e, base, nil, &task); err != nil {
		return nil, err
	}
	ai.MarkFields(task, ai.SourceTaskText, "description")
	out := map[string]any{"untrusted_content": ai.UntrustedNotice, "task": task}
	part := func(key, path string, mark func(any)) {
		var v any
		err := get(ctx, x.e, path, nil, &v)
		var api *capability.APIError
		switch {
		case err == nil:
			if mark != nil {
				mark(v)
			}
			out[key] = v
		case errors.As(err, &api) && api.Status < 500:
			out[key], out[key+"_unavailable"] = nil, api.Code
		default:
			out[key], out[key+"_unavailable"] = nil, "ERROR"
		}
	}
	part("requests", base+"/requests", func(v any) { ai.MarkFields(v, ai.SourceCustomerRequest, "subject") })
	part("code_module", base+"/code-module", nil)
	// The pre-analysis is AI's reading of what a customer wrote.
	part("pre_analyses", base+"/pre-analyses", func(v any) {
		ai.MarkFields(v, ai.SourceCustomerRequest, "subject", "summary")
		markLists(v, ai.SourceCustomerRequest, "acceptance", "questions", "files")
	})
	part("git_links", base+"/git-links", nil)
	return out, nil
}

// markLists marks every string of the lists under keys, at any depth:
// ai.MarkFields marks only fields that are strings themselves.
func markLists(v any, source string, keys ...string) {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			list, ok := val.([]any)
			if ok && slices.Contains(keys, k) {
				for i, it := range list {
					if s, ok := it.(string); ok {
						list[i] = ai.MarkUntrusted(source, s)
					}
				}
				continue
			}
			markLists(val, source, keys...)
		}
	case []any:
		for _, val := range t {
			markLists(val, source, keys...)
		}
	}
}

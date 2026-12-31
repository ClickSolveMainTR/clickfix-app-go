package usecase

import (
	"context"
	"math"
	"strings"
	"time"

	orgaudit "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/i18n"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ioengine"
	"github.com/google/uuid"
)

// MaxExportRows bounds an export of a list (TMS-80).
const MaxExportRows = MaxAuditExport

// Sections of a dashboard export; one file holds one of them.
const (
	SectionSummary  = "summary"
	SectionTrend    = "trend"
	SectionSLA      = "sla"
	SectionWorkload = "workload"
)

// ExportOptions is how the file is written.
type ExportOptions struct {
	Format ioengine.ExportFormat // csv or xlsx
	Locale i18n.Locale
}

// File is a finished export.
type File struct {
	Data []byte
	Name string
}

// exportColumn is a column of an export and the key of its heading.
type exportColumn struct {
	key  string
	kind ioengine.ColumnType
}

func text(key string) exportColumn   { return exportColumn{key, ioengine.ColumnTypeString} }
func number(key string) exportColumn { return exportColumn{key, ioengine.ColumnTypeNumber} }
func moment(key string) exportColumn { return exportColumn{key, ioengine.ColumnTypeDatetime} }

// exported is what a finished export leaves behind: the file and its record.
type exported struct {
	org, user int64
	// kind is projects, tasks, requests or reports.
	kind, name   string
	resourceUUID uuid.UUID
	// payload holds the filters; never what was searched for, which may name a
	// person.
	payload map[string]any
	total   int64
}

// write encodes the rows and puts the export on record. Without the record
// there is no file.
func (s *Projects) write(ctx context.Context, e exported, x ExportOptions, columns []exportColumn, rows []map[string]any) (File, error) {
	ds := ioengine.Dataset{Resource: "work." + e.kind, Rows: rows}
	for _, c := range columns {
		ds.Columns = append(ds.Columns, ioengine.Column{Key: c.key, LabelKey: "work.export." + c.key, Type: c.kind})
	}
	if x.Format == ioengine.ExportCSV { // a spreadsheet would run text that starts like a formula
		for _, row := range rows {
			for k, v := range row {
				if v, ok := v.(string); ok {
					row[k] = orgaudit.CSVSafe(v)
				}
			}
		}
	}
	data, err := ioengine.EncodeExport(x.Format, ds, string(x.Locale), nil, e.name)
	if err != nil {
		return File{}, err
	}
	e.payload["format"], e.payload["rows"], e.payload["total"] = x.Format, len(rows), e.total
	if err := audit.Append(ctx, s.q, e.org, audit.Entry{
		Actor: audit.User(e.user), Action: ds.Resource + ".exported", Resource: ds.Resource, ResourceUUID: e.resourceUUID, Payload: e.payload,
	}); err != nil {
		return File{}, err
	}
	return File{Data: data, Name: e.name + "-" + time.Now().UTC().Format("20060102") + "." + string(x.Format)}, nil
}

// filtered notes the filters that were set.
func filtered(q string, lists map[string][]uuid.UUID) map[string]any {
	out := map[string]any{}
	if strings.TrimSpace(q) != "" {
		out["searched"] = true
	}
	for name, ids := range lists {
		if len(ids) > 0 {
			out[name] = ids
		}
	}
	return out
}

// Export writes the projects List returns.
func (s *Projects) Export(ctx context.Context, org, user int64, f model.ProjectFilter, x ExportOptions) (File, error) {
	f.Limit, f.Offset = MaxExportRows, 0
	items, total, err := s.List(ctx, org, user, f)
	if err != nil {
		return File{}, err
	}
	rows := make([]map[string]any, 0, len(items))
	for _, p := range items {
		row := map[string]any{
			"key": p.Key, "name": p.Name, "department": p.OwnerDepartment.Name, "privacy": label(x.Locale, "privacy", p.Privacy),
			"created_at": p.CreatedAt.UTC(), "updated_at": p.UpdatedAt.UTC(),
		}
		if p.ArchivedAt != nil {
			row["archived_at"] = p.ArchivedAt.UTC()
		}
		rows = append(rows, row)
	}
	payload := filtered(f.Q, nil)
	if f.Department != nil {
		payload["department_uuid"] = *f.Department
	}
	if f.Archived {
		payload["archived"] = true
	}
	return s.write(ctx, exported{org: org, user: user, kind: "projects", name: "work-projects", payload: payload, total: total}, x,
		[]exportColumn{text("key"), text("name"), text("department"), text("privacy"), moment("created_at"), moment("updated_at"), moment("archived_at")}, rows)
}

// Export writes the tasks of a project as List returns them.
func (s *Tasks) Export(ctx context.Context, org, user int64, project uuid.UUID, f model.TaskFilter, x ExportOptions) (File, error) {
	f.Limit, f.Offset = MaxExportRows, 0
	items, total, err := s.List(ctx, org, user, project, f)
	if err != nil {
		return File{}, err
	}
	rows := make([]map[string]any, 0, len(items))
	for _, t := range items {
		labels := make([]string, 0, len(t.Labels))
		for _, l := range t.Labels {
			labels = append(labels, l.Name)
		}
		row := map[string]any{
			"code": t.Code, "title": t.Title, "status": t.Status.Name, "priority": t.Priority.Name, "labels": strings.Join(labels, ", "),
			"subtasks": t.Subtasks, "open_blockers": t.OpenBlockers, "created_at": t.CreatedAt.UTC(), "updated_at": t.UpdatedAt.UTC(),
		}
		if t.Assignee != nil {
			row["assignee"] = fullName(t.Assignee)
		}
		if t.Parent != nil {
			row["parent"] = t.Parent.Code
		}
		if t.StartDate != nil {
			row["start_date"] = *t.StartDate
		}
		if t.DueDate != nil {
			row["due_date"] = *t.DueDate
		}
		if t.StoryPoints != nil {
			row["story_points"] = *t.StoryPoints
		}
		rows = append(rows, row)
	}
	payload := filtered(f.Q, map[string][]uuid.UUID{
		"status_uuids": f.Statuses, "priority_uuids": f.Priorities, "label_uuids": f.Labels, "assignee_uuids": f.Assignees,
	})
	if f.Unassigned {
		payload["unassigned"] = true
	}
	if f.Root {
		payload["root"] = true
	}
	if f.Parent != nil {
		payload["parent_uuid"] = *f.Parent
	}
	return s.projects.write(ctx, exported{org: org, user: user, kind: "tasks", name: "work-tasks", resourceUUID: project, payload: payload, total: total}, x,
		[]exportColumn{
			text("code"), text("title"), text("status"), text("priority"), text("assignee"), text("labels"), text("parent"),
			text("start_date"), text("due_date"), number("story_points"), number("subtasks"), number("open_blockers"),
			moment("created_at"), moment("updated_at"),
		}, rows)
}

// Export writes the requests of a project as List returns them.
func (s *Requests) Export(ctx context.Context, c Caller, project uuid.UUID, f model.RequestFilter, x ExportOptions) (File, error) {
	f.Limit, f.Offset = MaxExportRows, 0
	items, total, err := s.List(ctx, c, project, f)
	if err != nil {
		return File{}, err
	}
	rows := make([]map[string]any, 0, len(items))
	for _, r := range items {
		row := map[string]any{
			"number": r.Number, "subject": r.Subject, "contact": r.Contact.Name, "status": r.Status.Name,
			"priority": label(x.Locale, "priority", r.Priority), "channel": r.ChannelType,
			"tasks_total": r.Tasks.Total, "tasks_done": r.Tasks.Done, "created_at": r.CreatedAt.UTC(),
		}
		if r.Company != nil {
			row["company"] = r.Company.Name
		}
		if r.Category != nil {
			row["category"] = r.Category.Name
		}
		if r.Assignee != nil {
			row["assignee"] = fullName(r.Assignee)
		}
		if r.Department != nil {
			row["department"] = r.Department.Name
		}
		if r.LastMessageAt != nil {
			row["last_message_at"] = r.LastMessageAt.UTC()
		}
		rows = append(rows, row)
	}
	payload := filtered(f.Q, map[string][]uuid.UUID{"status_uuids": f.Statuses, "category_uuids": f.Categories})
	return s.projects.write(ctx, exported{org: c.Org.ID, user: c.User, kind: "requests", name: "work-requests", resourceUUID: project, payload: payload, total: total}, x,
		[]exportColumn{
			number("number"), text("subject"), text("contact"), text("company"), text("status"), text("category"), text("priority"), text("channel"),
			text("assignee"), text("department"), number("tasks_total"), number("tasks_done"), moment("created_at"), moment("last_message_at"),
		}, rows)
}

// ExportProject writes one section of the dashboard of a project.
func (s *Reports) ExportProject(ctx context.Context, org, user int64, id uuid.UUID, section string, days int, x ExportOptions) (File, error) {
	return s.export(ctx, org, user, id, "project", section, days, x,
		func() ([]model.ProjectReport, error) {
			p, err := s.Project(ctx, org, user, id)
			return []model.ProjectReport{p}, err
		},
		func() (model.Dashboard, error) { return s.ProjectDashboard(ctx, org, user, id, days) })
}

// ExportDepartment writes one section of the dashboard of a department.
func (s *Reports) ExportDepartment(ctx context.Context, org, user int64, id uuid.UUID, section string, days int, x ExportOptions) (File, error) {
	return s.export(ctx, org, user, id, "department", section, days, x,
		func() ([]model.ProjectReport, error) {
			d, err := s.Department(ctx, org, user, id)
			return d.Projects, err
		},
		func() (model.Dashboard, error) { return s.DepartmentDashboard(ctx, org, user, id, days) })
}

func (s *Reports) export(ctx context.Context, org, user int64, id uuid.UUID, scope, section string, days int, x ExportOptions,
	summary func() ([]model.ProjectReport, error), dashboard func() (model.Dashboard, error),
) (File, error) {
	var columns []exportColumn
	rows := []map[string]any{}
	payload := map[string]any{"scope": scope, "section": section}
	switch section {
	case SectionSummary:
		projects, err := summary()
		if err != nil {
			return File{}, err
		}
		columns = []exportColumn{text("key"), text("name"), number("tasks")}
		for _, c := range reportCategories {
			columns = append(columns, number(c))
		}
		columns = append(columns, number("points"), number("hours"), moment("refreshed_at"))
		for _, p := range projects {
			row := map[string]any{"key": p.Project.Key, "name": p.Project.Name, "tasks": p.Tasks}
			for _, c := range p.Categories {
				row[c.Category] = c.Tasks
			}
			if p.Points != nil {
				row["points"] = *p.Points
			}
			if p.Seconds != nil {
				row["hours"] = math.Round(float64(*p.Seconds)/36) / 100
			}
			if p.RefreshedAt != nil {
				row["refreshed_at"] = p.RefreshedAt.UTC()
			}
			rows = append(rows, row)
		}
	case SectionTrend, SectionSLA, SectionWorkload:
		d, err := dashboard()
		if err != nil {
			return File{}, err
		}
		payload["days"] = d.Days
		switch section {
		case SectionTrend:
			columns = []exportColumn{text("date"), number("open"), number("done")}
			for _, t := range d.Trend {
				rows = append(rows, map[string]any{"date": t.Date, "open": t.Open, "done": t.Done})
			}
		case SectionSLA:
			columns = []exportColumn{text("metric"), number("met"), number("breached"), number("percent")}
			for _, m := range []struct {
				name string
				c    model.SLACompliance
			}{{"first_response", d.SLA.FirstResponse}, {"resolution", d.SLA.Resolution}} {
				row := map[string]any{"metric": label(x.Locale, "metric", m.name), "met": m.c.Met, "breached": m.c.Breached}
				if m.c.Percent != nil {
					row["percent"] = *m.c.Percent
				}
				rows = append(rows, row)
			}
		case SectionWorkload:
			columns = []exportColumn{text("person"), number("open"), number("in_progress"), number("overdue"), number("points")}
			for _, w := range d.Workload {
				person := i18n.Translate(x.Locale, "work.export.unassigned")
				if w.User != nil {
					person = fullName(w.User)
				}
				rows = append(rows, map[string]any{"person": person, "open": w.Open, "in_progress": w.InProgress, "overdue": w.Overdue, "points": w.Points})
			}
		}
	default:
		return File{}, invalid("section", "invalid", "section must be summary, trend, sla or workload")
	}
	return s.projects.write(ctx, exported{org: org, user: user, kind: "reports", name: "work-report-" + section, resourceUUID: id, payload: payload, total: int64(len(rows))}, x, columns, rows)
}

// label translates a stored value; an unknown one stays as it is.
func label(locale i18n.Locale, group, value string) string {
	key := "work.export." + group + "." + value
	if out := i18n.Translate(locale, key); out != key {
		return out
	}
	return value
}

func fullName(u *model.UserRef) string { return strings.TrimSpace(u.Name + " " + u.Surname) }

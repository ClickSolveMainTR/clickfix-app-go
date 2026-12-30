package usecase

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// reportCategories are the status categories in the order of the workflow.
var reportCategories = []string{model.CategoryTodo, model.CategoryInProgress, model.CategoryInReview, model.CategoryDone, model.CategoryCancelled}

// Reports is the use case of reports (TMS-78). They are read from the daily
// rows the refresh writes, and only from projects the caller sees.
type Reports struct {
	projects *Projects
	now      func() time.Time
}

// NewReports builds the use case.
func NewReports(projects *Projects) *Reports { return &Reports{projects: projects, now: time.Now} }

// Refresh writes today's rows of every organization and returns how many.
func (s *Reports) Refresh(ctx context.Context) (int, error) {
	n, err := s.projects.q.RefreshWorkReports(ctx, db.RefreshWorkReportsParams{
		Day: pgtype.Date{Time: s.now().UTC(), Valid: true},
	})
	return int(n), err
}

// Project returns the report of a project the caller sees.
func (s *Reports) Project(ctx context.Context, org, user int64, id uuid.UUID) (model.ProjectReport, error) {
	p, err := s.projects.load(ctx, org, user, id, authz.CanView)
	if err != nil {
		return model.ProjectReport{}, err
	}
	out, err := s.read(ctx, org, []int64{p.ID}, pgtype.Int8{})
	if err != nil {
		return model.ProjectReport{}, err
	}
	if len(out) == 0 { // deleted meanwhile
		return model.ProjectReport{}, model.ErrProjectNotFound
	}
	return out[0], nil
}

// Department sums the projects a department owns, leaving out archived ones and
// those the caller does not see.
func (s *Reports) Department(ctx context.Context, org, user int64, id uuid.UUID) (model.DepartmentReport, error) {
	d, err := s.department(ctx, org, id)
	if err != nil {
		return model.DepartmentReport{}, err
	}
	visible, err := s.projects.check.ListObjects(ctx, org, authz.User(user), authz.CanView, authz.TypeProject)
	if err != nil {
		return model.DepartmentReport{}, err
	}
	projects, err := s.read(ctx, org, visible, int8Of(d.ID))
	if err != nil {
		return model.DepartmentReport{}, err
	}
	return model.DepartmentReport{UUID: d.Uuid, Name: d.Name, ReportTotals: sumReports(projects), Projects: projects}, nil
}

// department returns a department of the organization.
func (s *Reports) department(ctx context.Context, org int64, id uuid.UUID) (db.Department, error) {
	d, err := s.projects.q.GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		err = model.ErrReportDepartmentNotFound
	}
	return d, err
}

// read returns the reports of the projects, by key.
func (s *Reports) read(ctx context.Context, org int64, projects []int64, department pgtype.Int8) ([]model.ProjectReport, error) {
	rows, err := s.projects.q.ListWorkReportRows(ctx, db.ListWorkReportRowsParams{OrganizationID: org, ProjectIds: projects, DepartmentID: department})
	if err != nil {
		return nil, err
	}
	out := []model.ProjectReport{}
	var last int64
	for _, r := range rows {
		if r.ProjectID != last {
			last = r.ProjectID
			p := model.ProjectReport{
				Project: model.ProjectRef{UUID: r.ProjectUuid, Key: r.ProjectKey, Name: r.ProjectName},
				Measure: r.Measure,
			}
			p.ReportTotals = emptyReport(r.Measure == model.MeasureStoryPoints, r.Measure == model.MeasureTimeTracking)
			out = append(out, p)
		}
		if !r.Category.Valid { // no refresh yet
			continue
		}
		t := &out[len(out)-1].ReportTotals
		c := &t.Categories[slices.Index(reportCategories, r.Category.String)]
		c.Tasks, t.Tasks = r.Tasks.Int64, t.Tasks+r.Tasks.Int64
		addTo(c.Points, t.Points, r.Points.Int64)
		addTo(c.Seconds, t.Seconds, r.Seconds.Int64)
		t.RefreshedAt = oldest(t.RefreshedAt, &r.RefreshedAt.Time)
	}
	return out, nil
}

// emptyReport has zeros for what is measured and null for what is not.
func emptyReport(points, seconds bool) model.ReportTotals {
	measured := func(ok bool) *int64 {
		if !ok {
			return nil
		}
		return new(int64)
	}
	out := model.ReportTotals{Points: measured(points), Seconds: measured(seconds), Categories: []model.ReportCategory{}}
	for _, c := range reportCategories {
		out.Categories = append(out.Categories, model.ReportCategory{Category: c, Points: measured(points), Seconds: measured(seconds)})
	}
	return out
}

// sumReports adds up projects. Points come only from those that count points,
// time only from those that count time.
func sumReports(projects []model.ProjectReport) model.ReportTotals {
	has := func(measure string) bool {
		return slices.ContainsFunc(projects, func(p model.ProjectReport) bool { return p.Measure == measure })
	}
	out := emptyReport(has(model.MeasureStoryPoints), has(model.MeasureTimeTracking))
	value := func(v *int64) int64 {
		if v == nil {
			return 0
		}
		return *v
	}
	for _, p := range projects {
		out.Tasks += p.Tasks
		for i, c := range p.Categories {
			sum := &out.Categories[i]
			sum.Tasks += c.Tasks
			addTo(sum.Points, out.Points, value(c.Points))
			addTo(sum.Seconds, out.Seconds, value(c.Seconds))
		}
		out.RefreshedAt = oldest(out.RefreshedAt, p.RefreshedAt)
	}
	return out
}

// addTo adds n to a category and its total, when the measure counts there.
func addTo(category, total *int64, n int64) {
	if category == nil || n == 0 {
		return
	}
	*category += n
	*total += n
}

func oldest(a, b *time.Time) *time.Time {
	if a == nil || (b != nil && b.Before(*a)) {
		return b
	}
	return a
}

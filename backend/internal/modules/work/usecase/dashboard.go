package usecase

import (
	"context"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ProjectDashboard returns the dashboard of a project the caller sees (TMS-79).
func (s *Reports) ProjectDashboard(ctx context.Context, org, user int64, id uuid.UUID, days int) (model.Dashboard, error) {
	p, err := s.projects.load(ctx, org, user, id, authz.CanView)
	if err != nil {
		return model.Dashboard{}, err
	}
	return s.dashboard(ctx, org, user, []int64{p.ID}, authz.Object{Type: authz.TypeProject, ID: p.ID}, days)
}

// DepartmentDashboard returns the dashboard of the projects Department sums.
func (s *Reports) DepartmentDashboard(ctx context.Context, org, user int64, id uuid.UUID, days int) (model.Dashboard, error) {
	d, err := s.department(ctx, org, id)
	if err != nil {
		return model.Dashboard{}, err
	}
	visible, err := s.projects.check.ListObjects(ctx, org, authz.User(user), authz.CanView, authz.TypeProject)
	if err != nil {
		return model.Dashboard{}, err
	}
	rows, err := s.projects.q.ListWorkReportRows(ctx, db.ListWorkReportRowsParams{OrganizationID: org, ProjectIds: visible, DepartmentID: int8Of(d.ID)})
	if err != nil {
		return model.Dashboard{}, err
	}
	ids := []int64{}
	for _, r := range rows {
		ids = append(ids, r.ProjectID)
	}
	return s.dashboard(ctx, org, user, ids, authz.Object{Type: authz.TypeDepartment, ID: d.ID}, days)
}

// dashboard reads the numbers of the projects. Who does not manage the object
// gets only their own workload.
func (s *Reports) dashboard(ctx context.Context, org, user int64, projects []int64, object authz.Object, days int) (model.Dashboard, error) {
	if days != 7 && days != 30 && days != 90 {
		return model.Dashboard{}, invalid("days", "invalid", "days must be 7, 30 or 90")
	}
	out := model.Dashboard{Days: days, Trend: []model.TrendDay{}, Workload: []model.WorkloadRow{}, WorkloadScope: model.WorkloadOwn}
	manages, err := s.projects.check.Check(ctx, org, authz.User(user), authz.CanManage, object)
	if err != nil {
		return model.Dashboard{}, err
	}
	only := int8Of(user)
	if manages {
		out.WorkloadScope, only = model.WorkloadAll, pgtype.Int8{}
	}
	now := s.now().UTC()
	// The window is today and the days before it.
	since := now.Truncate(24*time.Hour).AddDate(0, 0, 1-days)

	trend, err := s.projects.q.ListWorkReportTrend(ctx, db.ListWorkReportTrendParams{OrganizationID: org, ProjectIds: projects, Since: pgtype.Date{Time: since, Valid: true}})
	if err != nil {
		return model.Dashboard{}, err
	}
	for _, r := range trend {
		out.Trend = append(out.Trend, model.TrendDay{Date: r.Day.Time.Format(time.DateOnly), Open: r.Open, Done: r.Done})
	}

	clocks, err := s.projects.q.ListWorkReportSLA(ctx, db.ListWorkReportSLAParams{OrganizationID: org, ProjectIds: projects, Since: pgtype.Timestamptz{Time: since, Valid: true}})
	if err != nil {
		return model.Dashboard{}, err
	}
	for _, r := range clocks {
		c := compliance(r.Met, r.Breached)
		if r.Metric == "first_response" {
			out.SLA.FirstResponse = c
		} else {
			out.SLA.Resolution = c
		}
	}

	work, err := s.projects.q.ListWorkReportWorkload(ctx, db.ListWorkReportWorkloadParams{OrganizationID: org, ProjectIds: projects, OnlyUser: only, Today: pgtype.Date{Time: now, Valid: true}})
	if err != nil {
		return model.Dashboard{}, err
	}
	for _, r := range work {
		row := model.WorkloadRow{Open: r.Open, InProgress: r.InProgress, Overdue: r.Overdue, Points: r.Points}
		if r.UserUuid.Valid {
			row.User = &model.UserRef{UUID: r.UserUuid.Bytes, Name: r.UserName.String, Surname: r.UserSurname.String}
		}
		out.Workload = append(out.Workload, row)
	}
	return out, nil
}

// compliance rounds the share met down, so that one breach never reads 100.
func compliance(met, breached int64) model.SLACompliance {
	out := model.SLACompliance{Met: met, Breached: breached}
	if total := met + breached; total > 0 {
		p := int(met * 100 / total)
		out.Percent = &p
	}
	return out
}

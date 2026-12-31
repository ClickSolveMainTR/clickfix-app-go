package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/access"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/safeconv"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const morningSummaryKind = "morning_summary"

// MemberScopes gives the current scope of a member, for a job that works for
// them (organizations.Service.ResolveMember).
type MemberScopes interface {
	ResolveMember(ctx context.Context, organizationID, userID int64) (orgctx.Scope, error)
}

// MorningSummaries is the morning summary (CF-296). An organization turns it
// on and sets its working day; on every working day at its start each person
// hears what came at night to the projects they work on (can_edit), the
// pre-analyses and pull requests of those requests and what waits for their
// approval. What a person sees is worked out with their own access, both when
// it is sent and when they open it.
type MorningSummaries struct {
	projects *Projects
	requests *AccessRequests
	members  MemberScopes
	module   *Service
	now      func() time.Time
}

// NewMorningSummaries builds the summaries; module is nil where the routes
// gate the module.
func NewMorningSummaries(projects *Projects, members MemberScopes, module *Service) *MorningSummaries {
	return &MorningSummaries{projects: projects, requests: NewAccessRequests(projects, nil), members: members, module: module, now: time.Now}
}

// SetClock replaces the clock in tests.
func (s *MorningSummaries) SetClock(now func() time.Time) { s.now = now }

func (s *MorningSummaries) q() *db.Queries { return s.projects.q }

// Settings are the organization's settings.
func (s *MorningSummaries) Settings(ctx context.Context, org orgctx.Scope) (model.MorningSummarySettings, error) {
	r, err := s.q().GetWorkMorningSummarySettings(ctx, org.ID)
	if err != nil {
		return model.MorningSummarySettings{}, err
	}
	return model.MorningSummarySettings{
		Enabled: r.Enabled, StartHour: int(r.StartHour), EndHour: int(r.EndHour), Timezone: r.Timezone, CanManage: org.Has(rbac.PermTenantWorkAdmin),
	}, nil
}

// SaveSettings changes them; it needs tenant.work.admin.
func (s *MorningSummaries) SaveSettings(ctx context.Context, org orgctx.Scope, user int64, in model.MorningSummarySettingsInput) (model.MorningSummarySettings, bool, error) {
	if !org.Has(rbac.PermTenantWorkAdmin) {
		return model.MorningSummarySettings{}, false, model.ErrForbidden
	}
	if in.Enabled == nil && in.StartHour == nil && in.EndHour == nil {
		return model.MorningSummarySettings{}, false, invalid("enabled", "required", "enabled, start_hour or end_hour is required")
	}
	var out model.MorningSummarySettings
	changed := false
	err := s.projects.withTx(ctx, func(q *db.Queries) error {
		if err := q.LockWorkConfig(ctx, org.ID); err != nil {
			return err
		}
		cur, err := q.GetWorkMorningSummarySettings(ctx, org.ID)
		if err != nil {
			return err
		}
		out = model.MorningSummarySettings{Enabled: cur.Enabled, StartHour: int(cur.StartHour), EndHour: int(cur.EndHour), Timezone: cur.Timezone, CanManage: true}
		next := out
		if in.Enabled != nil {
			next.Enabled = *in.Enabled
		}
		if in.StartHour != nil {
			next.StartHour = *in.StartHour
		}
		if in.EndHour != nil {
			next.EndHour = *in.EndHour
		}
		switch {
		case next.StartHour < 0 || next.StartHour > 23:
			return invalid("start_hour", "range", "start_hour is between 0 and 23")
		case next.EndHour < 1 || next.EndHour > 24:
			return invalid("end_hour", "range", "end_hour is between 1 and 24")
		case next.StartHour >= next.EndHour:
			return invalid("end_hour", "order", "end_hour comes after start_hour")
		}
		if next == out {
			return nil
		}
		changed = true
		r, err := q.SaveWorkMorningSummarySettings(ctx, db.SaveWorkMorningSummarySettingsParams{
			OrganizationID: org.ID, Enabled: next.Enabled, StartHour: safeconv.ToInt16(next.StartHour), EndHour: safeconv.ToInt16(next.EndHour), UpdatedBy: int8Of(user),
		})
		if err != nil {
			return err
		}
		out.Enabled, out.StartHour, out.EndHour = r.Enabled, int(r.StartHour), int(r.EndHour)
		ev, err := events.NewDomain(events.WorkConfigUpdated, org.ID, events.WorkPayload{EntityUUID: org.UUID, ChangedFields: []string{morningSummaryKind}})
		if err != nil {
			return err
		}
		if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity(authz.TypeOrganization, &org.ID, &org.UUID).WithActor(user)); err != nil {
			return err
		}
		return audit.Append(ctx, q, org.ID, MorningSummaryEntry(user, org.UUID, out))
	})
	return out, changed, err
}

// MorningSummaryEntry is the audit entry of changed settings.
func MorningSummaryEntry(user int64, org uuid.UUID, s model.MorningSummarySettings) audit.Entry {
	return audit.Entry{
		Actor: audit.User(user), Action: model.ConfigResource + ".updated", Resource: model.ConfigResource, ResourceUUID: org,
		Payload: map[string]any{"scope": authz.TypeOrganization, "kind": morningSummaryKind, "enabled": s.Enabled, "start_hour": s.StartHour, "end_hour": s.EndHour},
	}
}

// Latest is the latest summary as the caller may see it now.
func (s *MorningSummaries) Latest(ctx context.Context, c Caller) (model.MorningSummaryOf, error) {
	set, err := s.q().GetWorkMorningSummarySettings(ctx, c.Org.ID)
	if err != nil || !set.Enabled {
		return model.MorningSummaryOf{}, err
	}
	r, err := s.q().GetWorkMorningSummary(ctx, db.GetWorkMorningSummaryParams{OrganizationID: c.Org.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.MorningSummaryOf{Enabled: true}, nil
	}
	if err != nil {
		return model.MorningSummaryOf{}, err
	}
	m := model.MorningSummary{UUID: r.Uuid, Day: r.Day.Time.Format(time.DateOnly), WindowStart: r.WindowStart.Time, WindowEnd: r.WindowEnd.Time, Timezone: r.Timezone}
	if err := s.fill(ctx, c, &m); err != nil {
		return model.MorningSummaryOf{}, err
	}
	return model.MorningSummaryOf{Enabled: true, Summary: &m}, nil
}

// fill puts in the rows the caller may see: requests of the projects they
// edit that they also see in the inbox, and the access requests they decide.
func (s *MorningSummaries) fill(ctx context.Context, c Caller, m *model.MorningSummary) error {
	m.Requests = []model.MorningSummaryRequest{}
	if c.Org.Has(rbac.PermTenantConversationsRead) {
		projects, err := s.projects.check.ListObjects(ctx, c.Org.ID, authz.User(c.User), authz.CanEdit, authz.TypeProject)
		if err != nil {
			return err
		}
		if len(projects) > 0 {
			if err := s.requestsOf(ctx, c, projects, m); err != nil {
				return err
			}
		}
	}
	_, approvals, err := s.requests.List(ctx, c.Org.ID, c.User, model.AccessRequestFilter{ToDecide: true, Status: "pending", Limit: 1})
	if err != nil {
		return err
	}
	m.Counts.Approvals = int(approvals)
	return nil
}

func (s *MorningSummaries) requestsOf(ctx context.Context, c Caller, projects []int64, m *model.MorningSummary) error {
	v, err := access.For(ctx, s.q(), c.Org, c.User)
	if err != nil {
		return err
	}
	rows, err := s.q().ListWorkMorningRequests(ctx, db.ListWorkMorningRequestsParams{
		OrganizationID: c.Org.ID, ProjectIds: projects, WindowStart: ts(m.WindowStart), WindowEnd: ts(m.WindowEnd),
		SeeAll: v.All, ViewerID: c.User, ViewerTeamIds: v.Teams(),
	})
	if err != nil || len(rows) == 0 {
		return err
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.Uuid)
	}
	prs, err := s.q().ListWorkMorningPullRequests(ctx, db.ListWorkMorningPullRequestsParams{OrganizationID: c.Org.ID, RequestUuids: ids})
	if err != nil {
		return err
	}
	byRequest := map[uuid.UUID][]model.MorningSummaryPullRequest{}
	for _, p := range prs {
		byRequest[p.RequestUuid] = append(byRequest[p.RequestUuid], model.MorningSummaryPullRequest{Title: p.Title, URL: p.Url, State: p.State})
	}
	for _, r := range rows {
		row := model.MorningSummaryRequest{
			UUID: r.Uuid, Number: r.Number, Subject: r.Subject, CreatedAt: r.CreatedAt.Time,
			Project:      model.MorningSummaryProject{UUID: r.ProjectUuid, Name: r.ProjectName, Private: r.ProjectPrivacy == "private"},
			PullRequests: byRequest[r.Uuid],
		}
		if row.PullRequests == nil {
			row.PullRequests = []model.MorningSummaryPullRequest{}
		}
		m.Counts.PullRequests += len(row.PullRequests)
		attention := false
		if r.AnalysisStatus != "" {
			a := &model.MorningSummaryAnalysis{Status: r.AnalysisStatus, Reason: r.AnalysisReason, Questions: int(r.AnalysisQuestions), Acceptance: int(r.AnalysisAcceptance)}
			row.Analysis = a
			if a.Status == model.PreAnalysisReady {
				m.Counts.Ready++
			}
			if a.Status == model.PreAnalysisFailed || (a.Status == model.PreAnalysisReady && a.Questions > 0) {
				attention = true
			}
		}
		if r.NightStatus != "" {
			row.NightAgent = &model.MorningSummaryNightAgent{Status: r.NightStatus, Reason: r.NightReason, PullRequestURL: r.NightPullRequestUrl}
			if r.NightStatus == model.NightAgentFailed {
				attention = true
			}
		}
		if attention {
			m.Counts.Attention++
		}
		m.Requests = append(m.Requests, row)
	}
	m.Counts.Requests = len(m.Requests)
	return nil
}

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

// MorningWindow is the night before day in loc: from the end of the last
// working day (Monday to Friday) to the start of this one. ok is false on a
// weekend.
func MorningWindow(day time.Time, loc *time.Location, start, end int) (from, to time.Time, ok bool) {
	y, mo, d := day.In(loc).Date()
	today := time.Date(y, mo, d, 0, 0, 0, 0, loc)
	if wd := today.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return time.Time{}, time.Time{}, false
	}
	prev := today.AddDate(0, 0, -1)
	for prev.Weekday() == time.Saturday || prev.Weekday() == time.Sunday {
		prev = prev.AddDate(0, 0, -1)
	}
	from = time.Date(prev.Year(), prev.Month(), prev.Day(), end, 0, 0, 0, loc)
	to = time.Date(y, mo, d, start, 0, 0, 0, loc)
	return from, to, true
}

// Run is the job: it makes the summary of each organization whose working
// day has started and tells each person who has something in it. A day that
// is missed until its end is skipped: a summary at night helps nobody.
func (s *MorningSummaries) Run(ctx context.Context) (int, error) {
	orgs, err := s.q().ListWorkMorningSummaryOrganizations(ctx)
	if err != nil {
		return 0, err
	}
	sent := 0
	var errs []error
	for _, o := range orgs {
		n, err := s.runOrg(ctx, o)
		sent += n
		if err != nil {
			errs = append(errs, err)
		}
	}
	return sent, errors.Join(errs...)
}

func (s *MorningSummaries) runOrg(ctx context.Context, o db.ListWorkMorningSummaryOrganizationsRow) (int, error) {
	loc, err := time.LoadLocation(o.Timezone)
	if err != nil {
		loc = time.UTC
	}
	now := s.now().In(loc)
	from, to, ok := MorningWindow(now, loc, int(o.StartHour), int(o.EndHour))
	if !ok || now.Before(to) || now.Hour() >= int(o.EndHour) {
		return 0, nil
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if o.LastSentOn.Valid && !o.LastSentOn.Time.Before(day) {
		return 0, nil
	}
	if s.module != nil {
		if err := s.module.Gate(ctx, o.OrganizationID); errors.Is(err, entitlement.ErrDenied) {
			return 0, nil
		} else if err != nil {
			return 0, err
		}
	}
	sent := 0
	err = s.projects.withTx(ctx, func(q *db.Queries) error {
		cur, err := q.LockWorkMorningSummarySettings(ctx, o.OrganizationID)
		if err != nil {
			return err
		}
		if !cur.Enabled || (cur.LastSentOn.Valid && !cur.LastSentOn.Time.Before(day)) {
			return nil // turned off, or made by another worker meanwhile
		}
		date := pgtype.Date{Time: day, Valid: true}
		if err := q.MarkWorkMorningSummarySent(ctx, db.MarkWorkMorningSummarySentParams{OrganizationID: o.OrganizationID, Day: date}); err != nil {
			return err
		}
		created, err := q.CreateWorkMorningSummary(ctx, db.CreateWorkMorningSummaryParams{OrganizationID: o.OrganizationID, Day: date, WindowStart: ts(from), WindowEnd: ts(to)})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		people, err := q.ListWorkMembersWithAccess(ctx, o.OrganizationID)
		if err != nil {
			return err
		}
		for _, user := range people {
			scope, err := s.members.ResolveMember(ctx, o.OrganizationID, user)
			if err != nil {
				continue // left the organization meanwhile
			}
			m := model.MorningSummary{WindowStart: from, WindowEnd: to}
			if err := s.fill(ctx, Caller{Org: scope, User: user}, &m); err != nil {
				return err
			}
			if m.Counts.Requests == 0 && m.Counts.Approvals == 0 {
				continue // nothing for them: no summary
			}
			ev, err := events.NewDomain(events.WorkMorningSummaryReady, o.OrganizationID, events.WorkMorningSummaryPayload{
				SummaryUUID: created.Uuid, UserID: user, Day: day.Format(time.DateOnly), Requests: m.Counts.Requests, Ready: m.Counts.Ready,
				Attention: m.Counts.Attention, PullRequests: m.Counts.PullRequests, Approvals: m.Counts.Approvals,
			})
			if err != nil {
				return err
			}
			if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_morning_summary", &created.ID, &created.Uuid)); err != nil {
				return err
			}
			sent++
		}
		return nil
	})
	return sent, err
}

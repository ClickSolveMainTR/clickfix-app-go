package demoseed

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
)

type demoProjectMember struct{ user, role string }

type demoEnvironment struct{ kind, name, url string }

type demoProject struct {
	key, name, description, privacy string
	department                      string
	contributors                    []string
	// members start with a manager, who is also the creator.
	members []demoProjectMember
	// temporary members (TMS-12) by user, with their role.
	temporary    []demoProjectMember
	environments []demoEnvironment
	archived     bool
}

// demoProjects differ per person: the owner account is a member of all but the
// private one, which only the finance people see.
var demoProjects = []demoProject{
	{
		key: "MP", name: "Müşteri Portalı", privacy: "internal", department: "Destek", contributors: []string{"Finans"},
		description: "Müşterilerin taleplerini ve faturalarını tek yerden izlediği portal.",
		members: []demoProjectMember{
			{"elif.kara", authz.Manager},
			{"selin.arslan", authz.Manager},
			{"burak.sahin", authz.Editor},
			{"zeynep.aydin", authz.Viewer},
		},
		temporary: []demoProjectMember{{"deniz.yildiz", authz.Editor}},
		environments: []demoEnvironment{
			{"prod", "Canlı", "https://portal.anadolu-yazilim.example.com"},
			{"stage", "Test", "https://portal-test.anadolu-yazilim.example.com"},
		},
	},
	{
		key: "MU", name: "Mobil Uygulama", privacy: "restricted", department: "Destek",
		description: "iOS ve Android uygulamasının yeni sürümü.",
		members: []demoProjectMember{
			{"mert.demir", authz.Manager},
			{"selin.arslan", authz.Manager},
			{"burak.sahin", authz.Editor},
			{"deniz.yildiz", authz.Editor},
		},
		environments: []demoEnvironment{
			{"stage", "Beta", "https://beta.anadolu-yazilim.example.com"},
			{"dev", "Geliştirme", ""},
		},
	},
	{
		key: "EF", name: "E-Fatura Geçişi", privacy: "private", department: "Finans",
		description: "Eski fatura sisteminden e-faturaya geçiş.",
		members: []demoProjectMember{
			{"emre.koc", authz.Manager},
			{"deniz.yildiz", authz.Editor},
		},
	},
	{
		key: "YM", name: "Yardım Merkezi Yenileme", privacy: "internal", department: "Destek", archived: true,
		description: "Yardım merkezinin yeni tasarımı. Tamamlandı.",
		members: []demoProjectMember{
			{"elif.kara", authz.Manager},
			{"selin.arslan", authz.Viewer},
		},
		environments: []demoEnvironment{
			{"prod", "Canlı", "https://yardim.anadolu-yazilim.example.com"},
		},
	},
}

// demoTemporaryDays is how long the temporary access of the demo lasts.
const demoTemporaryDays = 14

// temporaryWindow starts now on the database clock.
func (s *seeder) temporaryWindow(ctx context.Context) (starts, expires pgtype.Timestamptz, err error) {
	starts, err = s.q.WorkNow(ctx)
	expires = pgtype.Timestamptz{Time: starts.Time.AddDate(0, 0, demoTemporaryDays), Valid: true}
	return starts, expires, err
}

// seedProjects adds the projects of the work management module (TMS-20) with
// the permission tuple of every member and the link to its owner department,
// whose manager (seedDepartments) reaches the projects that are not private.
func (s *seeder) seedProjects(ctx context.Context) error {
	starts, expires, err := s.temporaryWindow(ctx)
	if err != nil {
		return err
	}
	for _, p := range demoProjects {
		creator := i8(s.users[p.members[0].user].ID)
		row, err := s.q.CreateWorkProject(ctx, db.CreateWorkProjectParams{
			OrganizationID: s.org.ID, OwnerDepartmentID: s.departments[p.department].ID, Key: p.key, Name: p.name,
			Description: p.description, Privacy: p.privacy, CreatedBy: creator,
		})
		if err != nil {
			return err
		}
		s.projects[p.key] = row
		if _, err := s.q.WorkAddTuple(ctx, db.WorkAddTupleParams{
			OrganizationID: s.org.ID, ObjectType: authz.TypeProject, ObjectID: row.ID, Relation: authz.Parent,
			SubjectType: authz.TypeDepartment, SubjectID: row.OwnerDepartmentID,
		}); err != nil {
			return err
		}
		for i, m := range slices.Concat(p.members, p.temporary) {
			user := s.users[m.user].ID
			from, to := pgtype.Timestamptz{}, pgtype.Timestamptz{}
			if i >= len(p.members) {
				from, to = starts, expires
			}
			if err := s.q.SetWorkProjectMember(ctx, db.SetWorkProjectMemberParams{
				OrganizationID: s.org.ID, ProjectID: row.ID, UserID: user, Role: m.role, AddedBy: creator, StartsAt: from, ExpiresAt: to,
			}); err != nil {
				return err
			}
			if _, err := s.q.WorkAddTuple(ctx, db.WorkAddTupleParams{
				OrganizationID: s.org.ID, ObjectType: authz.TypeProject, ObjectID: row.ID, Relation: m.role,
				SubjectType: authz.TypeUser, SubjectID: user, StartsAt: from, ExpiresAt: to,
			}); err != nil {
				return err
			}
		}
		contributors := make([]uuid.UUID, 0, len(p.contributors))
		for _, name := range p.contributors {
			contributors = append(contributors, s.departments[name].Uuid)
		}
		if _, err := s.q.AddWorkProjectDepartments(ctx, db.AddWorkProjectDepartmentsParams{OrganizationID: s.org.ID, ProjectID: row.ID, Uuids: contributors}); err != nil {
			return err
		}
		for _, e := range p.environments {
			if _, err := s.q.CreateWorkProjectEnvironment(ctx, db.CreateWorkProjectEnvironmentParams{OrganizationID: s.org.ID, ProjectID: row.ID, Kind: e.kind, Name: e.name, Url: e.url}); err != nil {
				return err
			}
		}
		record := []audit.Entry{s.projectAudit(p, "created", map[string]any{"key": p.key})}
		for _, m := range slices.Concat(p.members[1:], p.temporary) {
			record = append(record, s.projectAudit(p, "member_set", map[string]any{"user_uuid": s.users[m.user].Uuid.String(), "role": m.role}))
		}
		if p.archived {
			record = append(record, s.projectAudit(p, "archived", map[string]any{"key": p.key}))
			if _, err := s.q.SetWorkProjectArchived(ctx, db.SetWorkProjectArchivedParams{OrganizationID: s.org.ID, ID: row.ID, Archived: true}); err != nil {
				return err
			}
		}
		if err := audit.Append(ctx, s.q, s.org.ID, record...); err != nil {
			return err
		}
	}
	return nil
}

// demoBreakGlass is a use of break-glass access that ended (TMS-13).
var demoBreakGlass = struct{ user, reason string }{
	"mert.demir", "Müşteri Portalı projesinin yöneticilerine ulaşılamıyordu, canlı ortam adresi düzeltildi.",
}

// seedBreakGlass adds one ended use of break-glass access with its audit log.
func (s *seeder) seedBreakGlass(ctx context.Context) error {
	user := s.users[demoBreakGlass.user]
	row, err := s.q.StartWorkBreakGlass(ctx, db.StartWorkBreakGlassParams{OrganizationID: s.org.ID, UserID: user.ID, Reason: demoBreakGlass.reason, Minutes: 60})
	if err != nil {
		return err
	}
	if _, err := s.q.RevokeWorkBreakGlass(ctx, db.RevokeWorkBreakGlassParams{OrganizationID: s.org.ID, Uuid: row.Uuid, RevokedBy: user.ID}); err != nil {
		return err
	}
	record := func(action string, payload map[string]any) audit.Entry {
		return audit.Entry{Actor: audit.User(user.ID), Action: action, Resource: model.BreakGlassResource, ResourceUUID: row.Uuid, Payload: payload}
	}
	return audit.Append(ctx, s.q, s.org.ID,
		record(events.WorkBreakGlassStarted, usecase.StartedBreakGlass(row.ExpiresAt.Time)), record(events.WorkBreakGlassRevoked, nil))
}

// demoAlerts are alarms about an export of the audit log (TMS-86); by reviewed
// it.
var demoAlerts = []struct{ user, by string }{{"mert.demir", "elif.kara"}, {"emre.koc", ""}}

// seedAlerts adds the alarms with their audit log. The seed itself raises none:
// the job starts after it.
func (s *seeder) seedAlerts(ctx context.Context) error {
	for _, d := range demoAlerts {
		user := s.users[d.user].ID
		if err := audit.Append(ctx, s.q, s.org.ID, audit.Entry{Actor: audit.User(user), Action: "work.audit.exported", Resource: "work.audit", Payload: map[string]any{"limit": usecase.MaxAuditExport, "offset": 0}}); err != nil {
			return err
		}
		rows, err := s.q.ListWorkAuditEvents(ctx, db.ListWorkAuditEventsParams{OrganizationID: s.org.ID, LimitCount: 1})
		if err != nil {
			return err
		}
		seq, at := i8(rows[0].Seq), rows[0].CreatedAt
		a, err := s.q.CreateWorkAlert(ctx, db.CreateWorkAlertParams{
			OrganizationID: s.org.ID, Rule: model.AlertAuditExport, ActorType: pgtype.Text{String: "user", Valid: true}, ActorID: i8(user),
			FirstSeq: seq, LastSeq: seq, FirstAt: at, LastAt: at, EventCount: 1,
		})
		if err != nil {
			return err
		}
		record := []audit.Entry{usecase.RaisedAlert(a)}
		if d.by != "" {
			by := s.users[d.by].ID
			if a, err = s.q.AcknowledgeWorkAlert(ctx, db.AcknowledgeWorkAlertParams{OrganizationID: s.org.ID, Uuid: a.Uuid, UserID: by}); err != nil {
				return err
			}
			record = append(record, usecase.AcknowledgedAlert(by, a))
		}
		if err := audit.Append(ctx, s.q, s.org.ID, record...); err != nil {
			return err
		}
	}
	if _, err := s.q.LockWorkAlertCursor(ctx, s.org.ID); err != nil {
		return err
	}
	rows, err := s.q.ListWorkAuditEvents(ctx, db.ListWorkAuditEventsParams{OrganizationID: s.org.ID, LimitCount: 1})
	if err != nil {
		return err
	}
	return s.q.SetWorkAlertCursor(ctx, db.SetWorkAlertCursorParams{OrganizationID: s.org.ID, Seq: rows[0].Seq})
}

// demoAccessRequests ask for access to projects (TMS-62). The approved one gave
// the temporary membership in demoProjects.
var demoAccessRequests = []struct {
	user, project, role, reason string
	// status is pending when by is empty.
	by, status, decision string
}{
	{"deniz.yildiz", "MP", authz.Editor, "Fatura ekranındaki hatayı düzeltmem gerekiyor.", "elif.kara", model.RequestApproved, ""},
	{"zeynep.aydin", "EF", authz.Viewer, "Geçiş takvimini görmem gerekiyor.", "emre.koc", model.RequestRejected, "Takvimi ayrıca paylaşacağım."},
	{"zeynep.aydin", "MU", authz.Viewer, "Yeni sürümün yardım metinlerini hazırlayacağım.", "", "", ""},
}

// seedAccessRequests adds the requests with their audit log.
func (s *seeder) seedAccessRequests(ctx context.Context) error {
	_, expires, err := s.temporaryWindow(ctx)
	if err != nil {
		return err
	}
	for _, r := range demoAccessRequests {
		user, project := s.users[r.user].ID, s.projects[r.project]
		row, err := s.q.CreateWorkAccessRequest(ctx, db.CreateWorkAccessRequestParams{
			OrganizationID: s.org.ID, ProjectUuid: project.Uuid, ProjectID: i8(project.ID), UserID: user, Role: r.role, DurationDays: demoTemporaryDays, Reason: r.reason,
		})
		if err != nil {
			return err
		}
		payload := map[string]any{"project_uuid": project.Uuid.String(), "role": r.role}
		record := []audit.Entry{usecase.RequestAudit(user, "created", row.Uuid, payload)}
		if r.by != "" {
			by := s.users[r.by].ID
			arg := db.DecideWorkAccessRequestParams{OrganizationID: s.org.ID, ID: row.ID, Status: r.status, DecidedBy: by, DecisionReason: pgtype.Text{String: r.decision, Valid: r.decision != ""}}
			if r.status == model.RequestApproved {
				arg.GrantedRole, arg.ExpiresAt = pgtype.Text{String: r.role, Valid: true}, expires
			}
			if _, err := s.q.DecideWorkAccessRequest(ctx, arg); err != nil {
				return err
			}
			record = append(record, usecase.RequestAudit(by, r.status, row.Uuid, payload))
		}
		if err := audit.Append(ctx, s.q, s.org.ID, record...); err != nil {
			return err
		}
	}
	return nil
}

// projectAudit is a record of the audit log (TMS-11) by the creator.
func (s *seeder) projectAudit(p demoProject, action string, payload map[string]any) audit.Entry {
	return audit.Entry{
		Actor: audit.User(s.users[p.members[0].user].ID), Action: model.Resource + "." + action, Resource: model.Resource,
		ResourceUUID: s.projects[p.key].Uuid, Payload: payload,
	}
}

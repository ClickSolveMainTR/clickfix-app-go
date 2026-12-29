package usecase

import (
	"context"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/departments/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Tree returns every department and team of the organization (TMS-4).
func (s *Service) Tree(ctx context.Context, org int64) (model.Tree, error) {
	out := model.Tree{Departments: []model.TreeDepartment{}, Teams: []model.TreeTeam{}}
	departments, err := s.q.ListDepartmentNodes(ctx, org)
	if err != nil {
		return out, err
	}
	for _, d := range departments {
		out.Departments = append(out.Departments, model.TreeDepartment{UUID: d.Uuid, Name: d.Name, Color: d.Color, SortOrder: d.SortOrder, MemberCount: d.MemberCount})
	}
	teams, err := s.q.ListTeamTree(ctx, org)
	if err != nil {
		return out, err
	}
	for _, t := range teams {
		out.Teams = append(out.Teams, model.TreeTeam{
			UUID: t.Uuid, Name: t.Name, Color: t.Color, Depth: t.Depth, MemberCount: t.MemberCount,
			DepartmentUUID: uuidPtr(t.DepartmentUuid), ParentUUID: uuidPtr(t.ParentUuid),
		})
	}
	return out, nil
}

// Members lists the direct members of a department.
func (s *Service) Members(ctx context.Context, org int64, department uuid.UUID, limit, offset int32) ([]model.Member, int64, error) {
	d, err := s.departmentRow(ctx, org, department)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.q.ListDepartmentMembers(ctx, db.ListDepartmentMembersParams{OrganizationID: org, DepartmentID: d.ID, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountDepartmentMembers(ctx, db.CountDepartmentMembersParams{OrganizationID: org, DepartmentID: d.ID})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.Member, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.Member{UUID: r.Uuid, Email: r.Email, Name: r.Name, Surname: r.Surname, Status: r.Status, JoinedAt: r.CreatedAt.Time})
	}
	return out, total, nil
}

// AddMember makes a member of the organization a direct member of the
// department. It reports false when the person already was one. A department whose
// members have work management access needs more than departments.write (TMS-8).
func (s *Service) AddMember(ctx context.Context, org int64, department, user uuid.UUID) (bool, error) {
	return s.changeMember(ctx, org, department, user, events.WorkDepartmentMemberAdded, func(q *db.Queries, departmentID, userID int64) (int64, error) {
		if err := authz.MayAddMembers(ctx, q, org, authz.Object{Type: authz.TypeDepartment, ID: departmentID}); err != nil {
			return 0, err
		}
		return q.AddDepartmentMember(ctx, db.AddDepartmentMemberParams{OrganizationID: org, DepartmentID: departmentID, UserID: userID})
	})
}

// RemoveMember ends a direct department membership; team memberships stay.
func (s *Service) RemoveMember(ctx context.Context, org int64, department, user uuid.UUID) error {
	removed, err := s.changeMember(ctx, org, department, user, events.WorkDepartmentMemberRemoved, func(q *db.Queries, departmentID, userID int64) (int64, error) {
		return q.RemoveDepartmentMember(ctx, db.RemoveDepartmentMemberParams{OrganizationID: org, DepartmentID: departmentID, UserID: userID})
	})
	if err == nil && !removed {
		return model.ErrMemberNotFound
	}
	return err
}

// changeMember writes a membership and, when a row changed, its event in one
// transaction.
func (s *Service) changeMember(ctx context.Context, org int64, department, user uuid.UUID, event string, fn func(q *db.Queries, departmentID, userID int64) (int64, error)) (bool, error) {
	d, err := s.departmentRow(ctx, org, department)
	if err != nil {
		return false, err
	}
	userID, err := s.memberID(ctx, org, user)
	if err != nil {
		return false, err
	}
	changed := false
	err = s.withTx(ctx, func(q *db.Queries) error {
		n, err := fn(q, d.ID, userID)
		if err != nil || n == 0 {
			return err
		}
		changed = true
		return enqueue(ctx, q, event, org, "department", d.ID, department, "members")
	})
	return changed && err == nil, err
}

// Memberships returns the departments and teams a person is directly in.
func (s *Service) Memberships(ctx context.Context, org int64, user uuid.UUID) (model.Memberships, error) {
	out := model.Memberships{Departments: []model.Ref{}, Teams: []model.TeamMembership{}}
	userID, err := s.memberID(ctx, org, user)
	if err != nil {
		return out, err
	}
	departments, err := s.q.ListUserDirectDepartments(ctx, db.ListUserDirectDepartmentsParams{OrganizationID: org, UserID: userID})
	if err != nil {
		return out, err
	}
	for _, d := range departments {
		out.Departments = append(out.Departments, model.Ref{UUID: d.Uuid, Name: d.Name, Color: d.Color})
	}
	teams, err := s.q.ListUserTeams(ctx, db.ListUserTeamsParams{OrganizationID: org, UserID: userID})
	if err != nil {
		return out, err
	}
	for _, t := range teams {
		out.Teams = append(out.Teams, model.TeamMembership{
			UUID: t.Uuid, Name: t.Name, Color: t.Color, Role: t.Role,
			DepartmentUUID: uuidPtr(t.DepartmentUuid), ParentUUID: uuidPtr(t.ParentUuid),
		})
	}
	return out, nil
}

func (s *Service) departmentRow(ctx context.Context, org int64, id uuid.UUID) (db.Department, error) {
	d, err := s.q.GetDepartmentByUUID(ctx, db.GetDepartmentByUUIDParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return d, model.ErrNotFound
	}
	return d, err
}

func (s *Service) memberID(ctx context.Context, org int64, user uuid.UUID) (int64, error) {
	id, err := s.q.GetOrganizationMemberUserID(ctx, db.GetOrganizationMemberUserIDParams{OrganizationID: org, UserUuid: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, model.ErrMemberNotFound
	}
	return id, err
}

func uuidPtr(v pgtype.UUID) *uuid.UUID {
	if !v.Valid {
		return nil
	}
	id := uuid.UUID(v.Bytes)
	return &id
}

// enqueue writes a change event of a team or department to the outbox in the
// transaction of q.
func enqueue(ctx context.Context, q *db.Queries, name string, org int64, entity string, id int64, uid uuid.UUID, changed ...string) error {
	ev, err := events.NewDomain(name, org, events.WorkPayload{EntityUUID: uid, ChangedFields: changed})
	if err != nil {
		return err
	}
	ev = ev.WithEntity(entity, &id, &uid)
	if p, ok := authctx.PrincipalFrom(ctx); ok {
		ev = ev.WithActor(p.UserInternal)
	}
	return outbox.EnqueueQueries(ctx, q, ev)
}

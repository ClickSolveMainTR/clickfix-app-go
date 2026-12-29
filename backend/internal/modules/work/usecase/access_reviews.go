package usecase

import (
	"context"
	"errors"
	"slices"
	"time"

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

// AccessReviews lets the managers of a department review what its members can
// see, once a quarter (TMS-88); AccessReviewRun makes the reviews.
// tenant.work.admin may do every review. Taking access away is not here: Roles
// and Projects do that, with their own rules.
type AccessReviews struct{ access *Access }

// NewAccessReviews builds the use case.
func NewAccessReviews(access *Access) *AccessReviews { return &AccessReviews{access: access} }

// Settings returns whether the reviews are on; they are off until an admin
// turns them on.
func (s *AccessReviews) Settings(ctx context.Context, org int64) (model.AccessReviewSettings, error) {
	row, err := s.access.q.GetWorkAccessReviewSettings(ctx, org)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.AccessReviewSettings{}, nil
	}
	return reviewSettings(row), err
}

// SaveSettings turns the reviews on, from the next quarter, or off. It reports
// whether that changed anything. Reviews that are open stay open.
func (s *AccessReviews) SaveSettings(ctx context.Context, scope orgctx.Scope, user int64, in model.AccessReviewSettingsInput) (model.AccessReviewSettings, bool, error) {
	if in.Enabled == nil {
		return model.AccessReviewSettings{}, false, invalid("enabled", "required", "enabled is required")
	}
	arg := db.SetWorkAccessReviewSettingsParams{OrganizationID: scope.ID, Enabled: *in.Enabled}
	if *in.Enabled {
		arg.NextRunAt = stamp(nextQuarter(time.Now()))
	}
	changed := false
	err := pgx.BeginFunc(ctx, s.access.pool, func(tx pgx.Tx) error {
		q := s.access.q.WithTx(tx)
		if _, err := q.GetWorkAccessReviewSettings(ctx, scope.ID); errors.Is(err, pgx.ErrNoRows) && !*in.Enabled {
			return nil // never on
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		_, err := q.SetWorkAccessReviewSettings(ctx, arg)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		changed = true
		return writeReview(ctx, q, scope.ID, "organization", scope.ID, user, UpdatedReviewSettings(user, scope.UUID, *in.Enabled))
	})
	if err != nil {
		return model.AccessReviewSettings{}, false, err
	}
	out, err := s.Settings(ctx, scope.ID)
	return out, changed, err
}

func reviewSettings(r db.WorkAccessReviewSetting) model.AccessReviewSettings {
	return model.AccessReviewSettings{Enabled: r.Enabled, NextRunAt: timePtr(r.NextRunAt)}
}

// List returns the reviews the caller may do.
func (s *AccessReviews) List(ctx context.Context, scope orgctx.Scope, user int64, f model.AccessReviewFilter) ([]model.AccessReview, int64, error) {
	arg := db.ListWorkAccessReviewsParams{Status: pgtype.Text{String: f.Status, Valid: f.Status != ""}, LimitCount: f.Limit, OffsetCount: f.Offset}
	rows, err := s.rows(ctx, scope, user, arg)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.AccessReview, 0, len(rows))
	for _, r := range rows {
		out = append(out, accessReview(r))
	}
	if len(rows) == 0 && f.Offset > 0 { // past the end: the total is on no row
		arg.LimitCount, arg.OffsetCount = 1, 0
		rows, err = s.rows(ctx, scope, user, arg)
	}
	if err != nil || len(rows) == 0 {
		return out, 0, err
	}
	return out, rows[0].Total, nil
}

func (s *AccessReviews) rows(ctx context.Context, scope orgctx.Scope, user int64, arg db.ListWorkAccessReviewsParams) ([]db.ListWorkAccessReviewsRow, error) {
	arg.OrganizationID, arg.AllReviews, arg.DepartmentIds = scope.ID, scope.Has(rbac.PermTenantWorkAdmin), []int64{}
	if !arg.AllReviews {
		ids, err := s.access.access.ListObjects(ctx, scope.ID, authz.User(user), authz.CanManage, authz.TypeDepartment)
		if err != nil {
			return nil, err
		}
		arg.DepartmentIds = append(arg.DepartmentIds, ids...)
	}
	return s.access.q.ListWorkAccessReviews(ctx, arg)
}

// load returns a review the caller may do.
func (s *AccessReviews) load(ctx context.Context, scope orgctx.Scope, user int64, id uuid.UUID) (db.ListWorkAccessReviewsRow, error) {
	rows, err := s.rows(ctx, scope, user, db.ListWorkAccessReviewsParams{Uuid: pgtype.UUID{Bytes: id, Valid: true}, LimitCount: 1})
	if err != nil {
		return db.ListWorkAccessReviewsRow{}, err
	}
	if len(rows) == 0 {
		return db.ListWorkAccessReviewsRow{}, model.ErrReviewNotFound
	}
	return rows[0], nil
}

func accessReview(r db.ListWorkAccessReviewsRow) model.AccessReview {
	out := model.AccessReview{
		UUID: r.Uuid, Period: r.Period.Time.Format(time.DateOnly), Status: r.Status, PeopleCount: r.People, ReviewedCount: r.Reviewed,
		CreatedAt: r.CreatedAt.Time.UTC(), DueAt: r.DueAt.Time.UTC(),
	}
	if r.DepartmentUuid.Valid {
		out.Department = &model.AccessRef{Type: authz.TypeDepartment, UUID: r.DepartmentUuid.Bytes, Name: r.DepartmentName.String}
	}
	return out
}

// Get returns one review.
func (s *AccessReviews) Get(ctx context.Context, scope orgctx.Scope, user int64, id uuid.UUID) (model.AccessReview, error) {
	r, err := s.load(ctx, scope, user, id)
	if err != nil {
		return model.AccessReview{}, err
	}
	return accessReview(r), nil
}

// People lists the people of a review by name.
func (s *AccessReviews) People(ctx context.Context, scope orgctx.Scope, user int64, id uuid.UUID, limit, offset int32) ([]model.AccessReviewPerson, int64, error) {
	r, err := s.load(ctx, scope, user, id)
	if err != nil {
		return nil, 0, err
	}
	alone, err := s.alone(ctx, scope.ID, user, r.DepartmentID)
	if err != nil {
		return nil, 0, err
	}
	arg := db.ListWorkAccessReviewPeopleParams{OrganizationID: scope.ID, ReviewID: r.ID, LimitCount: limit, OffsetCount: offset}
	rows, err := s.access.q.ListWorkAccessReviewPeople(ctx, arg)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.AccessReviewPerson, 0, len(rows))
	for _, p := range rows {
		item := model.AccessReviewPerson{
			User: model.UserRef{UUID: p.UserUuid, Name: p.Name, Surname: p.Surname}, ReviewedAt: timePtr(p.ReviewedAt),
			CanReview: r.Status == model.ReviewOpen && !p.ReviewedAt.Valid && (p.UserID != user || alone) && !onBehalf(ctx, scope),
		}
		if p.ReviewerUuid.Valid {
			item.ReviewedBy = &model.UserRef{UUID: p.ReviewerUuid.Bytes, Name: p.ReviewerName.String, Surname: p.ReviewerSurname.String}
		}
		out = append(out, item)
	}
	return out, r.People, nil
}

// alone reports whether nobody but the user could do the review. Only then may
// they review themselves.
func (s *AccessReviews) alone(ctx context.Context, org, user int64, department pgtype.Int8) (bool, error) {
	rows, err := s.access.q.WorkAccessReviewers(ctx, db.WorkAccessReviewersParams{OrganizationID: org, DepartmentID: department})
	return !slices.ContainsFunc(rows, func(r db.WorkAccessReviewersRow) bool { return r.UserID != user }), err
}

// person returns a review the caller may do and one of its people.
func (s *AccessReviews) person(ctx context.Context, scope orgctx.Scope, user int64, id, member uuid.UUID) (db.ListWorkAccessReviewsRow, db.ListWorkAccessReviewPeopleRow, error) {
	r, err := s.load(ctx, scope, user, id)
	if err != nil {
		return r, db.ListWorkAccessReviewPeopleRow{}, err
	}
	rows, err := s.access.q.ListWorkAccessReviewPeople(ctx, db.ListWorkAccessReviewPeopleParams{
		OrganizationID: scope.ID, ReviewID: r.ID, UserUuid: pgtype.UUID{Bytes: member, Valid: true}, LimitCount: 1,
	})
	if err != nil {
		return r, db.ListWorkAccessReviewPeopleRow{}, err
	}
	if len(rows) == 0 {
		return r, db.ListWorkAccessReviewPeopleRow{}, model.ErrPersonNotFound
	}
	return r, rows[0], nil
}

// Access explains the projects of a person in the review. An admin sees what
// Access.Member shows them, a manager only projects they can view themselves.
func (s *AccessReviews) Access(ctx context.Context, scope orgctx.Scope, user int64, id, member uuid.UUID, f model.AccessFilter) (model.AccessPage, error) {
	if _, _, err := s.person(ctx, scope, user, id, member); err != nil {
		return model.AccessPage{}, err
	}
	return s.access.page(ctx, scope.ID, member, f, func(ids []int64) ([]int64, error) {
		if scope.Has(rbac.PermTenantWorkAdmin) {
			return s.access.withoutHidden(ctx, scope.ID, user, ids)
		}
		mine, err := s.access.access.ListObjects(ctx, scope.ID, authz.User(user), authz.CanView, authz.TypeProject)
		return slices.DeleteFunc(slices.Clone(ids), func(p int64) bool { return !slices.Contains(mine, p) }), err
	})
}

// Grants lists the roles given to a person of the review directly, on what the
// caller may see: the same limits as in Access.
func (s *AccessReviews) Grants(ctx context.Context, scope orgctx.Scope, user int64, id, member uuid.UUID) ([]model.AccessGrant, error) {
	_, p, err := s.person(ctx, scope, user, id, member)
	if err != nil {
		return nil, err
	}
	rows, err := s.access.q.WorkPersonGrants(ctx, db.WorkPersonGrantsParams{OrganizationID: scope.ID, UserID: p.UserID})
	if err != nil {
		return nil, err
	}
	held, err := authz.Holding(ctx, s.access.q, scope.ID, user)
	if err != nil {
		return nil, err
	}
	admin := scope.Has(rbac.PermTenantWorkAdmin)
	out := []model.AccessGrant{}
	for _, g := range rows {
		o := authz.Object{Type: g.ObjectType, ID: g.ObjectID}
		if !held.Has(authz.CanView, o) && (!admin || g.Private) {
			continue
		}
		item := model.AccessGrant{
			Scope: model.AccessRef{Type: g.ObjectType, UUID: g.ObjectUuid, Name: g.ObjectName}, Role: g.Relation,
			StartsAt: timePtr(g.StartsAt), ExpiresAt: timePtr(g.ExpiresAt),
		}
		if g.RoleUuid.Valid {
			item.CustomRole = &model.CustomRoleRef{UUID: g.RoleUuid.Bytes, Name: g.RoleName}
		}
		// What Roles.Revoke and Projects.RemoveMember ask for.
		if g.ObjectType == authz.TypeProject {
			item.CanRevoke = !g.Archived && held.Has(authz.CanManageMembers, o) && held.Has(authz.RoleRelation(g.Relation), o)
		} else {
			may := grantor{admin: admin, held: held}
			item.CanRevoke = may.has(authz.CanManageRoles, o)
			if g.RoleUuid.Valid {
				item.CanRevoke = item.CanRevoke && may.hasPermissions(g.Permissions, o)
			} else {
				item.CanRevoke = item.CanRevoke && may.has(authz.RoleRelation(g.Relation), o)
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// Review marks a person as reviewed. The entries are what changed: none when
// somebody was faster, two when this was the last person.
func (s *AccessReviews) Review(ctx context.Context, scope orgctx.Scope, user int64, id, member uuid.UUID) (model.AccessReview, []audit.Entry, error) {
	r, p, err := s.person(ctx, scope, user, id, member)
	if err != nil {
		return model.AccessReview{}, nil, err
	}
	if onBehalf(ctx, scope) {
		return model.AccessReview{}, nil, model.ErrReviewForbidden
	}
	if p.UserID == user {
		alone, err := s.alone(ctx, scope.ID, user, r.DepartmentID)
		if err != nil {
			return model.AccessReview{}, nil, err
		}
		if !alone {
			return model.AccessReview{}, nil, model.ErrReviewForbidden
		}
	}
	var entries []audit.Entry
	err = pgx.BeginFunc(ctx, s.access.pool, func(tx pgx.Tx) error {
		q := s.access.q.WithTx(tx)
		if err := q.LockWorkAccessReview(ctx, db.LockWorkAccessReviewParams{OrganizationID: scope.ID, ID: r.ID}); err != nil {
			return err
		}
		if r.Status == model.ReviewMissed {
			return model.ErrReviewClosed
		}
		n, err := q.ReviewWorkAccessPerson(ctx, db.ReviewWorkAccessPersonParams{OrganizationID: scope.ID, ReviewID: r.ID, UserID: p.UserID, ReviewedBy: user})
		if err != nil || n == 0 {
			return err
		}
		entries = append(entries, reviewEntry(audit.User(user), "reviewed", id, map[string]any{"user_uuid": member.String()}))
		left, err := q.WorkAccessReviewLeft(ctx, db.WorkAccessReviewLeftParams{OrganizationID: scope.ID, ReviewID: r.ID})
		if err != nil {
			return err
		}
		if left == 0 {
			entries = append(entries, reviewEntry(audit.User(user), "completed", id, map[string]any{"people": r.People}))
		}
		return writeReview(ctx, q, scope.ID, "work_access_review", r.ID, user, entries...)
	})
	if err != nil {
		return model.AccessReview{}, nil, err
	}
	out, err := s.Get(ctx, scope, user, id)
	return out, entries, err
}

// UpdatedReviewSettings is the audit entry of turning the reviews on or off.
func UpdatedReviewSettings(user int64, orgUUID uuid.UUID, enabled bool) audit.Entry {
	return reviewEntry(audit.User(user), "settings_updated", orgUUID, map[string]any{"enabled": enabled})
}

func reviewEntry(actor audit.Actor, action string, id uuid.UUID, payload map[string]any) audit.Entry {
	return audit.Entry{Actor: actor, Action: model.AccessReviewResource + "." + action, Resource: model.AccessReviewResource, ResourceUUID: id, Payload: payload}
}

// reviewEvents are the domain events of the audit actions.
var reviewEvents = map[string]string{
	model.AccessReviewResource + ".created":          events.WorkAccessReviewCreated,
	model.AccessReviewResource + ".reviewed":         events.WorkAccessReviewReviewed,
	model.AccessReviewResource + ".completed":        events.WorkAccessReviewCompleted,
	model.AccessReviewResource + ".settings_updated": events.WorkAccessReviewSettingsUpdated,
}

// writeReview enqueues the events of the entries about one record and appends
// them.
func writeReview(ctx context.Context, q *db.Queries, org int64, entity string, id int64, user int64, entries ...audit.Entry) error {
	for _, e := range entries {
		if err := enqueueReview(ctx, q, org, entity, id, &user, e); err != nil {
			return err
		}
	}
	return audit.Append(ctx, q, org, entries...)
}

// enqueueReview enqueues the event of an entry; user is nil for the job.
func enqueueReview(ctx context.Context, q *db.Queries, org int64, entity string, id int64, user *int64, e audit.Entry) error {
	uid := e.ResourceUUID
	ev, err := events.NewDomain(reviewEvents[e.Action], org, events.WorkPayload{EntityUUID: uid})
	if err != nil {
		return err
	}
	ev = ev.WithEntity(entity, &id, &uid)
	if user != nil {
		ev = ev.WithActor(*user)
	}
	return outbox.EnqueueQueries(ctx, q, ev)
}

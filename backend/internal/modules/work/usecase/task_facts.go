package usecase

import (
	"context"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TaskFacts answers what notifications (TMS-18) and live channels (TMS-16)
// ask about a task.
type TaskFacts struct {
	Queries *db.Queries
	Checker authz.Checker
}

var _ notifications.TaskLookup = TaskFacts{}

func (f TaskFacts) find(ctx context.Context, org int64, task uuid.UUID) (db.WorkTask, bool, error) {
	t, err := f.Queries.GetWorkTaskByUUID(ctx, db.GetWorkTaskByUUIDParams{OrganizationID: org, Uuid: task})
	if errors.Is(err, pgx.ErrNoRows) {
		return t, false, nil
	}
	return t, err == nil, err
}

// TaskObjects implements live.TaskResolver.
func (f TaskFacts) TaskObjects(ctx context.Context, org int64, task uuid.UUID) ([]authz.Object, error) {
	t, ok, err := f.find(ctx, org, task)
	if err != nil || !ok {
		return nil, err
	}
	return taskObjects(t), nil
}

// Task implements notifications.TaskLookup.
func (f TaskFacts) Task(ctx context.Context, org int64, task uuid.UUID) (notifications.TaskInfo, bool, error) {
	t, ok, err := f.find(ctx, org, task)
	if err != nil || !ok {
		return notifications.TaskInfo{}, false, err
	}
	p, err := f.Queries.GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: t.ProjectID})
	if err != nil {
		return notifications.TaskInfo{}, false, err
	}
	rows, err := f.Queries.ListWorkTasks(ctx, db.ListWorkTasksParams{
		OrganizationID: org, ProjectID: t.ProjectID, Ids: []int64{t.ID}, LimitCount: 1,
	})
	if err != nil || len(rows) == 0 {
		return notifications.TaskInfo{}, false, err
	}
	out := notifications.TaskInfo{Title: t.Title, ProjectName: p.Name, Status: rows[0].StatusName, Private: p.Privacy == private}
	if t.AssigneeUserID.Valid {
		out.AssigneeUserID = &t.AssigneeUserID.Int64
	}
	return out, true, nil
}

// CanView implements notifications.TaskLookup.
func (f TaskFacts) CanView(ctx context.Context, org, user int64, task uuid.UUID) (bool, error) {
	t, ok, err := f.find(ctx, org, task)
	if err != nil || !ok {
		return false, err
	}
	return canView(ctx, f.Queries, f.Checker, user, t)
}

// Comment implements notifications.TaskLookup.
func (f TaskFacts) Comment(ctx context.Context, org int64, comment uuid.UUID) (string, bool, error) {
	c, err := f.Queries.GetWorkCommentByUUID(ctx, db.GetWorkCommentByUUIDParams{OrganizationID: org, Uuid: comment})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return c.Body, err == nil, err
}

// Announcement implements notifications.TaskLookup (TMS-42): the audience is
// everybody who reads the channel.
func (f TaskFacts) Announcement(ctx context.Context, org int64, channel, message uuid.UUID) (notifications.AnnouncementInfo, bool, error) {
	var out notifications.AnnouncementInfo
	ch, err := f.Queries.GetWorkChannelByUUID(ctx, db.GetWorkChannelByUUIDParams{OrganizationID: org, Uuid: channel})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !ch.Announcement {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	m, err := f.Queries.GetWorkChannelMessageByUUID(ctx, db.GetWorkChannelMessageByUUIDParams{OrganizationID: org, ThreadID: ch.ThreadID, Uuid: message})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && m.ParentID.Valid {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	out.Channel, out.Body, out.AuthorID = ch.Title, m.Body, m.SenderID
	if ch.ProjectID.Valid {
		p, err := f.Queries.GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: ch.ProjectID.Int64})
		if err != nil {
			return out, false, err
		}
		out.Private = p.Privacy == private
	}
	people, err := f.Queries.ListWorkOrganizationMemberIDs(ctx, org)
	if err != nil {
		return out, false, err
	}
	channels := NewChannels(nil, f.Queries, f.Checker)
	for _, user := range people {
		ok, err := channels.reads(ctx, org, user, ch)
		if err != nil {
			return out, false, err
		}
		if ok {
			out.AudienceIDs = append(out.AudienceIDs, user)
		}
	}
	return out, true, nil
}

// AccessRequest implements notifications.TaskLookup (TMS-62).
func (f TaskFacts) AccessRequest(ctx context.Context, org int64, request uuid.UUID) (notifications.AccessRequestInfo, bool, error) {
	r, err := f.Queries.WorkAccessRequestNotice(ctx, db.WorkAccessRequestNoticeParams{OrganizationID: org, Uuid: request})
	if errors.Is(err, pgx.ErrNoRows) {
		return notifications.AccessRequestInfo{}, false, nil
	}
	if err != nil {
		return notifications.AccessRequestInfo{}, false, err
	}
	if r.Archived && r.Status == model.RequestPending {
		return notifications.AccessRequestInfo{}, false, nil // nobody can approve it
	}
	out := notifications.AccessRequestInfo{
		Status: r.Status, UserID: r.UserID, UserName: r.UserName, ProjectName: r.ProjectName, Private: r.Privacy == private,
		Role: r.Role, Days: int(r.DurationDays), Reason: r.Reason, DecisionReason: r.DecisionReason, ExpiresAt: r.ExpiresAt.Time, Timezone: r.Timezone,
	}
	if r.GrantedRole != "" {
		out.Role = r.GrantedRole
	}
	if r.Status == model.RequestPending {
		out.DeciderIDs, err = f.deciders(ctx, org, r.ProjectID, r.UserID)
	}
	return out, err == nil, err
}

// deciders returns the nearest people who may decide on a request: managers of
// the project, else of its department, else the owners. Everybody who manages
// the members may decide, but only these are told.
func (f TaskFacts) deciders(ctx context.Context, org, project, asker int64) ([]int64, error) {
	rows, err := f.Queries.WorkProjectDeciders(ctx, db.WorkProjectDecidersParams{OrganizationID: org, ProjectID: project})
	if err != nil {
		return nil, err
	}
	var out []int64
	tier := int32(0)
	for _, r := range rows {
		if r.Tier != tier && len(out) > 0 {
			break
		}
		tier = r.Tier
		if r.UserID == asker {
			continue
		}
		uses, err := f.Queries.UserUsesWork(ctx, db.UserUsesWorkParams{OrganizationID: org, UserID: r.UserID})
		if err != nil {
			return nil, err
		}
		if !uses {
			continue
		}
		ok, err := f.Checker.Check(ctx, org, authz.User(r.UserID), authz.CanManageMembers, object(project))
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, r.UserID)
		}
	}
	return out, nil
}

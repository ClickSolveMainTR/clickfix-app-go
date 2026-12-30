package notifications

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	notifusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/eventdispatch"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ConsumerName is the durable consumer of helpdesk events (CF-9).
const ConsumerName = "notifications"

// Lookup resolves what a payload does not carry (conversation number,
// customer, channel, last message, SLA deadline and assignee; author names).
type Lookup interface {
	Conversation(ctx context.Context, organizationID, conversationID int64) (ConversationInfo, error)
	// SLARecipients are who else hears of an SLA of the conversation, among
	// those who may see it.
	SLARecipients(ctx context.Context, organizationID, conversationID int64) (SLARecipients, error)
	UserName(ctx context.Context, userID int64) string
	BreakGlass(ctx context.Context, organizationID int64, id uuid.UUID) (BreakGlassInfo, error)
	Alert(ctx context.Context, organizationID int64, id uuid.UUID) (AlertInfo, error)
	// RetentionDue is about the next destruction run, Destroyed about a
	// finished one.
	RetentionDue(ctx context.Context, organizationID int64) (RetentionInfo, error)
	Destroyed(ctx context.Context, organizationID int64, report uuid.UUID) (RetentionInfo, error)
	AccessReview(ctx context.Context, organizationID int64, id uuid.UUID) (AccessReviewInfo, error)
	ChatReview(ctx context.Context, organizationID int64, id uuid.UUID) (ChatReviewInfo, error)
}

// SLARecipients are the leads of the team and the managers of the department a
// conversation belongs to (TMS-53).
type SLARecipients struct{ LeadIDs, ManagerIDs []int64 }

// slaRecipients picks who hears of an SLA: a warning goes to the assignee and
// the leads, a breach to the managers as well. A warning nobody would get goes
// to the managers.
func slaRecipients(event string, assignee []int64, r SLARecipients) []int64 {
	out := slices.Concat(assignee, r.LeadIDs)
	if event == events.SLABreached || len(out) == 0 {
		out = append(out, r.ManagerIDs...)
	}
	return out
}

// ChatReviewInfo is what the notifications about a chat review need.
type ChatReviewInfo struct {
	// Status is empty when the review is gone or its project is private now.
	Status      string
	UserID      int64
	UserName    string
	ChannelName string
	ExpiresAt   time.Time
	Timezone    string
	// ReviewerIDs may ask for reviews and decide on them.
	ReviewerIDs []int64
}

// AccessReviewInfo is what the notification about an access review needs.
type AccessReviewInfo struct {
	Period   string
	DueAt    time.Time
	Timezone string
	// ReviewerIDs are the managers of the department, with the admins when
	// those cannot review everybody.
	ReviewerIDs []int64
}

// AlertInfo is what the notification about an alarm needs.
type AlertInfo struct {
	Rule string
	// UserID is who the alarm is about, when that is a user.
	UserID   *int64
	UserName string
	Count    int64
	At       time.Time
	Timezone string
	// ReaderIDs may read the audit log.
	ReaderIDs []int64
}

// RetentionInfo is what the notifications about destroying old data need. At
// is when the run is or was, Count how many records it is about.
type RetentionInfo struct {
	At       time.Time
	Count    int64
	Timezone string
	AdminIDs []int64
}

// BreakGlassInfo is what the notification about break-glass access needs.
type BreakGlassInfo struct {
	UserID    int64
	UserName  string
	Reason    string
	ExpiresAt time.Time
	Timezone  string
	// AdminIDs are the active members with tenant.work.admin.
	AdminIDs []int64
}

// TaskLookup resolves work task facts and view access for notifications. The
// work module implements it (TMS-22).
type TaskLookup interface {
	Task(ctx context.Context, orgID int64, task uuid.UUID) (TaskInfo, bool, error)
	CanView(ctx context.Context, orgID, userID int64, task uuid.UUID) (bool, error)
	// Comment is the text of a comment on a task (TMS-24).
	Comment(ctx context.Context, orgID int64, comment uuid.UUID) (string, bool, error)
	// AccessRequest is false when nobody is to be told: the request or its
	// project does not exist, or nobody can approve it (TMS-62).
	AccessRequest(ctx context.Context, orgID int64, request uuid.UUID) (AccessRequestInfo, bool, error)
	// Announcement is false when the message is not an announcement: it is in
	// another kind of channel, is a reply or is gone (TMS-42).
	Announcement(ctx context.Context, orgID int64, channel, message uuid.UUID) (AnnouncementInfo, bool, error)
}

// AnnouncementInfo is a message of an announcement channel and who it is for.
type AnnouncementInfo struct {
	Channel, Body string
	// Private is set for the channel of a private project: the notification
	// then carries its name only.
	Private     bool
	AuthorID    int64
	AudienceIDs []int64
}

// AccessRequestInfo is what the notifications about a request for access to a
// project need.
type AccessRequestInfo struct {
	Status string
	// UserID asked; DeciderIDs are the nearest people who can decide, filled
	// in while the request is pending.
	UserID     int64
	UserName   string
	DeciderIDs []int64
	// ProjectName is for the deciders, and for the person once approved.
	ProjectName string
	Private     bool
	// Role and Days are what was asked for, or what was given.
	Role           string
	Days           int
	Reason         string
	DecisionReason string
	ExpiresAt      time.Time
	Timezone       string
}

// TaskInfo is the part of a work task a notification needs.
type TaskInfo struct {
	Title          string
	ProjectName    string
	Status         string
	AssigneeUserID *int64
	Private        bool
}

// ConversationInfo is the part of a conversation a notification needs.
type ConversationInfo struct {
	UUID           uuid.UUID
	Number         int64
	Subject        string
	AssigneeUserID *int64
	Customer       string
	ChannelType    string
	LastMessage    string
	// DueAt is the nearest open SLA deadline, if any.
	DueAt    *time.Time
	Timezone string
}

// Vars are the content facts of the conversation (content.Vars keys).
func (c ConversationInfo) Vars() map[string]string {
	v := map[string]string{
		"number": strconv.FormatInt(c.Number, 10), "subject": c.Subject,
		"customer": c.Customer, "channel": c.ChannelType, "preview": c.LastMessage,
		"timezone": c.Timezone, "url": conversationURL(c.UUID),
	}
	if c.DueAt != nil {
		v["due"] = c.DueAt.UTC().Format(time.RFC3339)
	}
	if c.AssigneeUserID == nil {
		v["assignable"] = "1"
	}
	return v
}

// DBLookup implements Lookup with sqlc queries.
type DBLookup struct{ Q *db.Queries }

// Conversation loads one conversation of the organization.
func (l DBLookup) Conversation(ctx context.Context, organizationID, conversationID int64) (ConversationInfo, error) {
	c, err := l.Q.NotificationConversationContext(ctx, db.NotificationConversationContextParams{OrganizationID: organizationID, ID: conversationID})
	if err != nil {
		return ConversationInfo{}, err
	}
	info := ConversationInfo{
		UUID: c.Uuid, Number: c.Number, Subject: c.Subject, Customer: c.ContactName,
		ChannelType: c.ChannelType, LastMessage: c.LastMessagePreview, Timezone: c.OrganizationTimezone,
	}
	if c.AssigneeUserID.Valid {
		id := c.AssigneeUserID.Int64
		info.AssigneeUserID = &id
	}
	info.DueAt = nearestDue(c.FirstResponseAt.Valid, c.FirstResponseDueAt, c.NextResponseDueAt, c.ResolutionDueAt)
	return info, nil
}

// SLARecipients loads the leads and managers of a conversation.
func (l DBLookup) SLARecipients(ctx context.Context, organizationID, conversationID int64) (SLARecipients, error) {
	rows, err := l.Q.ListSLARecipients(ctx, db.ListSLARecipientsParams{OrganizationID: organizationID, ConversationID: conversationID})
	var out SLARecipients
	for _, r := range rows {
		if r.Manager {
			out.ManagerIDs = append(out.ManagerIDs, r.UserID)
		} else {
			out.LeadIDs = append(out.LeadIDs, r.UserID)
		}
	}
	return out, err
}

// nearestDue is the earliest deadline still open: first response until it
// happened, then next response and resolution.
func nearestDue(responded bool, first, next, resolution pgtype.Timestamptz) *time.Time {
	var best *time.Time
	consider := func(t pgtype.Timestamptz) {
		if t.Valid && (best == nil || t.Time.Before(*best)) {
			at := t.Time
			best = &at
		}
	}
	if !responded {
		consider(first)
	}
	consider(next)
	consider(resolution)
	return best
}

// UserName returns "Name Surname" or "".
func (l DBLookup) UserName(ctx context.Context, userID int64) string {
	u, err := l.Q.GetUserByID(ctx, userID)
	if err != nil {
		return ""
	}
	if u.Surname != "" {
		return u.Name + " " + u.Surname
	}
	return u.Name
}

// BreakGlass loads one use of break-glass access and who hears about it.
func (l DBLookup) BreakGlass(ctx context.Context, organizationID int64, id uuid.UUID) (BreakGlassInfo, error) {
	b, err := l.Q.WorkBreakGlassNotice(ctx, db.WorkBreakGlassNoticeParams{OrganizationID: organizationID, Uuid: id})
	if err != nil {
		return BreakGlassInfo{}, err
	}
	admins, err := l.Q.WorkAdminUserIDs(ctx, organizationID)
	return BreakGlassInfo{UserID: b.UserID, UserName: b.UserName, Reason: b.Reason, ExpiresAt: b.ExpiresAt.Time, Timezone: b.Timezone, AdminIDs: admins}, err
}

// Alert loads an alarm about suspicious access and who hears about it.
func (l DBLookup) Alert(ctx context.Context, organizationID int64, id uuid.UUID) (AlertInfo, error) {
	a, err := l.Q.WorkAlertNotice(ctx, db.WorkAlertNoticeParams{OrganizationID: organizationID, Uuid: id})
	if err != nil {
		return AlertInfo{}, err
	}
	out := AlertInfo{Rule: a.Rule, UserName: a.UserName, Count: a.EventCount, At: a.CreatedAt.Time, Timezone: a.Timezone}
	if a.LastAt.Valid {
		out.At = a.LastAt.Time
	}
	if a.UserID.Valid {
		out.UserID = &a.UserID.Int64
	}
	out.ReaderIDs, err = l.Q.WorkAuditReaderIDs(ctx, organizationID)
	return out, err
}

// RetentionDue loads the next destruction run (TMS-83).
func (l DBLookup) RetentionDue(ctx context.Context, organizationID int64) (RetentionInfo, error) {
	p, err := l.Q.WorkRetentionNotice(ctx, organizationID)
	if err != nil {
		return RetentionInfo{}, err
	}
	n, err := l.Q.CountWorkRetentionDue(ctx, db.CountWorkRetentionDueParams{
		OrganizationID: organizationID, At: p.NextRunAt, DeletedTaskDays: p.DeletedTaskDays, TimeEntryDays: p.TimeEntryDays,
		AccessRecordDays: p.AccessRecordDays, ChannelMessageDays: p.ChannelMessageDays, DepartedMemberDays: p.DepartedMemberDays,
	})
	if err != nil {
		return RetentionInfo{}, err
	}
	admins, err := l.Q.WorkAdminUserIDs(ctx, organizationID)
	return RetentionInfo{
		At: p.NextRunAt.Time, Timezone: p.Timezone, AdminIDs: admins,
		Count: n.DeletedTasks + n.TaskFiles + n.TimeEntries + n.AccessRecords + n.ChannelMessages + n.DepartedMembers,
	}, err
}

// Destroyed loads the report of a destruction run.
func (l DBLookup) Destroyed(ctx context.Context, organizationID int64, report uuid.UUID) (RetentionInfo, error) {
	r, err := l.Q.WorkDestructionNotice(ctx, db.WorkDestructionNoticeParams{OrganizationID: organizationID, Uuid: report})
	if err != nil {
		return RetentionInfo{}, err
	}
	admins, err := l.Q.WorkAdminUserIDs(ctx, organizationID)
	return RetentionInfo{
		At: r.FinishedAt.Time, Timezone: r.Timezone, AdminIDs: admins,
		Count: r.DeletedTasks + r.TaskFiles + r.TimeEntries + r.AccessRecords + r.ChannelMessages + r.DepartedMembers,
	}, err
}

// AccessReview loads an access review (TMS-88); the zero value when it is gone.
func (l DBLookup) AccessReview(ctx context.Context, organizationID int64, id uuid.UUID) (AccessReviewInfo, error) {
	r, err := l.Q.WorkAccessReviewNotice(ctx, db.WorkAccessReviewNoticeParams{OrganizationID: organizationID, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return AccessReviewInfo{}, nil // it went with its department
	}
	if err != nil {
		return AccessReviewInfo{}, err
	}
	reviewers, err := l.Q.WorkAccessReviewers(ctx, db.WorkAccessReviewersParams{OrganizationID: organizationID, DepartmentID: r.DepartmentID})
	if err != nil {
		return AccessReviewInfo{}, err
	}
	var managers, admins []int64
	for _, u := range reviewers {
		if u.Tier == 1 {
			managers = append(managers, u.UserID)
		} else {
			admins = append(admins, u.UserID)
		}
	}
	// Nobody reviews themselves, so a single manager in the review needs help.
	if len(managers) == 0 || (len(managers) == 1 && slices.Contains(r.People, managers[0])) {
		managers = append(managers, admins...)
	}
	return AccessReviewInfo{Period: r.Period.Time.Format(time.DateOnly), DueAt: r.DueAt.Time, Timezone: r.Timezone, ReviewerIDs: managers}, nil
}

// ChatReview loads a chat review (TMS-64) and who can decide on it.
func (l DBLookup) ChatReview(ctx context.Context, organizationID int64, id uuid.UUID) (ChatReviewInfo, error) {
	r, err := l.Q.WorkChatReviewNotice(ctx, db.WorkChatReviewNoticeParams{OrganizationID: organizationID, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && r.Private {
		return ChatReviewInfo{}, nil
	}
	if err != nil {
		return ChatReviewInfo{}, err
	}
	reviewers, err := l.Q.WorkChatReviewerIDs(ctx, organizationID)
	return ChatReviewInfo{
		Status: r.Status, UserID: r.RequestedBy, UserName: r.UserName, ChannelName: r.ChannelTitle, ExpiresAt: r.ExpiresAt.Time, Timezone: r.Timezone, ReviewerIDs: reviewers,
	}, err
}

func conversationURL(id uuid.UUID) string {
	return "/inbox?c=" + id.String()
}

// consumedEvents are the outbox events this consumer turns into
// notifications. The inbox publishes the plural names (messages.received,
// surveys.responded); the singular CF-6 names are handled too.
var consumedEvents = []string{
	events.ConversationAssigned, events.MessageReceived, events.ConversationMentioned,
	events.TicketAssigned, events.TicketCommented, events.SLAWarning, events.SLABreached,
	events.CompanyHealthDropped, events.CSATSubmitted,
	events.MessagesReceived, events.SurveyResponded,
	events.WorkTaskCreated, events.WorkTaskUpdated,
	events.WorkBreakGlassStarted, events.WorkAlertRaised,
	events.WorkRetentionScheduled, events.WorkRetentionCompleted,
	events.WorkCommentCreated, events.WorkCommentUpdated,
	events.WorkAccessRequestCreated, events.WorkAccessRequestApproved, events.WorkAccessRequestRejected,
	events.WorkAccessReviewCreated, events.WorkMorningSummaryReady, events.WorkTaskOverdue,
	events.WorkChatReviewCreated, events.WorkChatReviewApproved, events.WorkChatReviewRejected,
	events.WorkChannelMessageCreated,
}

// messageWindow coalesces new-message notifications: one per conversation
// and user every few minutes, however many messages the customer sends.
const messageWindow = 5 * time.Minute

// EventConsumer turns helpdesk domain events into per-user notifications
// through the preference matrix. Users never get notified of their own action.
func EventConsumer(svc *notifusecase.Service, lookup Lookup, tasks TaskLookup) eventdispatch.Consumer {
	return eventdispatch.Consumer{
		Name:     ConsumerName,
		Events:   consumedEvents,
		MaxRetry: 8,
		Timeout:  time.Minute,
		Handle: func(ctx context.Context, ev events.Event) error {
			in, err := notifyInput(ctx, lookup, tasks, ev)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil // the conversation is gone; nothing to tell
				}
				return err
			}
			if err := send(ctx, svc, ev, in); err != nil {
				return err
			}
			// A task may be given to one person and mention others at once.
			mentioned, err := notifyDescriptionInput(ctx, lookup, tasks, ev, in)
			if err != nil {
				return err
			}
			return send(ctx, svc, ev, mentioned)
		},
	}
}

// send delivers what an event gave, except to who caused it.
func send(ctx context.Context, svc *notifusecase.Service, ev events.Event, in *notifusecase.NotifyInput) error {
	if in == nil {
		return nil
	}
	if ev.ActorUserID != nil {
		in.UserIDs = without(in.UserIDs, *ev.ActorUserID)
	}
	if len(in.UserIDs) == 0 {
		return nil
	}
	in.OrganizationID = ev.TenantID
	if in.Payload == nil {
		in.Payload = map[string]any{}
	}
	in.Payload["event_id"] = ev.EventID.String()
	if in.DedupeKey == "" {
		in.DedupeKey = ev.EventID.String()
	}
	return svc.NotifyEvent(ctx, *in)
}

func without(ids []int64, drop int64) []int64 {
	out := ids[:0:0]
	for _, id := range ids {
		if id != drop {
			out = append(out, id)
		}
	}
	return out
}

func one(id *int64) []int64 {
	if id == nil {
		return nil
	}
	return []int64{*id}
}

// notifyInput maps an event to recipients and content facts; nil means
// nobody is notified.
func notifyInput(ctx context.Context, lookup Lookup, taskLookup TaskLookup, ev events.Event) (*notifusecase.NotifyInput, error) {
	if ev.TenantID == nil {
		return nil, nil
	}
	org := *ev.TenantID
	if ev.Name == events.WorkTaskCreated || ev.Name == events.WorkTaskUpdated {
		return notifyTaskInput(ctx, org, lookup, taskLookup, ev)
	}
	if ev.Name == events.WorkCommentCreated || ev.Name == events.WorkCommentUpdated {
		return notifyCommentInput(ctx, org, lookup, taskLookup, ev)
	}
	if ev.Name == events.WorkAccessRequestCreated || ev.Name == events.WorkAccessRequestApproved || ev.Name == events.WorkAccessRequestRejected {
		return notifyAccessRequestInput(ctx, org, taskLookup, ev)
	}
	if ev.Name == events.WorkChannelMessageCreated {
		return notifyAnnouncementInput(ctx, org, lookup, taskLookup, ev)
	}
	conv := func(id int64) (ConversationInfo, map[string]string, error) {
		c, err := lookup.Conversation(ctx, org, id)
		if err != nil {
			return c, nil, err
		}
		return c, c.Vars(), nil
	}
	switch ev.Name {
	case events.ConversationAssigned:
		p, err := events.DecodePayload[events.AssignmentPayload](ev)
		if err != nil || p.ConversationID == nil {
			return nil, err
		}
		c, vars, err := conv(*p.ConversationID)
		if err != nil {
			return nil, err
		}
		if ev.ActorUserID != nil {
			vars["actor"] = lookup.UserName(ctx, *ev.ActorUserID)
		}
		return &notifusecase.NotifyInput{Event: ev.Name, UserIDs: one(p.AssigneeUserID), Vars: vars, ActionURL: conversationURL(c.UUID)}, nil
	case events.MessageReceived:
		p, err := events.DecodePayload[events.MessagePayload](ev)
		if err != nil || p.Private || p.Direction == "outbound" {
			return nil, err
		}
		c, vars, err := conv(p.ConversationID)
		if err != nil {
			return nil, err
		}
		if p.Preview != "" {
			vars["preview"] = p.Preview
		}
		return newMessage(c, vars, ev), nil
	case events.MessagesReceived:
		// Inbox event: entity is the conversation, always inbound.
		if ev.EntityID == nil {
			return nil, nil
		}
		c, vars, err := conv(*ev.EntityID)
		if err != nil {
			return nil, err
		}
		return newMessage(c, vars, ev), nil
	case events.ConversationMentioned:
		p, err := events.DecodePayload[events.MentionPayload](ev)
		if err != nil {
			return nil, err
		}
		c, vars, err := conv(p.ConversationID)
		if err != nil {
			return nil, err
		}
		vars["actor"] = lookup.UserName(ctx, p.AuthorUserID)
		vars["preview"] = ""
		return &notifusecase.NotifyInput{Event: ev.Name, UserIDs: without(p.MentionedUserIDs, p.AuthorUserID), Vars: vars, ActionURL: conversationURL(c.UUID)}, nil
	case events.TicketAssigned:
		p, err := events.DecodePayload[events.AssignmentPayload](ev)
		if err != nil || p.TicketID == nil {
			return nil, err
		}
		ticket := "#" + strconv.FormatInt(*p.TicketID, 10)
		vars := map[string]string{"ticket": ticket}
		if ev.ActorUserID != nil {
			vars["actor"] = lookup.UserName(ctx, *ev.ActorUserID)
		}
		return &notifusecase.NotifyInput{Event: ev.Name, UserIDs: one(p.AssigneeUserID), Vars: vars}, nil
	case events.TicketCommented:
		// Ticket followers come with the tickets module; until then nobody
		// but the assignee in ticket.assigned is known.
		return nil, nil
	case events.SLAWarning, events.SLABreached:
		p, err := events.DecodePayload[events.SLAPayload](ev)
		if err != nil {
			return nil, err
		}
		vars := map[string]string{"metric": p.Metric, "due": p.DueAt.UTC().Format(time.RFC3339), "target": fmt.Sprintf("#%d", p.TargetID)}
		action := ""
		recipients := one(p.AssigneeUserID)
		if p.TargetType == "conversation" {
			c, cv, err := conv(p.TargetID)
			if err != nil {
				return nil, err
			}
			for k, v := range cv {
				if k != "due" {
					vars[k] = v
				}
			}
			vars["target"] = "#" + cv["number"]
			action = conversationURL(c.UUID)
			if len(recipients) == 0 {
				recipients = one(c.AssigneeUserID)
			}
			others, err := lookup.SLARecipients(ctx, org, p.TargetID)
			if err != nil {
				return nil, err
			}
			recipients = slaRecipients(ev.Name, recipients, others)
		}
		return &notifusecase.NotifyInput{Event: ev.Name, UserIDs: recipients, Vars: vars, ActionURL: action}, nil
	case events.WorkBreakGlassStarted:
		p, err := events.DecodePayload[events.WorkPayload](ev)
		if err != nil {
			return nil, err
		}
		b, err := lookup.BreakGlass(ctx, org, p.EntityUUID)
		if err != nil {
			return nil, err
		}
		return &notifusecase.NotifyInput{Event: ev.Name, UserIDs: without(b.AdminIDs, b.UserID), ActionURL: workActionURL, Vars: map[string]string{
			"actor": b.UserName, "preview": b.Reason, "end": b.ExpiresAt.UTC().Format(time.RFC3339), "timezone": b.Timezone, "url": workActionURL,
		}}, nil
	case events.WorkAlertRaised:
		p, err := events.DecodePayload[events.WorkPayload](ev)
		if err != nil {
			return nil, err
		}
		a, err := lookup.Alert(ctx, org, p.EntityUUID)
		if err != nil {
			return nil, err
		}
		// The person it is about hears of it only when nobody else would.
		to := a.ReaderIDs
		if a.UserID != nil {
			if others := without(to, *a.UserID); len(others) > 0 {
				to = others
			}
		}
		return &notifusecase.NotifyInput{Event: ev.Name, UserIDs: to, ActionURL: workAlertsURL, Vars: map[string]string{
			"rule": a.Rule, "actor": a.UserName, "count": strconv.FormatInt(a.Count, 10), "at": a.At.UTC().Format(time.RFC3339), "timezone": a.Timezone, "url": workAlertsURL,
		}}, nil
	case events.WorkRetentionScheduled, events.WorkRetentionCompleted:
		p, err := events.DecodePayload[events.WorkPayload](ev)
		if err != nil {
			return nil, err
		}
		var info RetentionInfo
		if ev.Name == events.WorkRetentionScheduled {
			info, err = lookup.RetentionDue(ctx, org)
			if err == nil && info.At.IsZero() {
				return nil, nil // turned off meanwhile
			}
		} else {
			info, err = lookup.Destroyed(ctx, org, p.EntityUUID)
		}
		if err != nil {
			return nil, err
		}
		return &notifusecase.NotifyInput{Event: ev.Name, UserIDs: info.AdminIDs, ActionURL: workRetentionURL, Vars: map[string]string{
			"at": info.At.UTC().Format(time.RFC3339), "timezone": info.Timezone, "count": strconv.FormatInt(info.Count, 10), "url": workRetentionURL,
		}}, nil
	case events.WorkAccessReviewCreated:
		p, err := events.DecodePayload[events.WorkPayload](ev)
		if err != nil {
			return nil, err
		}
		info, err := lookup.AccessReview(ctx, org, p.EntityUUID)
		if err != nil || len(info.ReviewerIDs) == 0 {
			return nil, err
		}
		// One notification per person and quarter, however many reviews.
		return &notifusecase.NotifyInput{
			Event: ev.Name, UserIDs: info.ReviewerIDs, ActionURL: workApprovalsURL, DedupeKey: fmt.Sprintf("%s:%d:%s", ev.Name, org, info.Period),
			Vars: map[string]string{"at": info.DueAt.UTC().Format(time.RFC3339), "timezone": info.Timezone, "url": workApprovalsURL},
		}, nil
	case events.WorkTaskOverdue:
		return notifyOverdueInput(ctx, org, lookup, taskLookup, ev)
	case events.WorkMorningSummaryReady:
		p, err := events.DecodePayload[events.WorkMorningSummaryPayload](ev)
		if err != nil || p.UserID <= 0 {
			return nil, err
		}
		// One a day and person, however often the event comes.
		return &notifusecase.NotifyInput{
			Event: ev.Name, UserIDs: []int64{p.UserID}, ActionURL: workMorningSummaryURL, DedupeKey: ev.Name + ":" + p.SummaryUUID.String(),
			Vars: map[string]string{
				"day": p.Day, "requests": strconv.Itoa(p.Requests), "ready": strconv.Itoa(p.Ready), "attention": strconv.Itoa(p.Attention),
				"pull_requests": strconv.Itoa(p.PullRequests), "approvals": strconv.Itoa(p.Approvals), "url": workMorningSummaryURL,
			},
			Payload: map[string]any{"summary_uuid": p.SummaryUUID.String()},
		}, nil
	case events.WorkChatReviewCreated, events.WorkChatReviewApproved, events.WorkChatReviewRejected:
		p, err := events.DecodePayload[events.WorkPayload](ev)
		if err != nil {
			return nil, err
		}
		c, err := lookup.ChatReview(ctx, org, p.EntityUUID)
		if err != nil || c.Status == "" {
			return nil, err
		}
		in := &notifusecase.NotifyInput{Event: ev.Name, UserIDs: []int64{c.UserID}, ActionURL: workRequestsURL, Vars: map[string]string{"channel": c.ChannelName}}
		switch ev.Name {
		case events.WorkChatReviewCreated:
			if c.Status != "pending" {
				return nil, nil // taken back or decided by now
			}
			in.UserIDs, in.ActionURL, in.Vars["actor"] = without(c.ReviewerIDs, c.UserID), workApprovalsURL, c.UserName
		case events.WorkChatReviewApproved:
			in.Vars["end"], in.Vars["timezone"] = c.ExpiresAt.UTC().Format(time.RFC3339), c.Timezone
		}
		in.Vars["url"] = in.ActionURL
		return in, nil
	case events.CompanyHealthDropped:
		p, err := events.DecodePayload[events.CompanyHealthPayload](ev)
		if err != nil {
			return nil, err
		}
		prev := "—"
		if p.PreviousScore != nil {
			prev = strconv.Itoa(*p.PreviousScore)
		}
		vars := map[string]string{
			"company": p.CompanyName, "score": strconv.Itoa(p.Score),
			"threshold": strconv.Itoa(p.Threshold), "previous": prev, "previous_score": prev,
		}
		return &notifusecase.NotifyInput{Event: ev.Name, UserIDs: one(p.AccountOwnerUserID), Vars: vars,
			ActionURL: "/companies/" + p.CompanyUUID.String(),
			Payload:   map[string]any{"company_uuid": p.CompanyUUID.String(), "score": p.Score}}, nil
	case events.CSATSubmitted:
		p, err := events.DecodePayload[events.CSATPayload](ev)
		if err != nil || p.ConversationID == nil {
			return nil, err
		}
		return csat(conv, *p.ConversationID, p.Rating, p.Comment, ev.Name)
	case events.SurveyResponded:
		// Inbox event: entity is the conversation; only CSAT notifies.
		if ev.EntityID == nil || ev.Payload["kind"] != "csat" {
			return nil, nil
		}
		score, ok := ev.Payload["score"].(float64)
		if !ok {
			return nil, nil
		}
		comment, _ := ev.Payload["comment"].(string)
		return csat(conv, *ev.EntityID, int(score), comment, events.CSATSubmitted)
	}
	return nil, nil
}

// newMessage notifies the assignee of a customer message, at most once per
// conversation every messageWindow.
func newMessage(c ConversationInfo, vars map[string]string, ev events.Event) *notifusecase.NotifyInput {
	window := ev.OccurredAt
	if window.IsZero() {
		window = time.Now()
	}
	bucket := window.UTC().Truncate(messageWindow).Format(time.RFC3339)
	return &notifusecase.NotifyInput{
		Event: events.MessageReceived, UserIDs: one(c.AssigneeUserID), Vars: vars, ActionURL: conversationURL(c.UUID),
		DedupeKey: "message.received:" + c.UUID.String() + ":" + bucket,
	}
}

func csat(conv func(int64) (ConversationInfo, map[string]string, error), conversationID int64, rating int, comment, event string) (*notifusecase.NotifyInput, error) {
	c, vars, err := conv(conversationID)
	if err != nil {
		return nil, err
	}
	vars["rating"] = strconv.Itoa(rating)
	vars["comment"] = comment
	vars["preview"] = ""
	return &notifusecase.NotifyInput{Event: event, UserIDs: one(c.AssigneeUserID), Vars: vars, ActionURL: conversationURL(c.UUID)}, nil
}

const workActionURL = "/work"

// workAlertsURL opens the alarms about suspicious access (TMS-86).
const workAlertsURL = workActionURL + "/audit?tab=alerts"

// workRetentionURL opens the retention periods and reports (TMS-83).
const workRetentionURL = workActionURL + "/privacy?tab=retention"

// notifyOverdueInput tells the managers of a task that it missed its due date
// (CF-297), those who may still see it; once per task and due date.
func notifyOverdueInput(ctx context.Context, org int64, lookup Lookup, taskLookup TaskLookup, ev events.Event) (*notifusecase.NotifyInput, error) {
	p, err := events.DecodePayload[events.WorkTaskOverduePayload](ev)
	if err != nil || taskLookup == nil || len(p.UserIDs) == 0 {
		return nil, err
	}
	info, ok, err := taskLookup.Task(ctx, org, p.TaskUUID)
	if err != nil || !ok {
		return nil, err
	}
	people := make([]int64, 0, len(p.UserIDs))
	for _, user := range p.UserIDs {
		if user <= 0 || slices.Contains(people, user) {
			continue
		}
		see, err := taskLookup.CanView(ctx, org, user, p.TaskUUID)
		if err != nil {
			return nil, err
		}
		if see {
			people = append(people, user)
		}
	}
	if len(people) == 0 {
		return nil, nil
	}
	vars := taskVars(ctx, lookup, info, p.TaskUUID, ev)
	vars["due_date"] = p.DueDate
	return &notifusecase.NotifyInput{
		Event: ev.Name, UserIDs: people, Vars: vars, ActionURL: workTaskURL(p.TaskUUID),
		DedupeKey: ev.Name + ":" + p.TaskUUID.String() + ":" + p.DueDate,
		Payload:   map[string]any{"task_uuid": p.TaskUUID.String()},
	}, nil
}

// workMorningSummaryURL is the page of the morning summary (CF-296).
const workMorningSummaryURL = workActionURL + "/morning-summary"

// Tabs of the approvals page: what waits for a decision, and one's own
// requests (TMS-63).
const (
	workApprovalsURL = "/work/approvals"
	workRequestsURL  = "/work/approvals?tab=mine"
)

// workTaskURL is the page of a task (TMS-29).
func workTaskURL(task uuid.UUID) string { return workActionURL + "/tasks/" + task.String() }

func notifyTaskInput(ctx context.Context, org int64, lookup Lookup, taskLookup TaskLookup, ev events.Event) (*notifusecase.NotifyInput, error) {
	if taskLookup == nil {
		return nil, nil
	}
	p, err := events.DecodePayload[events.WorkPayload](ev)
	if err != nil || p.EntityUUID == uuid.Nil {
		return nil, err
	}
	kind := ""
	switch ev.Name {
	case events.WorkTaskCreated:
		kind = notifusecase.EventWorkTaskAssigned
	case events.WorkTaskUpdated:
		switch {
		case slices.Contains(p.ChangedFields, "assignee"):
			kind = notifusecase.EventWorkTaskAssigned
		case slices.Contains(p.ChangedFields, "status"):
			kind = notifusecase.EventWorkTaskStatusChanged
		default:
			return nil, nil
		}
	default:
		return nil, nil
	}
	info, ok, err := taskLookup.Task(ctx, org, p.EntityUUID)
	if err != nil || !ok {
		return nil, err
	}
	if info.AssigneeUserID == nil || *info.AssigneeUserID <= 0 {
		return nil, nil
	}
	assignee := *info.AssigneeUserID
	if ev.ActorUserID != nil && *ev.ActorUserID == assignee {
		return nil, nil
	}
	canView, err := taskLookup.CanView(ctx, org, assignee, p.EntityUUID)
	if err != nil || !canView {
		return nil, err
	}
	return &notifusecase.NotifyInput{
		Event:     kind,
		UserIDs:   []int64{assignee},
		Vars:      taskVars(ctx, lookup, info, p.EntityUUID, ev),
		ActionURL: workTaskURL(p.EntityUUID),
	}, nil
}

// notifyDescriptionInput tells the people the description of a task mentions
// (TMS-36), except who hears about the same change through first already.
func notifyDescriptionInput(ctx context.Context, lookup Lookup, taskLookup TaskLookup, ev events.Event, first *notifusecase.NotifyInput) (*notifusecase.NotifyInput, error) {
	if taskLookup == nil || ev.TenantID == nil || (ev.Name != events.WorkTaskCreated && ev.Name != events.WorkTaskUpdated) {
		return nil, nil
	}
	p, err := events.DecodePayload[events.WorkPayload](ev)
	if err != nil || len(p.MentionedUserIDs) == 0 {
		return nil, err
	}
	org, people := *ev.TenantID, p.MentionedUserIDs
	if first != nil {
		for _, id := range first.UserIDs {
			people = without(people, id)
		}
	}
	info, ok, err := taskLookup.Task(ctx, org, p.EntityUUID)
	if err != nil || !ok {
		return nil, err
	}
	if people, err = viewers(ctx, org, taskLookup, ev, p.EntityUUID, people); err != nil || len(people) == 0 {
		return nil, err
	}
	return &notifusecase.NotifyInput{
		Event: notifusecase.EventWorkTaskMentioned, UserIDs: people, Vars: taskVars(ctx, lookup, info, p.EntityUUID, ev),
		ActionURL: workTaskURL(p.EntityUUID), DedupeKey: ev.EventID.String() + ":mentioned",
	}, nil
}

// viewers are those of the people who see the task by now, without who caused
// the event.
func viewers(ctx context.Context, org int64, taskLookup TaskLookup, ev events.Event, task uuid.UUID, people []int64) ([]int64, error) {
	var out []int64
	for _, id := range people {
		if ev.ActorUserID != nil && *ev.ActorUserID == id {
			continue
		}
		canView, err := taskLookup.CanView(ctx, org, id, task)
		if err != nil {
			return nil, err
		}
		if canView {
			out = append(out, id)
		}
	}
	return out, nil
}

// notifyCommentInput tells the people a comment mentions (TMS-24). Who cannot
// see the task by now is left out, and nobody is told about a deleted comment.
func notifyCommentInput(ctx context.Context, org int64, lookup Lookup, taskLookup TaskLookup, ev events.Event) (*notifusecase.NotifyInput, error) {
	if taskLookup == nil {
		return nil, nil
	}
	p, err := events.DecodePayload[events.WorkCommentPayload](ev)
	if err != nil || len(p.MentionedUserIDs) == 0 {
		return nil, err
	}
	info, ok, err := taskLookup.Task(ctx, org, p.TaskUUID)
	if err != nil || !ok {
		return nil, err
	}
	text, ok, err := taskLookup.Comment(ctx, org, p.EntityUUID)
	if err != nil || !ok {
		return nil, err
	}
	people, err := viewers(ctx, org, taskLookup, ev, p.TaskUUID, p.MentionedUserIDs)
	if err != nil || len(people) == 0 {
		return nil, err
	}
	vars := taskVars(ctx, lookup, info, p.TaskUUID, ev)
	if !info.Private {
		vars["preview"] = text
	}
	return &notifusecase.NotifyInput{Event: notifusecase.EventWorkTaskMentioned, UserIDs: people, Vars: vars, ActionURL: workTaskURL(p.TaskUUID)}, nil
}

// notifyAccessRequestInput tells the deciders about a new request and the
// person about the decision (TMS-62). The reasons stay out on a private
// project, and a rejection does not name the project.
func notifyAccessRequestInput(ctx context.Context, org int64, lookup TaskLookup, ev events.Event) (*notifusecase.NotifyInput, error) {
	if lookup == nil {
		return nil, nil
	}
	p, err := events.DecodePayload[events.WorkPayload](ev)
	if err != nil {
		return nil, err
	}
	r, ok, err := lookup.AccessRequest(ctx, org, p.EntityUUID)
	if err != nil || !ok {
		return nil, err
	}
	in := &notifusecase.NotifyInput{Event: ev.Name, UserIDs: []int64{r.UserID}, ActionURL: workRequestsURL, Vars: map[string]string{"timezone": r.Timezone}}
	reason := r.DecisionReason
	switch ev.Name {
	case events.WorkAccessRequestCreated:
		if r.Status != "pending" {
			return nil, nil // taken back or decided by now
		}
		in.UserIDs, reason, in.ActionURL = r.DeciderIDs, r.Reason, workApprovalsURL
		in.Vars["actor"], in.Vars["project"], in.Vars["role"], in.Vars["count"] = r.UserName, r.ProjectName, r.Role, strconv.Itoa(r.Days)
	case events.WorkAccessRequestApproved:
		in.Vars["project"], in.Vars["role"], in.Vars["end"] = r.ProjectName, r.Role, r.ExpiresAt.UTC().Format(time.RFC3339)
	}
	in.Vars["url"] = in.ActionURL
	if !r.Private {
		in.Vars["preview"] = reason
	}
	return in, nil
}

// taskVars are the content facts of a task. A private project gives only the
// title away.
func taskVars(ctx context.Context, lookup Lookup, info TaskInfo, task uuid.UUID, ev events.Event) map[string]string {
	vars := map[string]string{
		"title": info.Title,
		"url":   workTaskURL(task),
	}
	if info.Private {
		vars["private"] = "1"
	} else {
		if info.ProjectName != "" {
			vars["project"] = info.ProjectName
		}
		if info.Status != "" {
			vars["status"] = info.Status
		}
		if ev.ActorUserID != nil && lookup != nil {
			if actor := lookup.UserName(ctx, *ev.ActorUserID); actor != "" {
				vars["actor"] = actor
			}
		}
	}
	return vars
}

// notifyAnnouncementInput tells the audience of an announcement channel about a
// new message in it, ahead of ordinary chat (TMS-42).
func notifyAnnouncementInput(ctx context.Context, org int64, lookup Lookup, taskLookup TaskLookup, ev events.Event) (*notifusecase.NotifyInput, error) {
	if taskLookup == nil {
		return nil, nil
	}
	p, err := events.DecodePayload[events.WorkPayload](ev)
	if err != nil || p.MessageUUID == nil {
		return nil, err
	}
	a, ok, err := taskLookup.Announcement(ctx, org, p.EntityUUID, *p.MessageUUID)
	if err != nil || !ok {
		return nil, err
	}
	people := without(a.AudienceIDs, a.AuthorID)
	if len(people) == 0 {
		return nil, nil
	}
	url := workActionURL + "/channels?channel=" + p.EntityUUID.String()
	vars := map[string]string{"title": a.Channel, "url": url, "actor": lookup.UserName(ctx, a.AuthorID)}
	if a.Private {
		vars["private"] = "1"
	} else {
		vars["preview"] = a.Body
	}
	return &notifusecase.NotifyInput{Event: notifusecase.EventWorkAnnouncement, UserIDs: people, Vars: vars, ActionURL: url}, nil
}

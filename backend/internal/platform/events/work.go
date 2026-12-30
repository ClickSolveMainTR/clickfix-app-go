package events

import "github.com/google/uuid"

// Work management (TMS) domain events. changed_fields of work.task.updated
// (TMS-22) names title, description, status, priority, labels, assignee, parent,
// start_date and due_date. A dependency (TMS-23) is an event for each of its
// tasks: blocked_by on the one that waits, blocks on the other. Dispatching to
// a department or withdrawing it (TMS-61) is dispatches. A deleted task's subtasks get an event each. Tasks
// that move to other items with work.config.updated or a new owner department
// (work.project.updated) get none of their own.
const (
	WorkTaskCreated = "work.task.created"
	WorkTaskUpdated = "work.task.updated"
	WorkTaskDeleted = "work.task.deleted"
)

// WorkTaskExternal (TMS-28): something outside of the module happened to a task.
// The integration that hears of it writes the event; automations react to it.
const WorkTaskExternal = "work.task.external"

// Monitor events (TMS-58): a monitor of a project environment went down or came
// back. The entity is the link of the monitor to the environment.
const (
	WorkMonitorDown = "work.monitor.down"
	WorkMonitorUp   = "work.monitor.up"
)

// Automation rule events (TMS-28): the entity is the rule.
const (
	WorkAutomationCreated = "work.automation.created"
	WorkAutomationUpdated = "work.automation.updated"
	WorkAutomationDeleted = "work.automation.deleted"
)

// Request events (TMS-46): the entity is the conversation that became a request
// of a project. changed_fields of an update names project, status and category.
// A status that only follows the conversation has no event here, nor has a
// merge or split that takes the project along: see conversations.*.
const (
	WorkRequestCreated = "work.request.created"
	WorkRequestUpdated = "work.request.updated"
	WorkRequestRemoved = "work.request.removed"
	// WorkRequestWaiting and WorkRequestRejected (TMS-50): the conversation is
	// no request; it came into the waiting box of a project, or was turned down.
	WorkRequestWaiting  = "work.request.waiting"
	WorkRequestRejected = "work.request.rejected"
)

// Comment events (TMS-24): the entity is the comment.
const (
	WorkCommentCreated = "work.comment.created"
	WorkCommentUpdated = "work.comment.updated"
	WorkCommentDeleted = "work.comment.deleted"
)

// Attachment events (TMS-25): the entity is the file. A quarantined one did
// not pass the security scan and cannot be read.
const (
	WorkAttachmentCreated     = "work.attachment.created"
	WorkAttachmentQuarantined = "work.attachment.quarantined"
	WorkAttachmentDeleted     = "work.attachment.deleted"
)

// Milestone events (TMS-33): the entity is the milestone. A task that changes
// milestones writes work.task.updated with "milestone".
const (
	// Goal events (TMS-34): the entity is the goal. Linking and unlinking is an
	// update with "tasks" or "milestones".
	WorkGoalCreated = "work.goal.created"
	WorkGoalUpdated = "work.goal.updated"
	WorkGoalDeleted = "work.goal.deleted"

	WorkMilestoneCreated = "work.milestone.created"
	WorkMilestoneUpdated = "work.milestone.updated"
	WorkMilestoneDeleted = "work.milestone.deleted"
)

// Page events (TMS-38): the entity is a page of a department or project wiki.
// Personal notes have none. Deleting and restoring cover the pages below.
const (
	WorkPageCreated  = "work.page.created"
	WorkPageUpdated  = "work.page.updated"
	WorkPageDeleted  = "work.page.deleted"
	WorkPageRestored = "work.page.restored"
)

// Sprint events (TMS-32): the entity is the sprint. Tasks that change sprints
// also write work.task.updated with "sprint".
const (
	WorkSprintCreated = "work.sprint.created"
	WorkSprintUpdated = "work.sprint.updated"
	WorkSprintDeleted = "work.sprint.deleted"
	WorkSprintStarted = "work.sprint.started"
	WorkSprintClosed  = "work.sprint.closed"
)

// Time tracking events (TMS-31): the entity is the time entry.
const (
	WorkTimeEntryCreated = "work.time_entry.created"
	WorkTimeEntryUpdated = "work.time_entry.updated"
	WorkTimeEntryDeleted = "work.time_entry.deleted"
)

// Team and department structure events (TMS-4). work.team.updated with
// "department" or "parent" in changed_fields covers the team's whole branch:
// its sub-teams move with it and get no event of their own.
const (
	WorkTeamCreated             = "work.team.created"
	WorkTeamUpdated             = "work.team.updated"
	WorkTeamDeleted             = "work.team.deleted"
	WorkTeamMemberSet           = "work.team.member_set"
	WorkTeamMemberRemoved       = "work.team.member_removed"
	WorkDepartmentDeleted       = "work.department.deleted"
	WorkDepartmentMemberAdded   = "work.department.member_added"
	WorkDepartmentMemberRemoved = "work.department.member_removed"
)

// Project events (TMS-20). changed_fields of work.project.updated also names
// "departments", "environments" and "customers" (TMS-45).
const (
	WorkProjectCreated       = "work.project.created"
	WorkProjectUpdated       = "work.project.updated"
	WorkProjectArchived      = "work.project.archived"
	WorkProjectUnarchived    = "work.project.unarchived"
	WorkProjectMemberSet     = "work.project.member_set"
	WorkProjectMemberRemoved = "work.project.member_removed"
)

// Role events (TMS-8): the entity is the organization, department or team the
// role is on. Everything below it is affected too.
const (
	WorkRoleGranted = "work.role.granted"
	WorkRoleRevoked = "work.role.revoked"
)

// Custom role events (TMS-9): the entity is the role itself. An update that
// names "permissions" changes what everybody with the role can do.
const (
	WorkCustomRoleCreated = "work.custom_role.created"
	WorkCustomRoleUpdated = "work.custom_role.updated"
	WorkCustomRoleDeleted = "work.custom_role.deleted"
)

// Break-glass events (TMS-13): the entity is one use of the access. While it is
// open the person manages everything but the private projects.
const (
	WorkBreakGlassStarted = "work.break_glass.started"
	WorkBreakGlassRevoked = "work.break_glass.revoked"
	WorkBreakGlassExpired = "work.break_glass.expired"
)

// Alarm events (TMS-86): the entity is the alarm. raised has no actor, and the
// payload does not say whom it is about. For alert_rule.updated the entity is
// the organization, and changed_fields names the rule.
const (
	WorkAlertRaised       = "work.alert.raised"
	WorkAlertAcknowledged = "work.alert.acknowledged"
	WorkAlertRuleUpdated  = "work.alert_rule.updated"
)

// Retention events (TMS-83). updated names the changed periods and scheduled
// announces the next run: their entity is the organization. For completed it
// is the report. The last two have no actor.
const (
	WorkRetentionUpdated   = "work.retention.updated"
	WorkRetentionScheduled = "work.retention.scheduled"
	WorkRetentionCompleted = "work.retention.completed"
)

// Access request events (TMS-62): the entity is the request. An approval also
// writes work.project.member_set for the project.
const (
	WorkAccessRequestCreated   = "work.access_request.created"
	WorkAccessRequestApproved  = "work.access_request.approved"
	WorkAccessRequestRejected  = "work.access_request.rejected"
	WorkAccessRequestCancelled = "work.access_request.cancelled"
)

// Access review events (TMS-88): the entity is the review, and for
// settings_updated the organization. created has no actor.
const (
	WorkAccessReviewCreated         = "work.access_review.created"
	WorkAccessReviewReviewed        = "work.access_review.reviewed"
	WorkAccessReviewCompleted       = "work.access_review.completed"
	WorkAccessReviewSettingsUpdated = "work.access_review.settings_updated"
)

// WorkMorningSummaryReady (CF-296) tells one person that the morning summary
// of their organization has something for them. It has no actor; its entity
// is the summary and its payload only counts, worked out with the person's own
// access when the summary was made.
const WorkMorningSummaryReady = "work.morning_summary.ready"

// WorkMorningSummaryPayload: work.morning_summary.ready.
type WorkMorningSummaryPayload struct {
	SummaryUUID uuid.UUID `json:"summary_uuid"`
	UserID      int64     `json:"user_id"`
	Day         string    `json:"day"`
	// Requests came at night; Ready have a pre-analysis; Attention have one
	// that failed or left questions; PullRequests are on their tasks;
	// Approvals wait for the person.
	Requests     int `json:"requests"`
	Ready        int `json:"ready"`
	Attention    int `json:"attention"`
	PullRequests int `json:"pull_requests"`
	Approvals    int `json:"approvals"`
}

// WorkTaskOverdue (CF-297) tells the managers of a project at once that a
// task missed its due date, when the organization turned it on. It has no
// actor; its entity is the task. UserIDs are the managers who could see the
// task when it was found; the notification checks it again.
const WorkTaskOverdue = "work.task.overdue"

// WorkTaskOverduePayload: work.task.overdue.
type WorkTaskOverduePayload struct {
	TaskUUID uuid.UUID `json:"task_uuid"`
	DueDate  string    `json:"due_date"`
	UserIDs  []int64   `json:"user_ids"`
}

// Chat review events (TMS-64): the entity is the review. Reading is no event;
// it is in the audit log only.
const (
	WorkChatReviewCreated   = "work.chat_review.created"
	WorkChatReviewApproved  = "work.chat_review.approved"
	WorkChatReviewRejected  = "work.chat_review.rejected"
	WorkChatReviewCancelled = "work.chat_review.cancelled"
	WorkChatReviewRevoked   = "work.chat_review.revoked"
)

// MCP approval events (TMS-66, TMS-70): the entity is the approval. requested
// is written when an MCP connection asks, used when a sensitive tool ran with
// its approval.
const (
	WorkMCPApprovalRequested = "work.mcp_approval.requested"
	WorkMCPApprovalApproved  = "work.mcp_approval.approved"
	WorkMCPApprovalRejected  = "work.mcp_approval.rejected"
	WorkMCPApprovalUsed      = "work.mcp_approval.used"
)

// WorkConfigUpdated (TMS-21): the entity is the organization, department or
// project whose set changed, and changed_fields names the kind (status, label,
// priority, request_status, request_category). Everything below it that inherits the set is affected too.
const WorkConfigUpdated = "work.config.updated"

// Portal account events (TMS-44). An account that goes with its deleted or
// erased contact gets no event of its own.
const (
	WorkPortalAccountCreated = "work.portal_account.created"
	WorkPortalAccountUpdated = "work.portal_account.updated"
	WorkPortalAccountDeleted = "work.portal_account.deleted"
)

// Privacy notice events (TMS-82): the entity is the published version. A
// customer's reading has no actor.
const (
	WorkPrivacyNoticePublished = "work.privacy_notice.published"
	WorkPrivacyNoticeRead      = "work.privacy_notice.read"
)

// Data subject request events of employees (TMS-84): the entity is the
// request; who it is about is not in the payload. completed and cancelled have
// no actor.
const (
	WorkSubjectRequestCreated   = "work.subject_request.created"
	WorkSubjectRequestCompleted = "work.subject_request.completed"
	WorkSubjectRequestCancelled = "work.subject_request.cancelled"
)

// Channel events (TMS-39): EntityUUID is the channel (thread) UUID; MessageUUID
// is set for message_created/updated/deleted. Identifiers only, never content.
const (
	WorkChannelCreated        = "work.channel.created"
	WorkChannelMessageCreated = "work.channel.message_created"
	WorkChannelMessageUpdated = "work.channel.message_updated"
	WorkChannelMessageDeleted = "work.channel.message_deleted"
)

// WorkCommentPayload: work.comment.*. ChangedFields names body and mentions.
// MentionedUserIDs are the people to tell: on an update only those who were
// not mentioned before. The text is never in it.
type WorkCommentPayload struct {
	EntityUUID       uuid.UUID `json:"entity_uuid"`
	TaskUUID         uuid.UUID `json:"task_uuid"`
	ChangedFields    []string  `json:"changed_fields,omitempty"`
	MentionedUserIDs []int64   `json:"mentioned_user_ids,omitempty"`
}

// WorkAttachmentPayload: work.attachment.*. The name of the file is never in it.
type WorkAttachmentPayload struct {
	EntityUUID uuid.UUID `json:"entity_uuid"`
	TaskUUID   uuid.UUID `json:"task_uuid"`
}

// WorkPayload: work.task.* and work.request.*. ChangedFields carries only
// field names, never values.
type WorkPayload struct {
	EntityUUID    uuid.UUID  `json:"entity_uuid"`
	MessageUUID   *uuid.UUID `json:"message_uuid,omitempty"`
	ChangedFields []string   `json:"changed_fields,omitempty"`
	// AddedLabelUUIDs are the labels a task just got: automations (TMS-28)
	// cannot tell that from the task itself.
	AddedLabelUUIDs []uuid.UUID `json:"added_label_uuids,omitempty"`
	// MentionedUserIDs are the people the description mentions and who are to be
	// told: on an update only those who were not mentioned before (TMS-36).
	MentionedUserIDs []int64 `json:"mentioned_user_ids,omitempty"`
	// AutomationTrace are the rules that led to the change. It keeps rules from
	// starting one another without end.
	AutomationTrace []string `json:"_automation_trace,omitempty"`
}

// WorkExternalPayload: work.task.external. Source is the system, such as
// github, and Name what happened there, such as pull_request.merged.
type WorkExternalPayload struct {
	EntityUUID uuid.UUID `json:"entity_uuid"`
	Source     string    `json:"source"`
	Name       string    `json:"name"`
}

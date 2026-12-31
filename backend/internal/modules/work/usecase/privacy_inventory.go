package usecase

import "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"

// Purposes and legal bases of the inventory; the texts are in work.json.
const (
	purposeWork     = "work"
	purposeTime     = "time"
	purposeAccess   = "access"
	purposePortal   = "portal"
	purposeChat     = "chat"
	purposeSecurity = "security"
	purposeNotice   = "notice"

	basisContract   = "contract"
	basisInterest   = "legitimate_interest"
	basisObligation = "legal_obligation"
)

var (
	employees = []string{model.PrivacyEmployee}
	customers = []string{model.PrivacyCustomer}
	everybody = []string{model.PrivacyEmployee, model.PrivacyCustomer}
)

// privacyInventory lists the personal data of every table of the module and of
// the shared tables it writes to (TMS-82). Free text counts as personal data
// of whoever it may name. A test compares it with the database: a new work_
// table goes here or into withoutPersonalData.
var privacyInventory = []model.PrivacyInventoryItem{
	{Table: "work_projects", Columns: []string{"description", "created_by"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_project_members", Columns: []string{"user_id", "role", "added_by"}, Subjects: employees, Purpose: purposeAccess, LegalBasis: basisInterest},
	{Table: "work_tasks", Columns: []string{"title", "description", "assignee_user_id", "created_by"}, Subjects: everybody, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_task_mentions", Columns: []string{"user_id"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_task_drafts", Columns: []string{"state"}, Subjects: everybody, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_task_dispatches", Columns: []string{"dispatched_by", "ended_by"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_task_views", Columns: []string{"owner_user_id", "name", "filters"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_comments", Columns: []string{"author_user_id", "body"}, Subjects: everybody, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_comment_edits", Columns: []string{"previous_body"}, Subjects: everybody, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_comment_mentions", Columns: []string{"user_id"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "attachments", Columns: []string{"uploaded_by", "filename", "object_key", "thumb_key"}, Subjects: everybody, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_requests", Columns: []string{"conversation_id", "linked_by"}, Subjects: everybody, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_waiting_requests", Columns: []string{"conversation_id"}, Subjects: customers, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_request_tasks", Columns: []string{"conversation_id"}, Subjects: customers, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_outage_settings", Columns: []string{"contact_id"}, Subjects: customers, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_goals", Columns: []string{"name", "description", "created_by"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_pages", Columns: []string{"owner_user_id", "title", "body", "created_by"}, Subjects: everybody, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_page_versions", Columns: []string{"title", "body", "saved_by"}, Subjects: everybody, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_page_drafts", Columns: []string{"state"}, Subjects: everybody, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_milestones", Columns: []string{"name", "description", "created_by"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_sprints", Columns: []string{"name", "goal", "created_by"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "automation_rules", Columns: []string{"name", "actions", "conditions", "created_by"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_time_entries", Columns: []string{"user_id", "started_at", "ended_at", "note"}, Subjects: employees, Purpose: purposeTime, LegalBasis: basisContract},
	{Table: "internal_threads", Columns: []string{"title", "created_by"}, Subjects: employees, Purpose: purposeChat, LegalBasis: basisInterest},
	{Table: "internal_messages", Columns: []string{"sender_id", "body"}, Subjects: everybody, Purpose: purposeChat, LegalBasis: basisInterest},
	{Table: "work_channel_reads", Columns: []string{"user_id", "last_read_at"}, Subjects: employees, Purpose: purposeChat, LegalBasis: basisInterest},
	{Table: "work_relation_tuples", Columns: []string{"subject_id"}, Subjects: employees, Purpose: purposeAccess, LegalBasis: basisInterest},
	{Table: "work_roles", Columns: []string{"created_by"}, Subjects: employees, Purpose: purposeAccess, LegalBasis: basisInterest},
	{Table: "work_access_requests", Columns: []string{"user_id", "reason", "decided_by", "decision_reason"}, Subjects: employees, Purpose: purposeAccess, LegalBasis: basisInterest},
	{Table: "work_access_review_people", Columns: []string{"user_id", "reviewed_at", "reviewed_by"}, Subjects: employees, Purpose: purposeAccess, LegalBasis: basisInterest},
	{Table: "contacts", Columns: []string{"name", "email", "phone", "merged_into_id"}, Subjects: customers, Purpose: purposePortal, LegalBasis: basisContract},
	{Table: "work_portal_accounts", Columns: []string{"contact_id", "email", "last_login_at", "created_by"}, Subjects: everybody, Purpose: purposePortal, LegalBasis: basisContract},
	{Table: "work_portal_codes", Columns: []string{"account_id", "code_hash"}, Subjects: customers, Purpose: purposePortal, LegalBasis: basisContract},
	{Table: "work_portal_sessions", Columns: []string{"account_id", "token_hash"}, Subjects: customers, Purpose: purposePortal, LegalBasis: basisContract},
	{Table: "work_project_customers", Columns: []string{"email", "account_id", "accepted_at", "invited_by"}, Subjects: everybody, Purpose: purposePortal, LegalBasis: basisContract},
	{Table: "work_break_glass", Columns: []string{"user_id", "reason", "revoked_by"}, Subjects: employees, Purpose: purposeSecurity, LegalBasis: basisInterest},
	{Table: "work_chat_reviews", Columns: []string{"requested_by", "reason", "decided_by", "decision_reason", "revoked_by"}, Subjects: employees, Purpose: purposeSecurity, LegalBasis: basisInterest},
	{Table: "work_mcp_approvals", Columns: []string{"requested_by", "arguments", "decided_by", "decision_reason"}, Subjects: employees, Purpose: purposeSecurity, LegalBasis: basisInterest},
	{Table: "work_departures", Columns: []string{"user_id", "left_at", "anonymized_at"}, Subjects: employees, Purpose: purposeSecurity, LegalBasis: basisObligation},
	{Table: "work_alerts", Columns: []string{"actor_id", "acknowledged_by"}, Subjects: everybody, Purpose: purposeSecurity, LegalBasis: basisInterest},
	{Table: "work_audit_events", Columns: []string{"actor_id", "impersonator_user_uuid", "payload"}, Subjects: everybody, Purpose: purposeSecurity, LegalBasis: basisInterest},
	{Table: "work_privacy_notices", Columns: []string{"published_by"}, Subjects: employees, Purpose: purposeNotice, LegalBasis: basisObligation},
	{Table: "data_subject_requests", Columns: []string{"contact_id", "user_id", "received_on", "requested_by"}, Subjects: everybody, Purpose: purposeNotice, LegalBasis: basisObligation},
	{Table: "work_code_settings", Columns: []string{"updated_by"}, Subjects: employees, Purpose: purposeSecurity, LegalBasis: basisInterest},
	{Table: "work_code_repositories", Columns: []string{"created_by"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_code_modules", Columns: []string{"owners"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_task_code_modules", Columns: []string{"set_by"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_request_code_modules", Columns: []string{"set_by"}, Subjects: employees, Purpose: purposeWork, LegalBasis: basisInterest},
	// CF-293: the pre-analysis is written from what customers wrote.
	{Table: "work_pre_analysis_settings", Columns: []string{"updated_by"}, Subjects: employees, Purpose: purposeSecurity, LegalBasis: basisInterest},
	{Table: "work_pre_analyses", Columns: []string{"summary", "acceptance", "questions", "edited_by"}, Subjects: everybody, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_morning_summary_settings", Columns: []string{"updated_by"}, Subjects: employees, Purpose: purposeSecurity, LegalBasis: basisInterest},
	{Table: "work_night_agent_settings", Columns: []string{"updated_by"}, Subjects: employees, Purpose: purposeSecurity, LegalBasis: basisInterest},
	{Table: "work_night_agent_runs", Columns: []string{"summary", "tests"}, Subjects: everybody, Purpose: purposeWork, LegalBasis: basisInterest},
	{Table: "work_overdue_settings", Columns: []string{"updated_by"}, Subjects: employees, Purpose: purposeSecurity, LegalBasis: basisInterest},
	{Table: "work_privacy_reads", Columns: []string{"user_id", "contact_id", "read_at"}, Subjects: everybody, Purpose: purposeNotice, LegalBasis: basisObligation},
}

var withoutPersonalData = []string{
	"work_access_review_settings", "work_access_reviews", "work_morning_summaries", "work_task_overdue_notices",
	"work_ai_settings", "work_alert_cursors", "work_alert_rules", "work_audit_heads", "work_authz_versions", "work_channels", "work_config_items", "work_config_sets", "work_task_sources", "work_task_git_links",
	"work_department_settings", "work_destruction_reports", "work_goal_milestones", "work_goal_tasks", "work_private_projects", "work_project_departments",
	"work_environment_monitors", "work_monitor_events", "work_monitor_outages", "work_uptime_webhooks", "work_git_repositories", "work_mailboxes", "work_project_environments", "work_request_targets", "work_report_daily", "work_retention_policies", "work_sprint_log", "work_task_dependencies", "work_task_labels",
}

// PrivacyInventory returns the personal data inventory of the module.
func PrivacyInventory() model.PrivacyInventory {
	return model.PrivacyInventory{Items: privacyInventory, WithoutPersonalData: withoutPersonalData}
}

package demoseed

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/password"
)

func TestGeneratePasswordPassesPolicy(t *testing.T) {
	for range 50 {
		p, err := GeneratePassword()
		if err != nil {
			t.Fatal(err)
		}
		if err := password.ValidatePassword(p); err != nil {
			t.Fatalf("%q: %v", p, err)
		}
	}
}

func TestFixturesAreFictional(t *testing.T) {
	for _, c := range demoCompanies {
		if !strings.Contains(c.domain, ".example.") {
			t.Errorf("company %s uses a real-looking domain %s", c.name, c.domain)
		}
	}
	if !strings.HasSuffix(AgentDomain, ".example.com") {
		t.Errorf("agent domain %s is not an example domain", AgentDomain)
	}
	for _, p := range demoProjects {
		if len(p.members) == 0 || p.members[0].role != "manager" {
			t.Errorf("project %s must start with a manager", p.key)
		}
		for _, e := range p.environments {
			if e.url != "" && !strings.HasSuffix(e.url, ".example.com") {
				t.Errorf("project %s uses a real-looking address %s", p.key, e.url)
			}
		}
	}
	for i, s := range scenarios {
		if len(s.msgs) == 0 || strings.HasPrefix(s.msgs[0], "#") {
			t.Errorf("scenario %d must start with a customer message", i)
		}
	}
}

// TestRunIsIdempotent seeds twice and expects the same demo content, the
// rotated password and untouched knowledge history.
func TestRunIsIdempotent(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	type counts struct {
		conversations, messages, contacts, members, published, versions                                    int
		ratings, views, notes, analytics, invalidNotes                                                     int
		appointments, appointmentTypes, appointmentMonths                                                  int
		departments, directMembers, teamDepth                                                              int
		projects, archivedProjects, projectMembers, projectTuples                                          int
		environments, portalAccounts, projectCustomers                                                     int
		labels, projectStatuses, workDefaults, auditEvents                                                 int
		tasks, subtasks, taskLabels, dependencies, dispatches, breakGlass, accessRequests                  int
		comments, commentMentions, commentEdits, taskViews, automations, requests, mailboxes, requestTasks int
		privacyNotices, privacyReads, subjectRequests, alerts, openAlerts                                  int
		retentionPolicies, destructionReports, openReviews, completedReviews                               int
		pendingChatReviews, endedChatReviews, pendingMCPApprovals                                          int
		activeSprints, sprintTasks, timeEntries, monitorLinks                                              int
		slaMet, slaBreached                                                                                int
		pages, pageVersions                                                                                int
		projectsWithoutReport, reportedTasks                                                               int
	}
	read := func() counts {
		var c counts
		err := pool.QueryRow(ctx, `
			WITH o AS (SELECT id FROM organizations WHERE slug = $1)
			SELECT (SELECT count(*) FROM conversations WHERE organization_id = o.id),
			       (SELECT count(*) FROM messages WHERE organization_id = o.id),
			       (SELECT count(*) FROM contacts WHERE organization_id = o.id),
			       (SELECT count(*) FROM organization_members WHERE organization_id = o.id),
			       (SELECT count(*) FROM knowledge_articles WHERE organization_id = o.id AND published_version IS NOT NULL),
			       (SELECT count(*) FROM knowledge_article_versions WHERE organization_id = o.id),
			       (SELECT count(*) FROM conversation_ratings WHERE organization_id = o.id),
			       (SELECT count(*) FROM conversation_views WHERE organization_id = o.id),
			       (SELECT count(*) FROM messages WHERE organization_id = o.id AND private AND direction = 'internal' AND sender_type = 'agent'),
			       (SELECT count(*) FROM analytics_conversations WHERE organization_id = o.id),
			       (SELECT count(*) FROM messages WHERE organization_id = o.id AND (content LIKE '#%' OR (kind = 'note' AND (NOT private OR direction <> 'internal' OR sender_type <> 'agent')))),
			       (SELECT count(*) FROM appointments WHERE organization_id = o.id),
			       (SELECT count(*) FROM appointment_types WHERE organization_id = o.id),
			       (SELECT count(DISTINCT date_trunc('month', starts_at AT TIME ZONE 'Europe/Istanbul')) FROM appointments WHERE organization_id = o.id),
			       (SELECT count(*) FROM departments WHERE organization_id = o.id),
			       (SELECT count(*) FROM department_members WHERE organization_id = o.id),
			       (WITH RECURSIVE tree AS (
			           SELECT t.id, 1 AS lvl FROM teams t WHERE t.organization_id = (SELECT id FROM organizations WHERE slug = $1) AND t.parent_id IS NULL
			           UNION ALL SELECT c.id, tree.lvl + 1 FROM teams c JOIN tree ON c.parent_id = tree.id WHERE c.organization_id IS NOT NULL
			       ) SELECT max(lvl) FROM tree),
			       (SELECT count(*) FROM work_projects WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_projects WHERE organization_id = o.id AND archived_at IS NOT NULL),
			       (SELECT count(*) FROM work_project_members WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_project_members m JOIN work_relation_tuples w ON w.organization_id = m.organization_id
			          AND w.object_type = 'project' AND w.object_id = m.project_id AND w.relation = m.role
			          AND w.subject_type = 'user' AND w.subject_id = m.user_id WHERE m.organization_id = o.id),
			       (SELECT count(*) FROM work_project_environments WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_portal_accounts WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_project_customers WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_config_items WHERE organization_id = o.id AND kind = 'label'),
			       (SELECT count(*) FROM work_config_items i JOIN work_config_sets c ON c.id = i.set_id WHERE c.organization_id = o.id AND c.project_id IS NOT NULL),
			       (SELECT count(*) FROM work_config_items i JOIN work_config_sets c ON c.id = i.set_id WHERE c.organization_id = o.id AND c.project_id IS NULL AND i.kind <> 'label'),
			       (SELECT count(*) FROM work_audit_events WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_tasks WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_tasks WHERE organization_id = o.id AND parent_id IS NOT NULL),
			       (SELECT count(*) FROM work_task_labels WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_task_dependencies WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_task_dispatches WHERE organization_id = o.id AND ended_at IS NULL),
			       (SELECT count(*) FROM work_break_glass WHERE organization_id = o.id AND revoked_at IS NOT NULL),
			       (SELECT count(DISTINCT status) FROM work_access_requests WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_comments WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_comment_mentions WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_comment_edits WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_task_views WHERE organization_id = o.id),
			       (SELECT count(*) FROM automation_rules WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_requests r JOIN work_portal_visible_requests v ON v.conversation_id = r.conversation_id JOIN work_portal_accounts a ON a.id = v.account_id AND a.role = 'all' WHERE r.organization_id = o.id),
			       (SELECT count(*) FROM work_mailboxes WHERE organization_id = o.id AND project_id IS NOT NULL),
			       (SELECT count(*) FROM work_request_tasks WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_privacy_notices WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_privacy_reads WHERE organization_id = o.id),
			       (SELECT count(*) FROM data_subject_requests WHERE organization_id = o.id AND user_id IS NOT NULL),
			       (SELECT count(*) FROM work_alerts WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_alerts WHERE organization_id = o.id AND acknowledged_at IS NULL),
			       (SELECT count(*) FROM work_retention_policies WHERE organization_id = o.id AND next_run_at > now()),
			       (SELECT count(*) FROM work_destruction_reports WHERE organization_id = o.id AND finished_at < now()),
			       (SELECT count(DISTINCT review_id) FROM work_access_review_people WHERE organization_id = o.id AND reviewed_at IS NULL),
			       (SELECT count(DISTINCT review_id) FROM work_access_review_people WHERE organization_id = o.id AND reviewed_at IS NOT NULL),
			       (SELECT count(*) FROM work_chat_reviews WHERE organization_id = o.id AND status = 'pending'),
			       (SELECT count(*) FROM work_chat_reviews WHERE organization_id = o.id AND revoked_at IS NOT NULL),
			       (SELECT count(*) FROM work_mcp_approvals WHERE organization_id = o.id AND status = 'pending'),
			       (SELECT count(*) FROM work_sprints WHERE organization_id = o.id AND status = 'active'),
			       (SELECT count(*) FROM work_tasks WHERE organization_id = o.id AND sprint_id IS NOT NULL AND story_points > 0),
			       (SELECT count(*) FROM work_time_entries WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_environment_monitors WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_pages WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_page_versions WHERE organization_id = o.id),
			       (SELECT count(*) FROM work_projects p WHERE p.organization_id = o.id AND p.archived_at IS NULL
			          AND (SELECT count(*) FROM work_report_daily r WHERE r.organization_id = o.id AND r.project_id = p.id) <> 5 * 14),
			       (SELECT sum(tasks) FROM work_report_daily WHERE organization_id = o.id AND day = (SELECT max(day) FROM work_report_daily WHERE organization_id = o.id))::bigint,
			       (SELECT count(*) FROM work_requests r JOIN conversation_sla_metrics m ON m.conversation_id = r.conversation_id WHERE r.organization_id = o.id AND m.breached_at IS NULL AND m.completed_at IS NOT NULL),
			       (SELECT count(*) FROM work_requests r JOIN conversation_sla_metrics m ON m.conversation_id = r.conversation_id WHERE r.organization_id = o.id AND m.breached_at IS NOT NULL)
			FROM o`, OrgSlug).Scan(&c.conversations, &c.messages, &c.contacts, &c.members, &c.published, &c.versions, &c.ratings, &c.views, &c.notes, &c.analytics, &c.invalidNotes, &c.appointments, &c.appointmentTypes, &c.appointmentMonths, &c.departments, &c.directMembers, &c.teamDepth, &c.projects, &c.archivedProjects, &c.projectMembers, &c.projectTuples, &c.environments, &c.portalAccounts, &c.projectCustomers, &c.labels, &c.projectStatuses, &c.workDefaults, &c.auditEvents, &c.tasks, &c.subtasks, &c.taskLabels, &c.dependencies, &c.dispatches, &c.breakGlass, &c.accessRequests, &c.comments, &c.commentMentions, &c.commentEdits, &c.taskViews, &c.automations, &c.requests, &c.mailboxes, &c.requestTasks, &c.privacyNotices, &c.privacyReads, &c.subjectRequests, &c.alerts, &c.openAlerts, &c.retentionPolicies, &c.destructionReports, &c.openReviews, &c.completedReviews, &c.pendingChatReviews, &c.endedChatReviews, &c.pendingMCPApprovals, &c.activeSprints, &c.sprintTasks, &c.timeEntries, &c.monitorLinks, &c.pages, &c.pageVersions, &c.projectsWithoutReport, &c.reportedTasks, &c.slaMet, &c.slaBreached)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	accessVersion := func() int64 {
		var v int64
		if err := pool.QueryRow(ctx, `SELECT v.version FROM work_authz_versions v JOIN organizations o ON o.id = v.organization_id WHERE o.slug = $1`, OrgSlug).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	first, err := Run(ctx, pool, Options{Conversations: 30})
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	a := read()
	hasFixtureCounts := a.conversations == 30 && a.members == len(demoUsers) && a.published == len(demoArticles)
	hasEngagement := a.views > 0 && a.ratings > 0 && a.notes > 0
	hasReports := a.analytics == a.conversations
	if !hasFixtureCounts || !hasEngagement || !hasReports || a.invalidNotes != 0 || a.appointments < 100 || a.appointmentTypes != 3 || a.appointmentMonths != 2 {
		t.Fatalf("unexpected demo content: %+v", a)
	}

	if a.departments != 2 || a.directMembers != 2 || a.teamDepth != 3 {
		t.Fatalf("unexpected department tree: %+v", a)
	}

	if a.projects != len(demoProjects) || a.archivedProjects != 1 || a.environments == 0 || a.projectMembers == 0 || a.projectTuples != a.projectMembers {
		t.Fatalf("unexpected projects: %+v", a)
	}
	if a.breakGlass != 1 {
		t.Errorf("%d uses of break-glass access, want 1", a.breakGlass)
	}
	if a.alerts != 2 || a.openAlerts != 1 {
		t.Errorf("%d alarms, %d open; want 2 and 1", a.alerts, a.openAlerts)
	}
	if a.accessRequests != 3 {
		t.Errorf("access requests in %d states, want 3", a.accessRequests)
	}
	if a.auditEvents == 0 {
		t.Error("no audit events")
	}
	if a.portalAccounts != 4 || a.projectCustomers != 6 {
		t.Fatalf("unexpected portal accounts: %+v", a)
	}
	if a.activeSprints != 1 || a.sprintTasks != len(demoSprint.points) || a.timeEntries != len(demoTimeEntries) || a.monitorLinks != 1 {
		t.Errorf("unexpected planning content: %+v", a)
	}
	if a.requestTasks != 4 {
		t.Errorf("tasks of requests = %d, want 4", a.requestTasks)
	}
	if a.slaMet == 0 || a.slaBreached == 0 {
		t.Errorf("SLA clocks of requests: %d met, %d breached; want both", a.slaMet, a.slaBreached)
	}
	if a.requests == 0 {
		t.Error("the portal accounts have no requests")
	}
	if a.mailboxes != 1 {
		t.Errorf("e-mail inboxes of projects = %d, want 1", a.mailboxes)
	}
	if a.labels != len(demoLabels) || a.projectStatuses != len(demoStatuses) || a.workDefaults != 16 {
		t.Fatalf("unexpected work configuration: %+v", a)
	}
	if a.tasks != len(demoTasks) || a.subtasks != 4 || a.taskLabels == 0 || a.dependencies != len(demoDependencies) || a.dispatches != len(demoDispatches) ||
		a.comments != len(demoComments) || a.commentMentions != 1 || a.commentEdits != 1 || a.taskViews != len(demoTaskViews) || a.automations != len(demoAutomations) {
		t.Fatalf("unexpected work tasks: %+v", a)
	}
	// Two employees and one customer have not read their notice.
	if a.subjectRequests != 1 {
		t.Errorf("subject requests = %d, want 1", a.subjectRequests)
	}
	if a.privacyNotices != 2 || a.privacyReads != a.members-2+a.portalAccounts-1 {
		t.Fatalf("unexpected privacy notices: %+v", a)
	}
	if a.retentionPolicies != 1 || a.destructionReports != 1 {
		t.Fatalf("unexpected retention: %+v", a)
	}
	if a.openReviews != 1 || a.completedReviews != 1 {
		t.Fatalf("unexpected access reviews: %+v", a)
	}
	if a.pendingMCPApprovals != 1 {
		t.Fatalf("pending MCP approvals = %d, want 1", a.pendingMCPApprovals)
	}
	if a.pendingChatReviews != 1 || a.endedChatReviews != 1 {
		t.Fatalf("unexpected chat reviews: %+v", a)
	}
	if a.projectsWithoutReport != 0 || a.reportedTasks == 0 {
		t.Fatalf("unexpected work reports: %+v", a)
	}
	if a.pages != len(demoPages) || a.pageVersions != len(demoPages)+2 {
		t.Fatalf("unexpected pages: %+v", a)
	}
	version := accessVersion()

	second, err := Run(ctx, pool, Options{Conversations: 30})
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if second.Created || second.OrganizationUUID != first.OrganizationUUID {
		t.Fatalf("second run must refresh the same organization: %+v", second)
	}
	if second.Password == first.Password {
		t.Fatal("a refresh must rotate the demo password")
	}
	b := read()
	if b.auditEvents <= a.auditEvents {
		t.Errorf("a refresh must keep the audit log and add to it: before %d after %d", a.auditEvents, b.auditEvents)
	}
	b.auditEvents = a.auditEvents
	if b != a {
		t.Fatalf("refresh changed the demo content: before %+v after %+v", a, b)
	}

	// Cached access answers carry the version: it must never repeat.
	if v := accessVersion(); v <= version {
		t.Fatalf("a refresh must raise the access version: before %d after %d", version, v)
	}

	var hash string
	if err := pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE email = $1`, second.Accounts[0].Email).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if ok, err := password.Verify(hash, second.Password); err != nil || !ok {
		t.Fatalf("demo owner cannot log in with the printed password (ok=%v err=%v)", ok, err)
	}
}

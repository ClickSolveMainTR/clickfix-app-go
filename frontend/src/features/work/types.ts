import type { components } from "@/generated/api";

type Schemas = components["schemas"];

export type WorkProject = Schemas["WorkProject"];
export type WorkProjectDetail = Schemas["WorkProjectDetail"];
export type WorkProjectInput = Schemas["WorkProjectInput"];
export type WorkProjectMember = Schemas["WorkProjectMember"];
export type WorkProjectMemberPage = Schemas["WorkProjectMemberPage"];
export type WorkTemporaryAccess = Schemas["WorkTemporaryAccess"];
export type WorkProjectRole = WorkProjectMember["role"];
export type WorkGitRepository = Schemas["WorkGitRepository"];
export type WorkEnvironmentMonitor = Schemas["WorkEnvironmentMonitor"];
export type WorkEnvironmentMonitorInput =
  Schemas["WorkEnvironmentMonitorInput"];
export type WorkMonitorOption = Schemas["WorkMonitorOption"];
export type WorkMonitorEvent = Schemas["WorkMonitorEvent"];
export type WorkUptimeWebhook = Schemas["WorkUptimeWebhook"];
export type WorkNewUptimeWebhook = Schemas["WorkNewUptimeWebhook"];
export type WorkOutageSetting = Schemas["WorkOutageSetting"];
export type WorkOutageSettingInput = Schemas["WorkOutageSettingInput"];
export type WorkLinkedGitRepository = Schemas["WorkLinkedGitRepository"];
export type WorkProjectEnvironment = Schemas["WorkProjectEnvironment"];
export type WorkProjectEnvironmentInput =
  Schemas["WorkProjectEnvironmentInput"];
export type WorkProjectPage = Schemas["WorkProjectPage"];

/** List query of `GET /v1/work/projects`. */
export type ListWorkProjectsParams = {
  limit: number;
  offset: number;
  q?: string;
  /** Owner department uuid. */
  department?: string;
  /** Only archived projects; otherwise only active ones. */
  archived?: boolean;
};

/** A customer of a project, or an open invitation (TMS-45). */
export type WorkProjectCustomer = Schemas["WorkProjectCustomer"];
export type WorkProjectCustomerPage = Schemas["WorkProjectCustomerPage"];
export type WorkProjectCustomerInput = Schemas["WorkProjectCustomerInput"];
/** Statuses, labels and priorities that count for a scope (TMS-21). */
export type WorkConfig = Schemas["WorkConfig"];
export type WorkConfigSet = Schemas["WorkConfigSet"];
export type WorkConfigItem = Schemas["WorkConfigItem"];
export type WorkConfigItemInput = Schemas["WorkConfigItemInput"];
export type WorkConfigSetInput = Schemas["WorkConfigSetInput"];
export type WorkConfigReplacement = Schemas["WorkConfigReplacement"];
export type WorkConfigKind =
  "status" | "label" | "priority" | "request_status" | "request_category";
export type WorkStatusCategory = NonNullable<WorkConfigItem["category"]>;
export type WorkConfigScope = { type: WorkConfigSet["source"]; uuid: string };
/** Tasks and subtasks (TMS-22). */
export type WorkTaskDetail = Schemas["WorkTaskDetail"];
export type WorkTaskInput = Schemas["WorkTaskCreate"];
export type WorkTaskPage = Schemas["EnvelopeWorkTaskPage"]["data"];
export type WorkTask = Schemas["WorkTask"];
export type WorkTaskPatch = Schemas["WorkTaskPatch"];
/** Saved views and bulk changes of the task list (TMS-26). */
export type WorkTaskView = Schemas["WorkTaskView"];
export type WorkTaskViewCreate = Schemas["WorkTaskViewCreate"];
export type WorkTaskViewPatch = Schemas["WorkTaskViewPatch"];
export type WorkTaskViewFilters = Schemas["WorkTaskViewFilters"];
export type WorkTaskBulkInput = Schemas["WorkTaskBulkInput"];
export type WorkTaskBulkResult = Schemas["EnvelopeWorkTaskBulkResult"]["data"];
export type WorkTaskLink = Schemas["WorkTaskLink"];
export type WorkTaskPerson = Schemas["WorkTaskPerson"];
export type WorkTaskRef = Schemas["WorkTaskRef"];
export type WorkMessageTask = Schemas["WorkMessageTask"];
export type WorkTaskGitLink = Schemas["WorkTaskGitLink"];
export type WorkTaskDependencyType = Schemas["WorkTaskDependencyInput"]["type"];
export type WorkComment = Schemas["WorkComment"];
export type WorkCommentInput = Schemas["WorkCommentCreate"];
export type WorkCommentPage = Schemas["EnvelopeWorkCommentPage"]["data"];
export type WorkCommentEdit = Schemas["WorkCommentEdit"];
export type WorkTaskDraftSession = Schemas["WorkTaskDraftSession"];
/** Notes and wiki pages (TMS-38). */
export type WorkPage = Schemas["WorkPage"];
export type WorkPageScope = WorkPage["scope"];
export type WorkPageNode = Schemas["WorkPageNode"];
export type WorkPageList = Schemas["WorkPageList"];
export type WorkPageInput = Schemas["WorkPageInput"];
export type WorkPagePatch = Schemas["WorkPagePatch"];
export type WorkPageVersionPage = Schemas["WorkPageVersionPage"];
export type WorkPageVersionDetail = Schemas["WorkPageVersionDetail"];
export type WorkTaskAttachment = Schemas["WorkTaskAttachment"];
export type WorkTaskAttachmentPage =
  Schemas["EnvelopeWorkTaskAttachmentPage"]["data"];
export type WorkTaskActivityPage =
  Schemas["EnvelopeWorkTaskActivityPage"]["data"];
/** What the link of an invitation shows. */
export type WorkPortalInvitation = Schemas["WorkPortalInvitation"];
export type WorkPortalMe = Schemas["WorkPortalMe"];
export type WorkPortalProject = Schemas["WorkPortalProject"];
export type WorkPortalRequest = Schemas["WorkPortalRequest"];
export type WorkPortalRequestPage = Schemas["WorkPortalRequestPage"];
export type WorkPortalMessagePage = Schemas["WorkPortalMessagePage"];
export type WorkPortalMessage = Schemas["WorkPortalMessage"];
export type WorkPortalAttachment = Schemas["WorkPortalAttachment"];
export type WorkPortalCategory = Schemas["WorkPortalCategory"];

/** Work management chat channels (TMS-39). */
export type WorkChannel = Schemas["WorkChannel"];
export type WorkChannelPage = Schemas["WorkChannelPage"];
export type WorkChannelOpenInput = Schemas["WorkChannelOpenInput"];
export type WorkChannelMessage = Schemas["WorkChannelMessage"];
export type WorkChannelMessagePage = Schemas["WorkChannelMessagePage"];
export type WorkChannelMessagePostInput =
  Schemas["WorkChannelMessagePostInput"];
export type WorkChannelMessageEditInput =
  Schemas["WorkChannelMessageEditInput"];
export type WorkChannelAvailableScope = Schemas["WorkChannelAvailableScope"];
export type WorkChannelAvailableList = Schemas["WorkChannelAvailableList"];

/** What a person can view and why, roles and break-glass access (TMS-14). */
export type WorkMemberAccess = Schemas["WorkMemberAccess"];
export type WorkProjectAccess = Schemas["WorkProjectAccess"];
export type WorkAccessReason = Schemas["WorkAccessReason"];
export type WorkRoleAssignment = Schemas["WorkRoleAssignment"];
export type WorkRolePage = Schemas["EnvelopeWorkRolePage"]["data"];
export type WorkCustomRole = Schemas["WorkCustomRole"];
export type WorkCustomRolePage = Schemas["WorkCustomRolePage"];
export type WorkCustomRoleMeta = Schemas["WorkCustomRoleMeta"];
export type WorkCustomRoleCreateInput = Schemas["WorkCustomRoleCreateInput"];
export type WorkRolePermission = Schemas["WorkRolePermission"];
export type WorkBreakGlass = Schemas["WorkBreakGlass"];
export type WorkBreakGlassPage = Schemas["WorkBreakGlassPage"];
export type WorkBreakGlassInput = Schemas["WorkBreakGlassInput"];
/** Quarterly access reviews (TMS-88). */
export type WorkAccessReviewSettings = Schemas["WorkAccessReviewSettings"];
export type WorkAccessReview = Schemas["WorkAccessReview"];
export type WorkAccessReviewPage = Schemas["WorkAccessReviewPage"];
export type WorkAccessReviewPerson = Schemas["WorkAccessReviewPerson"];
export type WorkAccessReviewPersonPage = Schemas["WorkAccessReviewPersonPage"];
export type WorkAccessGrant = Schemas["WorkAccessGrant"];
/** Reviews of work channels (TMS-64). */
export type WorkChatReview = Schemas["WorkChatReview"];
export type WorkChatReviewPage = Schemas["WorkChatReviewPage"];
export type WorkChatReviewInput = Schemas["WorkChatReviewInput"];
export type WorkChatReviewRejection = Schemas["WorkChatReviewRejection"];
export type WorkChatReviewChannelPage = Schemas["WorkChatReviewChannelPage"];
export type WorkChatReviewMessagePage = Schemas["WorkChatReviewMessagePage"];
export type WorkMCPApproval = Schemas["WorkMCPApproval"];
export type WorkMCPApprovalPage = Schemas["WorkMCPApprovalPage"];
/** Requests for temporary access to a project (TMS-62). */
export type WorkAccessRequest = Schemas["WorkAccessRequest"];
export type WorkAccessRequestPage = Schemas["WorkAccessRequestPage"];
export type WorkAccessRequestInput = Schemas["WorkAccessRequestInput"];
export type WorkAccessApproval = Schemas["WorkAccessApproval"];
export type WorkAccessRejection = Schemas["WorkAccessRejection"];
export type WorkAccessRequestBox = "to_decide" | "mine";
export type ListWorkAccessRequestsParams = {
  box: WorkAccessRequestBox;
  status?: WorkAccessRequest["status"];
  limit: number;
  offset: number;
};
export type WorkRoleScope = {
  type: "organization" | "department" | "team";
  uuid: string;
};
/** One role given on a scope; `role` is a system role or the uuid of a custom one. */
export type WorkRoleRef = {
  scope: WorkRoleScope;
  role: string;
  subject: Pick<WorkRoleAssignment["subject"], "type" | "uuid">;
};

/** The estimation default of a department (TMS-30). */
export type WorkEstimation = components["schemas"]["WorkEstimation"];

/** What similar finished tasks say about a new one (TMS-75). */
export type WorkEstimateInput = components["schemas"]["WorkEstimateInput"];
export type WorkEstimateSuggestion =
  components["schemas"]["WorkEstimateSuggestion"];
export type WorkAIAvailability = components["schemas"]["WorkAIAvailability"];
export type WorkAISettings = components["schemas"]["WorkAISettings"];

/** AI summaries (TMS-73). */
export type WorkSummary = components["schemas"]["WorkSummary"];
export type WorkSummaryInput = components["schemas"]["WorkSummaryInput"];

/** Time tracking (TMS-31). */
export type WorkTimeEntry = components["schemas"]["WorkTimeEntry"];
export type WorkTimer = components["schemas"]["WorkTimer"];
export type WorkTaskTime = components["schemas"]["WorkTaskTime"];
export type WorkProjectTime = components["schemas"]["WorkProjectTime"];
export type WorkTimeInput = components["schemas"]["WorkTimeEntryPatch"];

export type WorkMilestone = Schemas["WorkMilestone"];
export type WorkMilestoneList = Schemas["WorkMilestoneList"];
export type WorkMilestoneDetail = Schemas["WorkMilestoneDetail"];
export type WorkMilestoneCreate = Schemas["WorkMilestoneCreate"];
export type WorkCalendar = Schemas["WorkCalendar"];
export type WorkGoal = Schemas["WorkGoal"];
export type WorkGoalList = Schemas["WorkGoalList"];
export type WorkGoalDetail = Schemas["WorkGoalDetail"];
export type WorkGoalInput = Schemas["WorkGoalInput"];
export type WorkCalendarItem = Schemas["WorkCalendarItem"];
export type WorkSprint = Schemas["WorkSprint"];
export type WorkSprintList = Schemas["WorkSprintList"];
export type WorkSprintDetail = Schemas["WorkSprintDetail"];
export type WorkSprintCreate = Schemas["WorkSprintCreate"];
export type WorkSprintPatch = Schemas["WorkSprintPatch"];
export type WorkSprintCloseResult = Schemas["WorkSprintCloseResult"];

export type WorkProjectReport = Schemas["WorkProjectReport"];
export type WorkDepartmentReport = Schemas["WorkDepartmentReport"];
export type WorkDashboard = Schemas["WorkDashboard"];
export type WorkDashboardDays = 7 | 30 | 90;
export type WorkAuditEvent = Schemas["WorkAuditEvent"];
export type WorkAuditPage = Schemas["WorkAuditPage"];
export type WorkAuditVerification = Schemas["WorkAuditVerification"];
/** Alarms made from the audit log and their rules (TMS-86). */
export type WorkAlert = Schemas["WorkAlert"];
export type WorkAlertPage = Schemas["WorkAlertPage"];
export type WorkAlertRule = Schemas["WorkAlertRule"];
export type WorkAlertRuleInput = Schemas["WorkAlertRuleInput"];
export type WorkAuditFacet = Schemas["AuditFacet"];
/** Filters shared by the audit log and its CSV export. */
export type WorkAuditFilters = {
  /** Comma-separated user uuids. */
  actor?: string;
  /** Comma-separated slugs. */
  resource?: string;
  action?: string;
  /** Instants; `to` is not included. */
  from?: string;
  to?: string;
  hide_reads?: true;
};

/** A conversation that belongs to a project (TMS-46). */
export type WorkRequest = Schemas["WorkRequest"];
export type WorkRequestPage = Schemas["WorkRequestPage"];
export type WorkRequestLink = Schemas["WorkRequestLink"];
/** Mail that is no request yet (TMS-50). */
export type WorkWaitingRequest = Schemas["WorkWaitingRequest"];
export type WorkWaitingRequestList = Schemas["WorkWaitingRequestList"];
export type WorkRequestInput = Schemas["WorkRequestInput"];
export type WorkRequestPatch = Schemas["WorkRequestPatch"];
export type WorkRequestSuggestion = Schemas["WorkRequestSuggestion"];
/** The tasks of a request, and the requests of a task (TMS-51). */
export type WorkTaskProgress = Schemas["WorkTaskProgress"];
export type WorkProjectSla = Schemas["WorkProjectSla"];
export type WorkRequestTarget = Schemas["WorkRequestTarget"];
export type WorkRequestTasks = Schemas["WorkRequestTasks"];
export type WorkTaskRequests = Schemas["WorkTaskRequests"];
export type WorkRequestRule = Schemas["WorkRequestRule"];
export type WorkRequestRuleInput = Schemas["WorkRequestRuleInput"];
/** Where the new conversations of an e-mail inbox go (TMS-48). */
export type WorkMailbox = Schemas["WorkMailbox"];
export type WorkMailboxInput = Schemas["WorkMailboxInput"];
export type WorkProjectMailbox = Schemas["WorkProjectMailbox"];

/** List query of `GET /v1/work/projects/{uuid}/requests`. */
export type ListWorkRequestsParams = {
  limit: number;
  offset: number;
  q?: string;
  /** Uuids separated by commas. */
  status?: string;
  category?: string;
};

/** Privacy notices and the personal data inventory (TMS-82). */
export type WorkPrivacyAudience = components["schemas"]["WorkPrivacyAudience"];
export type WorkPrivacyNotice = components["schemas"]["WorkPrivacyNotice"];
export type WorkPrivacyNoticeInput =
  components["schemas"]["WorkPrivacyNoticeInput"];
export type WorkPrivacyNoticePage =
  components["schemas"]["WorkPrivacyNoticePage"];
export type WorkOwnPrivacyNotice =
  components["schemas"]["WorkOwnPrivacyNotice"];
export type WorkPrivacyPerson = components["schemas"]["WorkPrivacyPerson"];
export type WorkPrivacyPersonPage =
  components["schemas"]["WorkPrivacyPersonPage"];
export type WorkPrivacySubject = components["schemas"]["WorkPrivacySubject"];
export type WorkSubjectRequest = components["schemas"]["WorkSubjectRequest"];
export type WorkSubjectRequestInput =
  components["schemas"]["WorkSubjectRequestInput"];
export type WorkSubjectRequestPage =
  components["schemas"]["WorkSubjectRequestPage"];
/** Retention periods and destruction reports (TMS-83). */
export type WorkRetention = components["schemas"]["WorkRetention"];
export type WorkRetentionPeriods =
  components["schemas"]["WorkRetentionPeriods"];
export type WorkDestructionReport =
  components["schemas"]["WorkDestructionReport"];
export type WorkDestructionReportPage =
  components["schemas"]["WorkDestructionReportPage"];
export type WorkPrivacyInventory =
  components["schemas"]["WorkPrivacyInventory"];

/** Automation rules on tasks (TMS-28). */
export type WorkAutomation = Schemas["WorkAutomation"];
export type WorkAutomationInput = Schemas["WorkAutomationInput"];
export type WorkAutomationCondition = Schemas["WorkAutomationCondition"];
export type WorkAutomationAction = Schemas["WorkAutomationAction"];
export type WorkAutomationTrigger = Schemas["WorkAutomationTrigger"];
export type WorkAutomationRun = Schemas["WorkAutomationRun"];
export type WorkAutomationScope = {
  type: "project" | "department";
  uuid: string;
};

/** The code map of a project (CF-292); off by default for the organization. */
export type WorkCodeSettings = Schemas["WorkCodeSettings"];
export type WorkCodeMap = Schemas["WorkCodeMap"];
export type WorkCodeRepository = Schemas["WorkCodeRepository"];
export type WorkCodeRepositoryInput = Schemas["WorkCodeRepositoryInput"];
export type WorkCodeModule = Schemas["WorkCodeModule"];
export type WorkCodeModuleInput = Schemas["WorkCodeModuleInput"];
export type WorkCodeExtraction = Schemas["WorkCodeExtraction"];
export type WorkCodeModuleOf = Schemas["WorkCodeModuleOf"];

/** The AI pre-analysis of requests (CF-293); off by default for a project. */
export type WorkPreAnalysisSettings = Schemas["WorkPreAnalysisSettings"];
export type WorkPreAnalysis = Schemas["WorkPreAnalysis"];
export type WorkPreAnalysisEstimate = Schemas["WorkPreAnalysisEstimate"];
export type WorkPreAnalysisOf = Schemas["WorkPreAnalysisOf"];
export type WorkPreAnalysisInput = Schemas["WorkPreAnalysisInput"];
export type WorkTaskPreAnalysis = Schemas["WorkTaskPreAnalysis"];
export type WorkTaskPreAnalyses = Schemas["WorkTaskPreAnalyses"];

/** The morning summary (CF-296); off by default for the organization. */
export type WorkOverdueSettings = Schemas["WorkOverdueSettings"];
export type WorkOverdueSettingsInput = Schemas["WorkOverdueSettingsInput"];
export type WorkMorningSummarySettings = Schemas["WorkMorningSummarySettings"];
export type WorkMorningSummarySettingsInput =
  Schemas["WorkMorningSummarySettingsInput"];
export type WorkMorningSummary = Schemas["WorkMorningSummary"];
export type WorkMorningSummaryOf = Schemas["WorkMorningSummaryOf"];
export type WorkMorningSummaryRequest = Schemas["WorkMorningSummaryRequest"];
export type WorkMorningSummaryAnalysis = Schemas["WorkMorningSummaryAnalysis"];
export type WorkMorningSummaryNightAgent = NonNullable<
  WorkMorningSummaryRequest["night_agent"]
>;
export type WorkNightAgentSettings = Schemas["WorkNightAgentSettings"];
export type WorkNightAgentSettingsInput =
  Schemas["WorkNightAgentSettingsInput"];
export type WorkNightAgentRun = Schemas["WorkNightAgentRun"];
export type WorkMorningSummaryCounts = Schemas["WorkMorningSummaryCounts"];

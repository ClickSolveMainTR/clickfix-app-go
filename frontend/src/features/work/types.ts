import type { components } from "@/generated/api";

type Schemas = components["schemas"];

export type WorkProject = Schemas["WorkProject"];
export type WorkProjectDetail = Schemas["WorkProjectDetail"];
export type WorkProjectInput = Schemas["WorkProjectInput"];
export type WorkProjectMember = Schemas["WorkProjectMember"];
export type WorkProjectMemberPage = Schemas["WorkProjectMemberPage"];
export type WorkTemporaryAccess = Schemas["WorkTemporaryAccess"];
export type WorkProjectRole = WorkProjectMember["role"];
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
export type WorkConfigKind = "status" | "label" | "priority";
export type WorkStatusCategory = NonNullable<WorkConfigItem["category"]>;
export type WorkConfigScope = { type: WorkConfigSet["source"]; uuid: string };
/** Tasks and subtasks (TMS-22). */
export type WorkTaskDetail = Schemas["WorkTaskDetail"];
export type WorkTaskInput = Schemas["WorkTaskCreate"];
export type WorkTaskPage = Schemas["EnvelopeWorkTaskPage"]["data"];
/** What the link of an invitation shows. */
export type WorkPortalInvitation = Schemas["WorkPortalInvitation"];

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

/** The estimation default of a department (TMS-30). */
export type WorkEstimation = components["schemas"]["WorkEstimation"];

/** Time tracking (TMS-31). */
export type WorkTimeEntry = components["schemas"]["WorkTimeEntry"];
export type WorkTimer = components["schemas"]["WorkTimer"];
export type WorkTaskTime = components["schemas"]["WorkTaskTime"];
export type WorkProjectTime = components["schemas"]["WorkProjectTime"];
export type WorkTimeInput = components["schemas"]["WorkTimeEntryPatch"];

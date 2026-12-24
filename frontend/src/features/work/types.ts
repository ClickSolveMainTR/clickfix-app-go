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

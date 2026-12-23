import type { components } from "@/generated/api";

type Schemas = components["schemas"];

export type WorkProject = Schemas["WorkProject"];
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

import type {
  ListWorkRequestsParams,
  WorkRequestInput,
  WorkRequestLink,
  WorkRequestPage,
  WorkRequestPatch,
  WorkRequestRule,
  WorkRequestRuleInput,
  WorkRequestSuggestion,
  WorkRequestTasks,
  WorkTaskDetail,
  WorkTaskInput,
  WorkWaitingRequestList,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };

/** Requests: conversations that belong to a project (TMS-46). */
export const requestsService = {
  list: async (
    slug: string,
    project: string,
    query: ListWorkRequestsParams,
  ) => {
    const result = await apiClient.GET("/v1/work/projects/{uuid}/requests", {
      params: { header: header(slug), path: { uuid: project }, query },
    });
    return unwrap<WorkRequestPage>(result, silent);
  },

  create: async (slug: string, project: string, body: WorkRequestInput) => {
    const result = await apiClient.POST("/v1/work/projects/{uuid}/requests", {
      params: { header: header(slug), path: { uuid: project } },
      body,
    });
    return unwrap<WorkRequestLink>(result, silent);
  },

  /** `uuid` is that of the conversation, here and below. */
  get: async (slug: string, uuid: string) => {
    const result = await apiClient.GET("/v1/work/requests/{uuid}", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkRequestLink>(result, silent);
  },

  link: async (slug: string, uuid: string, project_uuid: string) => {
    const result = await apiClient.PUT("/v1/work/requests/{uuid}", {
      params: { header: header(slug), path: { uuid } },
      body: { project_uuid },
    });
    return unwrap<WorkRequestLink>(result, silent);
  },

  update: async (slug: string, uuid: string, body: WorkRequestPatch) => {
    const result = await apiClient.PATCH("/v1/work/requests/{uuid}", {
      params: { header: header(slug), path: { uuid } },
      body,
    });
    return unwrap<WorkRequestLink>(result, silent);
  },

  /** Asks AI for a category and tags; nothing is saved (TMS-74). */
  suggest: async (slug: string, uuid: string) => {
    const result = await apiClient.POST(
      "/v1/work/requests/{uuid}/label-suggestion",
      { params: { header: header(slug), path: { uuid } } },
    );
    return unwrap<WorkRequestSuggestion>(result, silent);
  },

  /** The mail that waits for a decision in a project (TMS-50). */
  waiting: async (slug: string, project: string, limit: number) => {
    const result = await apiClient.GET(
      "/v1/work/projects/{uuid}/waiting-requests",
      {
        params: {
          header: header(slug),
          path: { uuid: project },
          query: { limit },
        },
      },
    );
    return unwrap<WorkWaitingRequestList>(result, silent);
  },

  /** Approving is `link`. */
  reject: async (slug: string, uuid: string) => {
    const result = await apiClient.DELETE("/v1/work/requests/{uuid}/waiting", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkRequestLink>(result, silent);
  },

  /** The tasks of a request (TMS-51). */
  tasks: async (slug: string, uuid: string) => {
    const result = await apiClient.GET("/v1/work/requests/{uuid}/tasks", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkRequestTasks>(result, silent);
  },

  openTask: async (
    slug: string,
    uuid: string,
    project_uuid: string,
    task: WorkTaskInput,
  ) => {
    const result = await apiClient.POST("/v1/work/requests/{uuid}/tasks", {
      params: { header: header(slug), path: { uuid } },
      body: { ...task, project_uuid },
    });
    return unwrap<WorkTaskDetail>(result, silent);
  },

  addTask: async (slug: string, uuid: string, task_uuid: string) => {
    const result = await apiClient.PUT(
      "/v1/work/requests/{uuid}/tasks/{task_uuid}",
      { params: { header: header(slug), path: { uuid, task_uuid } } },
    );
    return unwrap<WorkRequestTasks>(result, silent);
  },

  removeTask: async (slug: string, uuid: string, task_uuid: string) => {
    const result = await apiClient.DELETE(
      "/v1/work/requests/{uuid}/tasks/{task_uuid}",
      { params: { header: header(slug), path: { uuid, task_uuid } } },
    );
    return unwrap<WorkRequestTasks>(result, silent);
  },

  /** In which project the tasks of its requests are opened. */
  targets: async (slug: string, project: string) => {
    const result = await apiClient.GET(
      "/v1/work/projects/{uuid}/request-targets",
      { params: { header: header(slug), path: { uuid: project } } },
    );
    return (await unwrap<{ items: WorkRequestRule[] }>(result, silent)).items;
  },

  setTarget: async (
    slug: string,
    project: string,
    body: WorkRequestRuleInput,
  ) => {
    const result = await apiClient.PUT(
      "/v1/work/projects/{uuid}/request-targets",
      { params: { header: header(slug), path: { uuid: project } }, body },
    );
    return (await unwrap<{ items: WorkRequestRule[] }>(result, silent)).items;
  },

  unlink: async (slug: string, uuid: string) => {
    const result = await apiClient.DELETE("/v1/work/requests/{uuid}", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkRequestLink>(result, silent);
  },
};

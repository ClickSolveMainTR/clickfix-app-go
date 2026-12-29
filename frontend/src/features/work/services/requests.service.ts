import type {
  ListWorkRequestsParams,
  WorkRequestInput,
  WorkRequestLink,
  WorkRequestPage,
  WorkRequestPatch,
  WorkRequestSuggestion,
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

  unlink: async (slug: string, uuid: string) => {
    const result = await apiClient.DELETE("/v1/work/requests/{uuid}", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkRequestLink>(result, silent);
  },
};

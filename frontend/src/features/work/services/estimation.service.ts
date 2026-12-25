import type {
  WorkAIAvailability,
  WorkEstimateInput,
  WorkEstimateSuggestion,
  WorkEstimation,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };

/** The estimation measure a department gives its projects (TMS-30). */
export const estimationService = {
  get: async (slug: string, uuid: string) =>
    unwrap<WorkEstimation>(
      await apiClient.GET("/v1/work/departments/{uuid}/estimation", {
        params: { header: header(slug), path: { uuid } },
      }),
      silent,
    ),

  save: async (
    slug: string,
    uuid: string,
    measure: WorkEstimation["measure"],
  ) =>
    unwrap<WorkEstimation>(
      await apiClient.PUT("/v1/work/departments/{uuid}/estimation", {
        params: { header: header(slug), path: { uuid } },
        body: { measure },
      }),
      silent,
    ),

  /** Whether AI works on a project (TMS-72). */
  ai: async (slug: string, project: string) =>
    unwrap<WorkAIAvailability>(
      await apiClient.GET("/v1/work/projects/{uuid}/ai", {
        params: { header: header(slug), path: { uuid: project } },
      }),
      silent,
    ),

  /** Asks AI how big a new task is; nothing is saved (TMS-75). */
  suggest: async (slug: string, project: string, body: WorkEstimateInput) =>
    unwrap<WorkEstimateSuggestion>(
      await apiClient.POST("/v1/work/projects/{uuid}/estimate-suggestion", {
        params: { header: header(slug), path: { uuid: project } },
        body,
      }),
      silent,
    ),
};

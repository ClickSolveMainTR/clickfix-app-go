import type {
  WorkPreAnalysis,
  WorkPreAnalysisInput,
  WorkPreAnalysisOf,
  WorkPreAnalysisSettings,
  WorkTaskPreAnalyses,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
/** Errors are shown by the cards and dialogs. */
const silent = { silent: true };

/** The AI pre-analysis of requests (CF-293). */
export const preAnalysisService = {
  settings: async (slug: string, project: string) =>
    unwrap<WorkPreAnalysisSettings>(
      await apiClient.GET("/v1/work/projects/{uuid}/pre-analysis", {
        params: { header: header(slug), path: { uuid: project } },
      }),
      silent,
    ),

  saveSettings: async (slug: string, project: string, enabled: boolean) =>
    unwrap<WorkPreAnalysisSettings>(
      await apiClient.PUT("/v1/work/projects/{uuid}/pre-analysis", {
        params: { header: header(slug), path: { uuid: project } },
        body: { enabled },
      }),
      silent,
    ),

  /** `uuid` is the conversation. */
  ofRequest: async (slug: string, uuid: string) =>
    unwrap<WorkPreAnalysisOf>(
      await apiClient.GET("/v1/work/requests/{uuid}/pre-analysis", {
        params: { header: header(slug), path: { uuid } },
      }),
      silent,
    ),

  /** Waits for the model. */
  generate: async (slug: string, uuid: string) =>
    unwrap<WorkPreAnalysis>(
      await apiClient.POST("/v1/work/requests/{uuid}/pre-analysis", {
        params: { header: header(slug), path: { uuid } },
      }),
      silent,
    ),

  edit: async (slug: string, uuid: string, body: WorkPreAnalysisInput) =>
    unwrap<WorkPreAnalysis>(
      await apiClient.PATCH("/v1/work/requests/{uuid}/pre-analysis", {
        params: { header: header(slug), path: { uuid } },
        body,
      }),
      silent,
    ),

  reject: async (slug: string, uuid: string) =>
    unwrap<WorkPreAnalysis>(
      await apiClient.POST("/v1/work/requests/{uuid}/pre-analysis/reject", {
        params: { header: header(slug), path: { uuid } },
      }),
      silent,
    ),

  ofTask: async (slug: string, uuid: string) =>
    unwrap<WorkTaskPreAnalyses>(
      await apiClient.GET("/v1/work/tasks/{uuid}/pre-analyses", {
        params: { header: header(slug), path: { uuid } },
      }),
      silent,
    ),
};

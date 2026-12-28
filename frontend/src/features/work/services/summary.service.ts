import type {
  WorkAISettings,
  WorkSummary,
  WorkSummaryInput,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };

/** AI summaries (TMS-73); nothing is saved. */
export const summaryService = {
  task: async (slug: string, uuid: string, body: WorkSummaryInput) =>
    unwrap<WorkSummary>(
      await apiClient.POST("/v1/work/tasks/{uuid}/summary", {
        params: { header: header(slug), path: { uuid } },
        body,
      }),
      silent,
    ),

  /** `uuid` is the conversation. */
  request: async (slug: string, uuid: string, body: WorkSummaryInput) =>
    unwrap<WorkSummary>(
      await apiClient.POST("/v1/work/requests/{uuid}/summary", {
        params: { header: header(slug), path: { uuid } },
        body,
      }),
      silent,
    ),

  thread: async (
    slug: string,
    uuid: string,
    messageUuid: string,
    body: WorkSummaryInput,
  ) =>
    unwrap<WorkSummary>(
      await apiClient.POST(
        "/v1/tenant/work/channels/{uuid}/messages/{messageUuid}/summary",
        {
          params: { header: header(slug), path: { uuid, messageUuid } },
          body,
        },
      ),
      silent,
    ),

  /** What the organization allows AI (TMS-72). */
  settings: async (slug: string) =>
    unwrap<WorkAISettings>(
      await apiClient.GET("/v1/work/ai/settings", {
        params: { header: header(slug) },
      }),
      silent,
    ),
};

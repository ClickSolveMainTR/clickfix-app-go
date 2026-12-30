import type {
  WorkMorningSummaryOf,
  WorkMorningSummarySettings,
  WorkMorningSummarySettingsInput,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
/** Errors are shown by the page and the settings card. */
const silent = { silent: true };

/** The morning summary of the work that came at night (CF-296). */
export const morningSummaryService = {
  latest: async (slug: string) =>
    unwrap<WorkMorningSummaryOf>(
      await apiClient.GET("/v1/work/morning-summary", {
        params: { header: header(slug) },
      }),
      silent,
    ),

  settings: async (slug: string) =>
    unwrap<WorkMorningSummarySettings>(
      await apiClient.GET("/v1/work/morning-summary/settings", {
        params: { header: header(slug) },
      }),
      silent,
    ),

  saveSettings: async (slug: string, body: WorkMorningSummarySettingsInput) =>
    unwrap<WorkMorningSummarySettings>(
      await apiClient.PUT("/v1/work/morning-summary/settings", {
        params: { header: header(slug) },
        body,
      }),
      silent,
    ),
};

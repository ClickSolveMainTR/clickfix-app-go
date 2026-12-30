import type {
  WorkOverdueSettings,
  WorkOverdueSettingsInput,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });

/** Overdue task notices to managers (CF-297). */
export const overdueService = {
  settings: async (slug: string) =>
    unwrap<WorkOverdueSettings>(
      await apiClient.GET("/v1/work/overdue-notices/settings", {
        params: { header: header(slug) },
      }),
      { silent: true },
    ),

  saveSettings: async (slug: string, body: WorkOverdueSettingsInput) =>
    unwrap<WorkOverdueSettings>(
      await apiClient.PUT("/v1/work/overdue-notices/settings", {
        params: { header: header(slug) },
        body,
      }),
      { silent: true },
    ),
};

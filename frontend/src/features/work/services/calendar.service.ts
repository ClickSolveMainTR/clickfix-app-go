import type { WorkCalendar } from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

/** Calendar of work management (TMS-35). */
export const workCalendarService = {
  list: async (slug: string, from: string, to: string, project?: string) =>
    unwrap<WorkCalendar>(
      await apiClient.GET("/v1/work/calendar", {
        params: {
          header: { "X-Organization": slug },
          query: { from, to, project_uuid: project },
        },
      }),
      { silent: true },
    ),
};

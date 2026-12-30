import type {
  WorkDashboard,
  WorkDashboardDays,
  WorkDepartmentReport,
  WorkProjectReport,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const silent = { silent: true };
const at = (slug: string, uuid: string) => ({
  params: { header: { "X-Organization": slug }, path: { uuid } },
});
const within = (slug: string, uuid: string, days: WorkDashboardDays) => ({
  params: { ...at(slug, uuid).params, query: { days } },
});

/** Reports (TMS-78) and dashboards (TMS-79). */
export const dashboardService = {
  projectReport: async (slug: string, uuid: string) =>
    unwrap<WorkProjectReport>(
      await apiClient.GET("/v1/work/projects/{uuid}/report", at(slug, uuid)),
      silent,
    ),

  departmentReport: async (slug: string, uuid: string) =>
    unwrap<WorkDepartmentReport>(
      await apiClient.GET("/v1/work/departments/{uuid}/report", at(slug, uuid)),
      silent,
    ),

  project: async (slug: string, uuid: string, days: WorkDashboardDays) =>
    unwrap<WorkDashboard>(
      await apiClient.GET(
        "/v1/work/projects/{uuid}/dashboard",
        within(slug, uuid, days),
      ),
      silent,
    ),

  department: async (slug: string, uuid: string, days: WorkDashboardDays) =>
    unwrap<WorkDashboard>(
      await apiClient.GET(
        "/v1/work/departments/{uuid}/dashboard",
        within(slug, uuid, days),
      ),
      silent,
    ),
};

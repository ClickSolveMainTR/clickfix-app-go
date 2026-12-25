import type { WorkEstimation } from "@/features/work/types";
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
};

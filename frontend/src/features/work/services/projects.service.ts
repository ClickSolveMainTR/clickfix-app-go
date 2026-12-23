import type {
  ListWorkProjectsParams,
  WorkProjectPage,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

/** Projects of one organization (`X-Organization`, TMS-20). */
export const projectsService = {
  list: async (
    slug: string,
    query: ListWorkProjectsParams,
    options?: { silent?: boolean },
  ) => {
    const result = await apiClient.GET("/v1/work/projects", {
      params: { header: { "X-Organization": slug }, query },
    });
    return unwrap<WorkProjectPage>(result, options);
  },
};

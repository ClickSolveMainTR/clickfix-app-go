import type {
  WorkTaskDetail,
  WorkTaskInput,
  WorkTaskPage,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };

/** Tasks of a project (TMS-22). */
export const tasksService = {
  list: async (
    slug: string,
    project: string,
    query: { limit: number; q?: string },
  ) => {
    const result = await apiClient.GET("/v1/work/projects/{uuid}/tasks", {
      params: { header: header(slug), path: { uuid: project }, query },
    });
    return unwrap<WorkTaskPage>(result, silent);
  },

  create: async (slug: string, project: string, body: WorkTaskInput) => {
    const result = await apiClient.POST("/v1/work/projects/{uuid}/tasks", {
      params: { header: header(slug), path: { uuid: project } },
      body,
    });
    return unwrap<WorkTaskDetail>(result, silent);
  },
};

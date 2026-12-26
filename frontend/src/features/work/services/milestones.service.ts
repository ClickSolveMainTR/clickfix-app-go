import type {
  WorkMilestone,
  WorkMilestoneCreate,
  WorkMilestoneDetail,
  WorkMilestoneList,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };
const at = (slug: string, uuid: string) => ({
  params: { header: header(slug), path: { uuid } },
});

/** Milestones of a project (TMS-33). */
export const milestonesService = {
  list: async (slug: string, project: string) =>
    unwrap<WorkMilestoneList>(
      await apiClient.GET(
        "/v1/work/projects/{uuid}/milestones",
        at(slug, project),
      ),
      silent,
    ),

  get: async (slug: string, uuid: string) =>
    unwrap<WorkMilestoneDetail>(
      await apiClient.GET("/v1/work/milestones/{uuid}", at(slug, uuid)),
      silent,
    ),

  create: async (slug: string, project: string, body: WorkMilestoneCreate) =>
    unwrap<WorkMilestone>(
      await apiClient.POST("/v1/work/projects/{uuid}/milestones", {
        ...at(slug, project),
        body,
      }),
      silent,
    ),

  update: async (slug: string, uuid: string, body: WorkMilestoneCreate) =>
    unwrap<WorkMilestone>(
      await apiClient.PATCH("/v1/work/milestones/{uuid}", {
        ...at(slug, uuid),
        body,
      }),
      silent,
    ),

  remove: async (slug: string, uuid: string) =>
    unwrap<unknown>(
      await apiClient.DELETE("/v1/work/milestones/{uuid}", at(slug, uuid)),
      silent,
    ),

  setTask: async (slug: string, task: string, milestone: string | null) =>
    unwrap<unknown>(
      await apiClient.PUT("/v1/work/tasks/{uuid}/milestone", {
        ...at(slug, task),
        body: { milestone_uuid: milestone },
      }),
      silent,
    ),
};

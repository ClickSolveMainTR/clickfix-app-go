import type {
  WorkSprint,
  WorkSprintCloseResult,
  WorkSprintCreate,
  WorkSprintDetail,
  WorkSprintList,
  WorkSprintPatch,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };
const at = (slug: string, uuid: string) => ({
  params: { header: header(slug), path: { uuid } },
});

/** Sprints of a project (TMS-32). */
export const sprintsService = {
  list: async (slug: string, project: string) =>
    unwrap<WorkSprintList>(
      await apiClient.GET(
        "/v1/work/projects/{uuid}/sprints",
        at(slug, project),
      ),
      silent,
    ),

  get: async (slug: string, uuid: string) =>
    unwrap<WorkSprintDetail>(
      await apiClient.GET("/v1/work/sprints/{uuid}", at(slug, uuid)),
      silent,
    ),

  create: async (slug: string, project: string, body: WorkSprintCreate) =>
    unwrap<WorkSprint>(
      await apiClient.POST("/v1/work/projects/{uuid}/sprints", {
        ...at(slug, project),
        body,
      }),
      silent,
    ),

  update: async (slug: string, uuid: string, body: WorkSprintPatch) =>
    unwrap<WorkSprint>(
      await apiClient.PATCH("/v1/work/sprints/{uuid}", {
        ...at(slug, uuid),
        body,
      }),
      silent,
    ),

  remove: async (slug: string, uuid: string) =>
    unwrap<unknown>(
      await apiClient.DELETE("/v1/work/sprints/{uuid}", at(slug, uuid)),
      silent,
    ),

  start: async (slug: string, uuid: string) =>
    unwrap<WorkSprint>(
      await apiClient.POST("/v1/work/sprints/{uuid}/start", at(slug, uuid)),
      silent,
    ),

  close: async (slug: string, uuid: string, toBacklog: boolean) =>
    unwrap<WorkSprintCloseResult>(
      await apiClient.POST("/v1/work/sprints/{uuid}/close", {
        ...at(slug, uuid),
        body: { to_backlog: toBacklog },
      }),
      silent,
    ),

  setTask: async (slug: string, task: string, sprint: string | null) =>
    unwrap<unknown>(
      await apiClient.PUT("/v1/work/tasks/{uuid}/sprint", {
        ...at(slug, task),
        body: { sprint_uuid: sprint },
      }),
      silent,
    ),
};

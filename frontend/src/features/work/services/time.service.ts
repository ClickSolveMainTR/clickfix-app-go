import type {
  WorkProjectTime,
  WorkTaskTime,
  WorkTimeEntry,
  WorkTimeInput,
  WorkTimer,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };
const at = (slug: string, uuid: string) => ({
  params: { header: header(slug), path: { uuid } },
});

/** Time tracking (TMS-31). */
export const timeService = {
  project: async (slug: string, uuid: string) =>
    unwrap<WorkProjectTime>(
      await apiClient.GET("/v1/work/projects/{uuid}/time", at(slug, uuid)),
      silent,
    ),

  task: async (slug: string, uuid: string) =>
    unwrap<WorkTaskTime>(
      await apiClient.GET("/v1/work/tasks/{uuid}/time", at(slug, uuid)),
      silent,
    ),

  running: async (slug: string) =>
    unwrap<WorkTimer>(
      await apiClient.GET("/v1/work/timer", {
        params: { header: header(slug) },
      }),
      silent,
    ),

  start: async (slug: string, task: string) =>
    unwrap<WorkTimeEntry>(
      await apiClient.POST("/v1/work/tasks/{uuid}/timer", {
        ...at(slug, task),
        body: {},
      }),
      silent,
    ),

  stop: async (slug: string) =>
    unwrap<WorkTimeEntry>(
      await apiClient.POST("/v1/work/timer/stop", {
        params: { header: header(slug) },
      }),
      silent,
    ),

  add: async (
    slug: string,
    task: string,
    body: Required<Pick<WorkTimeInput, "started_at" | "ended_at">> &
      WorkTimeInput,
  ) =>
    unwrap<WorkTimeEntry>(
      await apiClient.POST("/v1/work/tasks/{uuid}/time", {
        ...at(slug, task),
        body,
      }),
      silent,
    ),

  update: async (slug: string, uuid: string, body: WorkTimeInput) =>
    unwrap<WorkTimeEntry>(
      await apiClient.PATCH("/v1/work/time-entries/{uuid}", {
        ...at(slug, uuid),
        body,
      }),
      silent,
    ),

  remove: async (slug: string, uuid: string) =>
    unwrap<unknown>(
      await apiClient.DELETE("/v1/work/time-entries/{uuid}", at(slug, uuid)),
      silent,
    ),
};

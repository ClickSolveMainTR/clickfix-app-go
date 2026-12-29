import type {
  WorkGoal,
  WorkGoalDetail,
  WorkGoalInput,
  WorkGoalList,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };
const at = (slug: string, uuid: string) => ({
  params: { header: header(slug), path: { uuid } },
});

export type GoalLink = { goal: string; item: string; linked: boolean };

/** Goals (TMS-34). */
export const goalsService = {
  list: async (slug: string) =>
    unwrap<WorkGoalList>(
      await apiClient.GET("/v1/work/goals", {
        params: { header: header(slug) },
      }),
      silent,
    ),

  get: async (slug: string, uuid: string) =>
    unwrap<WorkGoalDetail>(
      await apiClient.GET("/v1/work/goals/{uuid}", at(slug, uuid)),
      silent,
    ),

  create: async (slug: string, body: WorkGoalInput) =>
    unwrap<WorkGoal>(
      await apiClient.POST("/v1/work/goals", {
        params: { header: header(slug) },
        body,
      }),
      silent,
    ),

  update: async (slug: string, uuid: string, body: WorkGoalInput) =>
    unwrap<WorkGoal>(
      await apiClient.PATCH("/v1/work/goals/{uuid}", {
        ...at(slug, uuid),
        body,
      }),
      silent,
    ),

  remove: async (slug: string, uuid: string) =>
    unwrap<unknown>(
      await apiClient.DELETE("/v1/work/goals/{uuid}", at(slug, uuid)),
      silent,
    ),

  setTask: async (slug: string, { goal, item, linked }: GoalLink) => {
    const init = {
      params: {
        header: header(slug),
        path: { uuid: goal, task_uuid: item },
      },
    };
    const path = "/v1/work/goals/{uuid}/tasks/{task_uuid}";
    return unwrap<unknown>(
      linked
        ? await apiClient.PUT(path, init)
        : await apiClient.DELETE(path, init),
      silent,
    );
  },

  setMilestone: async (slug: string, { goal, item, linked }: GoalLink) => {
    const init = {
      params: {
        header: header(slug),
        path: { uuid: goal, milestone_uuid: item },
      },
    };
    const path = "/v1/work/goals/{uuid}/milestones/{milestone_uuid}";
    return unwrap<unknown>(
      linked
        ? await apiClient.PUT(path, init)
        : await apiClient.DELETE(path, init),
      silent,
    );
  },
};

import type { operations } from "@/generated/api";
import { apiClient, unwrap } from "@/lib/api/client";

export type WorkOverview =
  operations["getWorkOverview"]["responses"][200]["content"]["application/json"]["data"];

export const workService = {
  getOverview: async (slug: string, options?: { silent?: boolean }) => {
    const result = await apiClient.GET("/v1/work", {
      params: {
        header: {
          "X-Organization": slug,
        },
      },
    });
    return unwrap<WorkOverview>(result, options);
  },
};

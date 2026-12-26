import type {
  WorkAccessGrant,
  WorkAccessReview,
  WorkAccessReviewPage,
  WorkAccessReviewPersonPage,
  WorkAccessReviewSettings,
  WorkMemberAccess,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const silent = { silent: true };
const header = (slug: string) => ({ "X-Organization": slug });

type Page = { limit: number; offset: number };

/** Quarterly access reviews (TMS-88). Reads leave their errors to the screen. */
export const accessReviewsService = {
  settings: async (slug: string) => {
    const result = await apiClient.GET("/v1/work/access-reviews/settings", {
      params: { header: header(slug) },
    });
    return unwrap<WorkAccessReviewSettings>(result, silent);
  },

  saveSettings: async (slug: string, enabled: boolean) => {
    const result = await apiClient.PUT("/v1/work/access-reviews/settings", {
      params: { header: header(slug) },
      body: { enabled },
    });
    return unwrap<WorkAccessReviewSettings>(result);
  },

  list: async (
    slug: string,
    query: Page & { status?: WorkAccessReview["status"] },
  ) => {
    const result = await apiClient.GET("/v1/work/access-reviews", {
      params: { header: header(slug), query },
    });
    return unwrap<WorkAccessReviewPage>(result, silent);
  },

  get: async (slug: string, uuid: string) => {
    const result = await apiClient.GET("/v1/work/access-reviews/{uuid}", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkAccessReview>(result, silent);
  },

  people: async (slug: string, uuid: string, query: Page) => {
    const result = await apiClient.GET(
      "/v1/work/access-reviews/{uuid}/people",
      { params: { header: header(slug), path: { uuid }, query } },
    );
    return unwrap<WorkAccessReviewPersonPage>(result, silent);
  },

  access: async (
    slug: string,
    uuid: string,
    userUuid: string,
    query: Page & { q?: string },
  ) => {
    const result = await apiClient.GET(
      "/v1/work/access-reviews/{uuid}/people/{userUuid}/access",
      { params: { header: header(slug), path: { uuid, userUuid }, query } },
    );
    return unwrap<WorkMemberAccess>(result, silent);
  },

  grants: async (slug: string, uuid: string, userUuid: string) => {
    const result = await apiClient.GET(
      "/v1/work/access-reviews/{uuid}/people/{userUuid}/grants",
      { params: { header: header(slug), path: { uuid, userUuid } } },
    );
    return unwrap<{ items: WorkAccessGrant[] }>(result, silent);
  },

  review: async (slug: string, uuid: string, userUuid: string) => {
    const result = await apiClient.POST(
      "/v1/work/access-reviews/{uuid}/people/{userUuid}/review",
      { params: { header: header(slug), path: { uuid, userUuid } } },
    );
    return unwrap<WorkAccessReview>(result);
  },
};

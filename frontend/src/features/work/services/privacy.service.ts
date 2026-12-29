import type {
  WorkDestructionReportPage,
  WorkOwnPrivacyNotice,
  WorkPrivacyAudience,
  WorkPrivacyInventory,
  WorkPrivacyNotice,
  WorkPrivacyNoticeInput,
  WorkPrivacyNoticePage,
  WorkPrivacyPersonPage,
  WorkPrivacySubject,
  WorkSubjectRequest,
  WorkSubjectRequestInput,
  WorkSubjectRequestPage,
  WorkRetention,
  WorkRetentionPeriods,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };

/** Privacy notices, the personal data inventory (TMS-82) and retention (TMS-83). */
export const privacyService = {
  own: async (slug: string) => {
    const result = await apiClient.GET("/v1/work/privacy/notice", {
      params: { header: header(slug) },
    });
    return unwrap<WorkOwnPrivacyNotice>(result, silent);
  },

  read: async (slug: string, uuid: string) => {
    const result = await apiClient.POST(
      "/v1/work/privacy/notices/{uuid}/read",
      { params: { header: header(slug), path: { uuid } } },
    );
    return unwrap<WorkOwnPrivacyNotice>(result, silent);
  },

  list: async (
    slug: string,
    query: { audience: WorkPrivacyAudience; limit: number },
  ) => {
    const result = await apiClient.GET("/v1/work/privacy/notices", {
      params: { header: header(slug), query },
    });
    return unwrap<WorkPrivacyNoticePage>(result, silent);
  },

  publish: async (slug: string, body: WorkPrivacyNoticeInput) => {
    const result = await apiClient.POST("/v1/work/privacy/notices", {
      params: { header: header(slug) },
      body,
    });
    return unwrap<WorkPrivacyNotice>(result, silent);
  },

  people: async (
    slug: string,
    uuid: string,
    query: { status: "read" | "unread"; limit: number; offset: number },
  ) => {
    const result = await apiClient.GET(
      "/v1/work/privacy/notices/{uuid}/reads",
      { params: { header: header(slug), path: { uuid }, query } },
    );
    return unwrap<WorkPrivacyPersonPage>(result, silent);
  },

  inventory: async (slug: string) => {
    const result = await apiClient.GET("/v1/work/privacy/inventory", {
      params: { header: header(slug) },
    });
    return unwrap<WorkPrivacyInventory>(result, silent);
  },

  subjects: async (slug: string, q: string) => {
    const result = await apiClient.GET("/v1/work/privacy/subjects", {
      params: { header: header(slug), query: { q } },
    });
    return unwrap<{ items: WorkPrivacySubject[] }>(result, silent);
  },

  requests: async (slug: string, query: { limit: number; offset: number }) => {
    const result = await apiClient.GET("/v1/work/privacy/requests", {
      params: { header: header(slug), query },
    });
    return unwrap<WorkSubjectRequestPage>(result, silent);
  },

  createRequest: async (slug: string, body: WorkSubjectRequestInput) => {
    const result = await apiClient.POST("/v1/work/privacy/requests", {
      params: { header: header(slug) },
      body,
    });
    return unwrap<WorkSubjectRequest>(result);
  },

  downloadRequest: async (slug: string, uuid: string) => {
    const result = await apiClient.GET(
      "/v1/work/privacy/requests/{uuid}/download",
      { params: { header: header(slug), path: { uuid } }, parseAs: "blob" },
    );
    return unwrap<Blob>(result, silent);
  },

  retention: async (slug: string) => {
    const result = await apiClient.GET("/v1/work/retention", {
      params: { header: header(slug) },
    });
    return unwrap<WorkRetention>(result, silent);
  },

  saveRetention: async (slug: string, body: WorkRetentionPeriods) => {
    const result = await apiClient.PUT("/v1/work/retention", {
      params: { header: header(slug) },
      body,
      // The client repeats the request after a step-up; a sent body cannot be
      // sent again, so a copy goes out first.
      fetch: (request) => fetch(request.clone()),
    });
    return unwrap<WorkRetention>(result, silent);
  },

  destructionReports: async (
    slug: string,
    query: { limit: number; offset: number },
  ) => {
    const result = await apiClient.GET("/v1/work/retention/reports", {
      params: { header: header(slug), query },
    });
    return unwrap<WorkDestructionReportPage>(result, silent);
  },
};

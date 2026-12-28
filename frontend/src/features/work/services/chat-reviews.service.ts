import type {
  WorkChatReview,
  WorkChatReviewChannelPage,
  WorkChatReviewInput,
  WorkChatReviewMessagePage,
  WorkChatReviewPage,
  WorkChatReviewRejection,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const silent = { silent: true };
const header = (slug: string) => ({ "X-Organization": slug });

type Page = { limit: number; offset: number };
export type ChatReviewBox = "to_decide" | "mine";

/** Reviews of work channels (TMS-64). Reads and forms show their own errors. */
export const chatReviewsService = {
  channels: async (slug: string, q: string) => {
    const result = await apiClient.GET("/v1/work/chat-reviews/channels", {
      params: { header: header(slug), query: { q, limit: 20, offset: 0 } },
    });
    return unwrap<WorkChatReviewChannelPage>(result, silent);
  },

  list: async (
    slug: string,
    query: Page & { box: ChatReviewBox; status?: WorkChatReview["status"] },
  ) => {
    const result = await apiClient.GET("/v1/work/chat-reviews", {
      params: { header: header(slug), query },
    });
    return unwrap<WorkChatReviewPage>(result, silent);
  },

  get: async (slug: string, uuid: string) => {
    const result = await apiClient.GET("/v1/work/chat-reviews/{uuid}", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkChatReview>(result, silent);
  },

  create: async (slug: string, body: WorkChatReviewInput) => {
    const result = await apiClient.POST("/v1/work/chat-reviews", {
      params: { header: header(slug) },
      body,
    });
    return unwrap<WorkChatReview>(result, silent);
  },

  approve: async (slug: string, uuid: string) => {
    const result = await apiClient.POST(
      "/v1/work/chat-reviews/{uuid}/approve",
      { params: { header: header(slug), path: { uuid } } },
    );
    return unwrap<WorkChatReview>(result);
  },

  reject: async (slug: string, uuid: string, body: WorkChatReviewRejection) => {
    const result = await apiClient.POST("/v1/work/chat-reviews/{uuid}/reject", {
      params: { header: header(slug), path: { uuid } },
      body,
    });
    return unwrap<WorkChatReview>(result, silent);
  },

  cancel: async (slug: string, uuid: string) => {
    const result = await apiClient.POST("/v1/work/chat-reviews/{uuid}/cancel", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkChatReview>(result);
  },

  revoke: async (slug: string, uuid: string) => {
    const result = await apiClient.POST("/v1/work/chat-reviews/{uuid}/revoke", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkChatReview>(result);
  },

  /** Every call is written to the audit log. */
  messages: async (slug: string, uuid: string, query: Page) => {
    const result = await apiClient.GET(
      "/v1/work/chat-reviews/{uuid}/messages",
      { params: { header: header(slug), path: { uuid }, query } },
    );
    return unwrap<WorkChatReviewMessagePage>(result, silent);
  },

  /** Every call is written to the audit log. */
  fileUrl: async (
    slug: string,
    uuid: string,
    messageUuid: string,
    attachmentUuid: string,
  ) => {
    const result = await apiClient.POST(
      "/v1/work/chat-reviews/{uuid}/messages/{messageUuid}/attachments/{attachmentUuid}/signed-url",
      {
        params: {
          header: header(slug),
          path: { uuid, messageUuid, attachmentUuid },
        },
      },
    );
    return unwrap<{ url: string; expires_at: string }>(result, silent);
  },
};

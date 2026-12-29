import type {
  WorkChannel,
  WorkChannelAvailableList,
  WorkChannelMessage,
  WorkChannelMessageEditInput,
  WorkChannelMessagePage,
  WorkChannelOpenInput,
  WorkChannelPage,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

type Options = { silent?: boolean };

const header = (slug: string) => ({ "X-Organization": slug });

/** Work management chat channels (`/v1/tenant/work/channels`, TMS-39). */
export const channelsService = {
  list: async (
    slug: string,
    query: { limit?: number; offset?: number } = { limit: 100, offset: 0 },
    options?: Options,
  ) => {
    const result = await apiClient.GET("/v1/tenant/work/channels", {
      params: { header: header(slug), query },
    });
    return unwrap<WorkChannelPage>(result, options);
  },

  available: async (slug: string, options?: Options) => {
    const result = await apiClient.GET("/v1/tenant/work/channels/available", {
      params: { header: header(slug) },
    });
    return unwrap<WorkChannelAvailableList>(result, options);
  },

  open: async (slug: string, body: WorkChannelOpenInput, options?: Options) => {
    const result = await apiClient.POST("/v1/tenant/work/channels", {
      params: { header: header(slug) },
      body,
    });
    return unwrap<WorkChannel>(result, options);
  },

  messages: async (
    slug: string,
    uuid: string,
    query: { limit?: number; offset?: number } = { limit: 50, offset: 0 },
    options?: Options,
  ) => {
    const result = await apiClient.GET(
      "/v1/tenant/work/channels/{uuid}/messages",
      {
        params: { header: header(slug), path: { uuid }, query },
      },
    );
    return unwrap<WorkChannelMessagePage>(result, options);
  },

  replies: async (
    slug: string,
    uuid: string,
    messageUuid: string,
    options?: Options,
  ) => {
    const result = await apiClient.GET(
      "/v1/tenant/work/channels/{uuid}/messages/{messageUuid}/replies",
      {
        params: {
          header: header(slug),
          path: { uuid, messageUuid },
          query: { limit: 100 },
        },
      },
    );
    return unwrap<WorkChannelMessagePage>(result, options);
  },

  upload: async (
    slug: string,
    uuid: string,
    messageUuid: string,
    file: File,
    options?: Options,
  ) => {
    const form = new FormData();
    form.append("file", file);
    const result = await apiClient.POST(
      "/v1/tenant/work/channels/{uuid}/messages/{messageUuid}/attachments",
      {
        params: { header: header(slug), path: { uuid, messageUuid } },
        body: form as never,
        bodySerializer: (body: unknown) => body as FormData,
      },
    );
    return unwrap<unknown>(result, options);
  },

  fileUrl: async (
    slug: string,
    uuid: string,
    messageUuid: string,
    attachmentUuid: string,
    options?: Options,
  ) => {
    const result = await apiClient.POST(
      "/v1/tenant/work/channels/{uuid}/messages/{messageUuid}/attachments/{attachmentUuid}/signed-url",
      {
        params: {
          header: header(slug),
          path: { uuid, messageUuid, attachmentUuid },
        },
      },
    );
    return unwrap<{ url: string }>(result, options);
  },

  postMessage: async (
    slug: string,
    uuid: string,
    body: string,
    options?: Options,
    parentUuid?: string,
  ) => {
    const result = await apiClient.POST(
      "/v1/tenant/work/channels/{uuid}/messages",
      {
        params: { header: header(slug), path: { uuid } },
        body: {
          body,
          client_id: crypto.randomUUID(),
          ...(parentUuid ? { parent_uuid: parentUuid } : {}),
        },
      },
    );
    return unwrap<WorkChannelMessage>(result, options);
  },

  editMessage: async (
    slug: string,
    uuid: string,
    messageUuid: string,
    body: WorkChannelMessageEditInput,
    options?: Options,
  ) => {
    const result = await apiClient.PATCH(
      "/v1/tenant/work/channels/{uuid}/messages/{messageUuid}",
      {
        params: { header: header(slug), path: { uuid, messageUuid } },
        body,
      },
    );
    return unwrap<WorkChannelMessage>(result, options);
  },

  deleteMessage: async (
    slug: string,
    uuid: string,
    messageUuid: string,
    options?: Options,
  ) => {
    const result = await apiClient.DELETE(
      "/v1/tenant/work/channels/{uuid}/messages/{messageUuid}",
      {
        params: { header: header(slug), path: { uuid, messageUuid } },
      },
    );
    return unwrap<{ status: string }>(result, options);
  },

  markRead: async (slug: string, uuid: string, options?: Options) => {
    const result = await apiClient.POST(
      "/v1/tenant/work/channels/{uuid}/read",
      {
        params: { header: header(slug), path: { uuid } },
      },
    );
    return unwrap<{ read: boolean }>(result, options);
  },
};

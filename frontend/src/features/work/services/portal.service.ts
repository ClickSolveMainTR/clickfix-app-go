import createClient from "openapi-fetch";

import { apiConfig } from "@/config/api";
import type {
  WorkOwnPrivacyNotice,
  WorkPortalCategory,
  WorkPortalMe,
  WorkPortalMessagePage,
  WorkPortalProject,
  WorkPortalRequest,
  WorkPortalRequestPage,
} from "@/features/work/types";
import type { paths } from "@/generated/api";
import { unwrap } from "@/lib/api/client";

/**
 * A client of its own: the panel's one renews and ends the panel session on a
 * 401, and here a 401 only means that the customer has to sign in. The BFF
 * adds the portal session.
 */
const client = createClient<paths>({
  baseUrl: apiConfig.baseUrl,
  credentials: "same-origin",
});

/** The pages show every error themselves. */
const silent = { silent: true };

export const PORTAL_PAGE = 20;
export const PORTAL_MESSAGE_PAGE = 50;

/** `key` is new for each message: sent twice, a message is stored once. */
export type PortalMessage = { content: string; key: string; files: File[] };

function multipart(
  { files, ...message }: PortalMessage,
  extra: Record<string, string | undefined> = {},
) {
  const form = new FormData();
  for (const [name, value] of Object.entries({ ...extra, ...message })) {
    if (value) form.append(name, value);
  }
  for (const file of files) form.append("files", file);
  return {
    body: form as never,
    bodySerializer: (body: unknown) => body as FormData,
  };
}

/** The customer's support portal (TMS-47). */
export const portalService = {
  requestCode: async (organization: string, email: string) =>
    unwrap(
      await client.POST("/v1/work/portal/{organization}/auth/code", {
        params: { path: { organization } },
        body: { email },
      }),
      silent,
    ),

  verify: async (organization: string, email: string, code: string) =>
    unwrap<{ account: WorkPortalMe }>(
      await client.POST("/v1/work/portal/{organization}/auth/verify", {
        params: { path: { organization } },
        body: { email, code },
      }),
      silent,
    ),

  logout: async (organization: string) =>
    unwrap(
      await client.POST("/v1/work/portal/{organization}/auth/logout", {
        params: { path: { organization } },
      }),
      silent,
    ),

  me: async (organization: string) =>
    unwrap<WorkPortalMe>(
      await client.GET("/v1/work/portal/{organization}/me", {
        params: { path: { organization } },
      }),
      silent,
    ),

  notice: async (organization: string) =>
    unwrap<WorkOwnPrivacyNotice>(
      await client.GET("/v1/work/portal/{organization}/privacy-notice", {
        params: { path: { organization } },
      }),
      silent,
    ),

  readNotice: async (organization: string, uuid: string) =>
    unwrap<WorkOwnPrivacyNotice>(
      await client.POST(
        "/v1/work/portal/{organization}/privacy-notices/{uuid}/read",
        { params: { path: { organization, uuid } } },
      ),
      silent,
    ),

  projects: async (organization: string) =>
    unwrap<{ items: WorkPortalProject[] }>(
      await client.GET("/v1/work/portal/{organization}/projects", {
        params: { path: { organization } },
      }),
      silent,
    ),

  categories: async (organization: string, uuid: string) =>
    unwrap<{ items: WorkPortalCategory[] }>(
      await client.GET(
        "/v1/work/portal/{organization}/projects/{uuid}/request-categories",
        { params: { path: { organization, uuid } } },
      ),
      silent,
    ),

  requests: async (organization: string, uuid: string, offset: number) =>
    unwrap<WorkPortalRequestPage>(
      await client.GET(
        "/v1/work/portal/{organization}/projects/{uuid}/requests",
        {
          params: {
            path: { organization, uuid },
            query: { limit: PORTAL_PAGE, offset },
          },
        },
      ),
      silent,
    ),

  create: async (
    organization: string,
    uuid: string,
    input: PortalMessage & { subject: string; category_uuid?: string },
  ) => {
    const { subject, category_uuid, ...message } = input;
    return unwrap<WorkPortalRequest>(
      await client.POST(
        "/v1/work/portal/{organization}/projects/{uuid}/requests",
        {
          params: { path: { organization, uuid } },
          ...multipart(message, { subject, category_uuid }),
        },
      ),
      silent,
    );
  },

  request: async (organization: string, uuid: string) =>
    unwrap<WorkPortalRequest>(
      await client.GET("/v1/work/portal/{organization}/requests/{uuid}", {
        params: { path: { organization, uuid } },
      }),
      silent,
    ),

  messages: async (organization: string, uuid: string, offset: number) =>
    unwrap<WorkPortalMessagePage>(
      await client.GET(
        "/v1/work/portal/{organization}/requests/{uuid}/messages",
        {
          params: {
            path: { organization, uuid },
            query: { limit: PORTAL_MESSAGE_PAGE, offset },
          },
        },
      ),
      silent,
    ),

  reply: async (organization: string, uuid: string, message: PortalMessage) =>
    unwrap<WorkPortalRequest>(
      await client.POST(
        "/v1/work/portal/{organization}/requests/{uuid}/messages",
        { params: { path: { organization, uuid } }, ...multipart(message) },
      ),
      silent,
    ),

  /** Opens a file through its short-lived link. */
  openFile: async (organization: string, uuid: string, file: string) => {
    // The tab opens inside the click: after an await it counts as a popup.
    const tab = window.open("about:blank", "_blank");
    if (tab) tab.opener = null;
    try {
      const link = await unwrap<{ url: string }>(
        await client.POST(
          "/v1/work/portal/{organization}/requests/{uuid}/attachments/{attachment_uuid}/signed-url",
          {
            params: { path: { organization, uuid, attachment_uuid: file } },
            body: {},
          },
        ),
        silent,
      );
      const url = `${apiConfig.baseUrl}${link.url}`;
      if (tab) tab.location.href = url;
      else window.open(url, "_blank", "noopener");
    } catch (error) {
      tab?.close();
      throw error;
    }
  },
};

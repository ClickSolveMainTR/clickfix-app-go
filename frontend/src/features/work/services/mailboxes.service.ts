import type {
  WorkMailbox,
  WorkMailboxInput,
  WorkProjectMailbox,
} from "@/features/work/types";
import { apiClient, unwrap } from "@/lib/api/client";

const header = (slug: string) => ({ "X-Organization": slug });
const silent = { silent: true };

/** E-mail inboxes of projects and departments (TMS-48). */
export const mailboxesService = {
  list: async (slug: string, project: string) => {
    const result = await apiClient.GET("/v1/work/projects/{uuid}/mailboxes", {
      params: { header: header(slug), path: { uuid: project } },
    });
    return (await unwrap<{ items: WorkProjectMailbox[] }>(result, silent))
      .items;
  },

  /** `uuid` is that of the channel, here and below. */
  get: async (slug: string, uuid: string) => {
    const result = await apiClient.GET("/v1/work/mailboxes/{uuid}", {
      params: { header: header(slug), path: { uuid } },
    });
    return unwrap<WorkMailbox>(result, silent);
  },

  set: async (slug: string, uuid: string, body: WorkMailboxInput) => {
    const result = await apiClient.PUT("/v1/work/mailboxes/{uuid}", {
      params: { header: header(slug), path: { uuid } },
      body,
    });
    return unwrap<WorkMailbox>(result, silent);
  },
};

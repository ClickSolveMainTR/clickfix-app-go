import type {
  MessoraConnection,
  MessoraConnections,
} from "@/features/channels/types";
import { tenantRequest } from "@/lib/api/tenant-request";

const BASE = "/v1/tenant/channels/messora";

/** WhatsApp through Messora (MCF-2): connections of one organization. */
export const messoraService = {
  list(slug: string) {
    return tenantRequest<MessoraConnections>(
      slug,
      "GET",
      `${BASE}/connections`,
    );
  },
  /** Starts the OAuth flow; the answer is Messora's consent page. */
  connect(slug: string) {
    return tenantRequest<{ url: string }>(slug, "POST", `${BASE}/connect`, {
      body: { accept_terms: true },
    });
  },
  refresh(slug: string, uuid: string) {
    return tenantRequest<MessoraConnection>(
      slug,
      "POST",
      `${BASE}/connections/${uuid}/refresh`,
    );
  },
  revoke(slug: string, uuid: string) {
    return tenantRequest<MessoraConnection>(
      slug,
      "DELETE",
      `${BASE}/connections/${uuid}`,
    );
  },
};

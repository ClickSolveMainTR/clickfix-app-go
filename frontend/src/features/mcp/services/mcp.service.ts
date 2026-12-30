import type { components } from "@/generated/api";
import { apiClient, unwrap } from "@/lib/api";
import { tenantRequest } from "@/lib/api/tenant-request";

import type { DecideBody } from "../lib/consent";

/**
 * MCP connection (CF-173): the consent screen and the connected apps of the
 * signed-in member (`/v1/mcp/*`, same-origin through the panel BFF with its
 * CSRF check). No call here returns or sends a token: MCP clients get theirs
 * from the OAuth endpoints.
 */

/** `GET /v1/tenant/mcp/guide`: addresses and the member's tools in the organization. */
export type McpGuide = components["schemas"]["MCPGuide"];

/** `GET /v1/mcp/consent/{uuid}` (`mcpauth/model`, `Consent`). */
export type McpConsent = {
  request_uuid: string;
  client_id: string;
  client_name: string;
  redirect_host: string;
  /** The answer goes to a program on the member's own computer. */
  redirect_loopback: boolean;
  access_ttl_seconds: number;
  refresh_ttl_seconds: number;
  resource: string;
  resource_url: string;
  layer: string;
  scopes: string[];
  write_requested: boolean;
  organizations: {
    uuid: string;
    slug: string;
    name: string;
    tool_count: number | null;
    can_write: boolean;
  }[];
  expires_at: string;
};

/** `GET /v1/mcp/grants` row (`mcpauth/model`, `Grant`): one connected app. */
export type McpGrant = {
  uuid: string;
  client_id: string;
  client_name: string;
  resource: string;
  layer: string;
  scopes: string[];
  organization_uuid: string | null;
  organization_name: string | null;
  organization_slug: string | null;
  created_at: string;
  last_used_at: string | null;
};

type Page<T> = { items: T[]; total: number; limit: number; offset: number };

/** `GET /v1/tenant/mcp/connections` row (TMS-71): a member's connected app. */
export type McpConnection = components["schemas"]["MCPOrganizationGrant"];

/** `GET /v1/tenant/mcp/connections/{uuid}/activity` row: one tool call. */
export type McpActivity = components["schemas"]["MCPGrantActivity"];

export const mcpService = {
  /** Organization-scoped; needs `tenant.settings.read` (the MCP connect permission). */
  guide: (slug: string) =>
    tenantRequest<McpGuide>(slug, "GET", "/v1/tenant/mcp/guide", {
      silent: true,
    }),

  async grants(limit = 100, offset = 0) {
    return unwrap<Page<McpGrant>>(
      await apiClient.GET("/v1/mcp/grants", {
        params: { query: { limit, offset } as never },
      }),
      { silent: true },
    );
  },

  async revokeGrant(uuid: string) {
    return unwrap(
      await apiClient.DELETE("/v1/mcp/grants/{uuid}", {
        params: { path: { uuid } },
      }),
    );
  },

  /**
   * Connected apps of the organization (TMS-71): the member's own, or with
   * `all` every member's (organization admins only).
   */
  connections: (slug: string, view: "mine" | "all", limit = 100, offset = 0) =>
    tenantRequest<Page<McpConnection>>(
      slug,
      "GET",
      "/v1/tenant/mcp/connections",
      { query: { view, limit, offset }, silent: true },
    ),

  /** What the agent of a connection did, newest first. */
  activity: (slug: string, uuid: string, limit = 50, offset = 0) =>
    tenantRequest<Page<McpActivity>>(
      slug,
      "GET",
      `/v1/tenant/mcp/connections/${encodeURIComponent(uuid)}/activity`,
      { query: { limit, offset }, silent: true },
    ),

  /** Disconnects a connection of the organization (own, or any as admin). */
  revokeConnection: (slug: string, uuid: string) =>
    tenantRequest<void>(
      slug,
      "DELETE",
      `/v1/tenant/mcp/connections/${encodeURIComponent(uuid)}`,
    ),

  async consent(uuid: string) {
    return unwrap<McpConsent>(
      await apiClient.GET("/v1/mcp/consent/{uuid}", {
        params: { path: { uuid } },
      }),
      { silent: true },
    );
  },

  /** Approve or deny; the answer says where the browser goes next. */
  async decide(uuid: string, body: DecideBody) {
    return unwrap<{ redirect_url: string }>(
      await apiClient.POST("/v1/mcp/consent/{uuid}/decide", {
        params: { path: { uuid } },
        body: body as never,
      }),
      { silent: true },
    );
  },
};

export const mcpKeys = {
  guide: (org: string) => ["tenant", org, "mcp", "guide"] as const,
  grants: (user: string) => ["mcp", "grants", user] as const,
  connections: (org: string, view: string) =>
    ["tenant", org, "mcp", "connections", view] as const,
  activity: (org: string, uuid: string, offset: number) =>
    ["tenant", org, "mcp", "activity", uuid, offset] as const,
  consent: (uuid: string) => ["mcp", "consent", uuid] as const,
};

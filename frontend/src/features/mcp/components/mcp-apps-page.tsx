"use client";

import { Cable } from "lucide-react";

import { PageHeader } from "@/components/layout/page-header";
import { Permission } from "@/config/permissions";
import { useTenant } from "@/features/tenant/components/tenant-provider";
import { useLocale } from "@/providers/locale-provider";

import { ConnectedApps } from "./connected-apps";
import { OrganizationConnections } from "./organization-connections";

/**
 * MCP connection settings (CF-173): the MCP clients the member approved, with
 * the way to end one's access and, per connection, what its agent did
 * (TMS-71). Shown to members who may connect (`tenant.settings.read`, the
 * API's MCP connect permission); organization admins (`tenant.settings.write`)
 * also see every member's connections.
 */
export function McpAppsPage() {
  const { t } = useLocale();
  const { slug, permissions } = useTenant();
  const canConnect = permissions.includes(Permission.TenantSettingsRead);
  const isAdmin = permissions.includes(Permission.TenantSettingsWrite);
  return (
    <div className="space-y-6">
      <PageHeader
        icon={<Cable className="size-7" />}
        title={t("mcp.title")}
        description={t("mcp.description")}
      />
      {!slug ? null : !canConnect ? (
        <p className="text-muted-foreground text-sm">{t("mcp.forbidden")}</p>
      ) : (
        <>
          <ConnectedApps slug={slug} />
          {isAdmin ? <OrganizationConnections slug={slug} /> : null}
        </>
      )}
    </div>
  );
}

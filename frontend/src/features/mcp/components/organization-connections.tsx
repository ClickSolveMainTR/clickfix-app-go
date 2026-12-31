"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { isApiError } from "@/lib/api";
import { datetime } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

import {
  mcpKeys,
  mcpService,
  type McpConnection,
} from "../services/mcp.service";
import { AgentHistory } from "./agent-history";

/**
 * Admin view (TMS-71): every member's MCP connections in this organization,
 * what each agent did, and revoking one. Only for organization admins
 * (`tenant.settings.write`); the API refuses `view=all` to anyone else.
 */
export function OrganizationConnections({ slug }: { slug: string }) {
  const { t, locale } = useLocale();
  const qc = useQueryClient();
  const key = mcpKeys.connections(slug, "all");
  const [open, setOpen] = useState<string | null>(null);
  const [target, setTarget] = useState<McpConnection | null>(null);
  const list = useQuery({
    queryKey: key,
    queryFn: () => mcpService.connections(slug, "all"),
  });
  const revoke = useMutation({
    mutationFn: (uuid: string) => mcpService.revokeConnection(slug, uuid),
    onSuccess: () => appToast.success(t("mcp.apps.revoked")),
    onError: (error) =>
      appToast.error(isApiError(error) ? error.message : t("mcp.apps.failed")),
    onSettled: () => {
      setTarget(null);
      return qc.invalidateQueries({ queryKey: ["tenant", slug, "mcp"] });
    },
  });
  const items = list.data?.items ?? [];

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">{t("mcp.admin.title")}</CardTitle>
        <CardDescription>{t("mcp.admin.description")}</CardDescription>
      </CardHeader>
      <CardContent className="text-sm">
        {list.isLoading ? (
          <Loading label={t("common.loading")} />
        ) : list.isError ? (
          <ErrorState
            title={t("mcp.admin.error")}
            onRetry={() => void list.refetch()}
          />
        ) : items.length === 0 ? (
          <p className="text-muted-foreground">{t("mcp.admin.empty")}</p>
        ) : (
          <ul className="divide-y">
            {items.map((c) => (
              <li key={c.uuid} className="space-y-2 py-3 first:pt-0 last:pb-0">
                <div className="flex flex-wrap items-center gap-3">
                  <div className="min-w-0 flex-1 space-y-0.5">
                    <p className="font-medium break-words">
                      {c.client_name || c.client_id}
                    </p>
                    <p className="text-muted-foreground text-xs">
                      {[
                        `${c.user.name} ${c.user.surname}`.trim() ||
                          c.user.email,
                        c.scopes.includes("mcp:write")
                          ? t("mcp.apps.scope_write")
                          : t("mcp.apps.scope_read"),
                        c.last_used_at
                          ? t("mcp.apps.last_used", {
                              at: datetime(
                                c.last_used_at,
                                "dd.MM.yyyy HH:mm",
                                locale,
                              ),
                            })
                          : t("mcp.apps.never_used"),
                      ].join(" · ")}
                    </p>
                  </div>
                  <Button
                    size="sm"
                    variant="ghost"
                    aria-expanded={open === c.uuid}
                    onClick={() => setOpen(open === c.uuid ? null : c.uuid)}
                  >
                    {open === c.uuid
                      ? t("mcp.history.hide")
                      : t("mcp.history.show")}
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    className="text-destructive"
                    disabled={revoke.isPending}
                    onClick={() => setTarget(c)}
                  >
                    {t("mcp.apps.revoke")}
                  </Button>
                </div>
                {open === c.uuid ? (
                  <AgentHistory slug={slug} grant={c.uuid} />
                ) : null}
              </li>
            ))}
          </ul>
        )}
      </CardContent>
      <ConfirmDialog
        open={target !== null}
        title={t("mcp.admin.revoke_title", {
          name: target?.client_name || target?.client_id || "",
          user: target ? target.user.email : "",
        })}
        description={t("mcp.admin.revoke_description")}
        confirmLabel={t("mcp.apps.revoke")}
        variant="destructive"
        isPending={revoke.isPending}
        onConfirm={() =>
          target && !revoke.isPending && revoke.mutate(target.uuid)
        }
        onCancel={() => setTarget(null)}
      />
    </Card>
  );
}

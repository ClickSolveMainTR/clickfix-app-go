"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { useMemo, useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import {
  EntitySectionCard,
  EntityTable,
  useServerListState,
} from "@/components/entity";
import { createColumn } from "@/components/tables";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  useApproveMCPApproval,
  useMCPApprovals,
  useRejectMCPApproval,
} from "@/features/work/hooks/use-mcp-approvals";
import type { WorkMCPApproval } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

const ALL = "all";
const STATUS_VARIANT = {
  pending: "warning",
  approved: "success",
  rejected: "danger",
  used: "outline",
  expired: "outline",
} as const;
type Status = WorkMCPApproval["status"];
type Action = "approve" | "reject";

/** The arguments of the call as short "key: value" lines. */
function argumentLines(args: WorkMCPApproval["arguments"]): string[] {
  return Object.entries(args ?? {})
    .filter(([key]) => key !== "project_uuid")
    .map(
      ([key, value]) =>
        `${key}: ${typeof value === "string" ? value : JSON.stringify(value)}`,
    );
}

/**
 * Requests of the caller's own MCP connections (TMS-66, TMS-70): opening a
 * private project for an hour and running a sensitive tool once. They start
 * in the AI client; only the person who asked decides, here in the panel.
 */
export function MCPApprovalsCard() {
  const { t, locale } = useLocale();
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const { limit, offset } = listState.params;
  const [status, setStatus] = useState<Status | typeof ALL>("pending");
  const query = useMCPApprovals({
    status: status === ALL ? undefined : status,
    limit,
    offset,
  });
  const mutations = {
    approve: useApproveMCPApproval(),
    reject: useRejectMCPApproval(),
  };
  const [open, setOpen] = useState<{
    action: Action;
    approval: WorkMCPApproval;
  } | null>(null);
  const close = () => setOpen(null);

  const columns = useMemo(
    () =>
      [
        createColumn<WorkMCPApproval>({
          id: "request",
          accessorFn: (row) => row.tool,
          labelKey: "work.mcp_approvals.columns.request",
          enableSorting: false,
          gridPrimary: true,
          cell: ({ row: { original } }) => (
            <div className="min-w-0">
              <p className="text-sm font-medium">
                {t(`work.mcp_approvals.kinds.${original.kind}`)}
              </p>
              <p className="text-muted-foreground font-mono text-xs break-all">
                {original.tool}
              </p>
              {argumentLines(original.arguments).map((line) => (
                <p
                  key={line}
                  className="text-xs font-normal break-words whitespace-normal"
                >
                  {line}
                </p>
              ))}
              <p className="text-muted-foreground text-xs font-normal">
                {datetime(original.created_at, undefined, locale)}
              </p>
            </div>
          ),
        }),
        createColumn<WorkMCPApproval>({
          id: "project",
          accessorFn: (row) => row.project?.name ?? "",
          labelKey: "work.mcp_approvals.columns.project",
          enableSorting: false,
          cell: ({ row: { original } }) =>
            original.project ? (
              <div>
                <p className="font-medium">{original.project.name}</p>
                <p className="text-muted-foreground text-xs">
                  {original.project.key}
                </p>
              </div>
            ) : (
              <span className="text-muted-foreground">—</span>
            ),
        }),
        createColumn<WorkMCPApproval>({
          id: "client",
          accessorFn: (row) => row.client_name,
          labelKey: "work.mcp_approvals.columns.client",
          enableSorting: false,
          cell: ({ row: { original } }) => (
            <span className="text-sm break-words whitespace-normal">
              {original.client_name || t("work.mcp_approvals.client_unknown")}
            </span>
          ),
        }),
        createColumn<WorkMCPApproval>({
          accessorKey: "status",
          labelKey: "work.approvals.columns.status",
          enableSorting: false,
          cell: ({ row: { original } }) => (
            <div className="space-y-1">
              <Badge variant={STATUS_VARIANT[original.status]}>
                {t(`work.mcp_approvals.statuses.${original.status}`)}
              </Badge>
              {original.status === "pending" ||
              original.status === "approved" ? (
                <p className="text-muted-foreground text-xs">
                  {t(
                    original.status === "pending"
                      ? "work.mcp_approvals.decide_until"
                      : "work.mcp_approvals.open_until",
                    { date: datetime(original.expires_at, undefined, locale) },
                  )}
                </p>
              ) : null}
              {original.decision_reason ? (
                <p className="text-muted-foreground text-xs break-words whitespace-normal">
                  {original.decision_reason}
                </p>
              ) : null}
            </div>
          ),
        }),
        createColumn<WorkMCPApproval>({
          id: "actions",
          labelKey: "common.actions",
          enableSorting: false,
          meta: { headerClassName: "text-right" },
          cell: ({ row: { original } }) =>
            original.status === "pending" ? (
              <div className="flex flex-wrap justify-end gap-2">
                {(["reject", "approve"] as const).map((action) => (
                  <Button
                    key={action}
                    type="button"
                    size="sm"
                    variant={action === "approve" ? "default" : "outline"}
                    onClick={() => setOpen({ action, approval: original })}
                  >
                    {t(`work.approvals.${action}`)}
                  </Button>
                ))}
              </div>
            ) : null,
        }),
      ] as ColumnDef<WorkMCPApproval, unknown>[],
    [locale, t],
  );

  return (
    <EntitySectionCard
      title={t("work.mcp_approvals.title")}
      description={t("work.mcp_approvals.description")}
    >
      <EntityTable
        columns={columns}
        data={query.data?.items ?? []}
        getRowId={(row) => row.uuid}
        isLoading={query.isLoading}
        isError={query.isError}
        errorDescription={t("work.approvals.load_failed")}
        onRetry={() => void query.refetch()}
        emptyTitle={t(
          status === "pending"
            ? "work.approvals.empty_to_decide"
            : "work.approvals.empty",
        )}
        emptyDescription=""
        total={query.data?.total ?? 0}
        state={listState.tableState}
        features={{
          globalFilter: false,
          viewMode: false,
          columnFilters: false,
          rowSelection: false,
        }}
        toolbarExtra={
          <Select
            value={status}
            onValueChange={(next) => {
              setStatus(next as Status | typeof ALL);
              listState.setPagination((prev) => ({ ...prev, pageIndex: 0 }));
            }}
          >
            <SelectTrigger
              className="h-8 w-auto"
              aria-label={t("work.approvals.columns.status")}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>
                {t("work.approvals.all_statuses")}
              </SelectItem>
              {(Object.keys(STATUS_VARIANT) as Status[]).map((value) => (
                <SelectItem key={value} value={value}>
                  {t(`work.mcp_approvals.statuses.${value}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        }
      />
      {open ? (
        <ConfirmDialog
          open
          title={t(`work.mcp_approvals.confirm.${open.action}_title`)}
          description={t(
            `work.mcp_approvals.confirm.${open.action}_${open.approval.kind}`,
            {
              tool: open.approval.tool,
              project: open.approval.project?.name ?? "",
              client:
                open.approval.client_name ||
                t("work.mcp_approvals.client_unknown"),
            },
          )}
          confirmLabel={t(`work.approvals.${open.action}`)}
          isPending={mutations[open.action].isPending}
          onCancel={close}
          onConfirm={() =>
            mutations[open.action].mutate(open.approval.uuid, {
              onSettled: close,
            })
          }
        />
      ) : null}
    </EntitySectionCard>
  );
}

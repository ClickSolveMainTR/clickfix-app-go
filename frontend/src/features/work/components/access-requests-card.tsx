"use client";

import type { ColumnDef } from "@tanstack/react-table";
import Link from "next/link";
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
import { routes } from "@/config/routes";
import {
  ApproveAccessDialog,
  RejectAccessDialog,
} from "@/features/work/components/access-request-dialogs";
import {
  useAccessRequests,
  useCancelAccessRequest,
} from "@/features/work/hooks/use-access";
import type {
  WorkAccessRequest,
  WorkAccessRequestBox,
} from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

const ALL = "all";
const STATUS_VARIANT = {
  pending: "warning",
  approved: "success",
  rejected: "danger",
  cancelled: "outline",
} as const;
type Status = WorkAccessRequest["status"];

/** Requests for access to projects (TMS-62): the caller's own, or those to decide on. */
export function AccessRequestsCard({ box }: { box: WorkAccessRequestBox }) {
  const { t, locale } = useLocale();
  const deciding = box === "to_decide";
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const { limit, offset } = listState.params;
  const [status, setStatus] = useState<Status | typeof ALL>(
    deciding ? "pending" : ALL,
  );
  const query = useAccessRequests({
    box,
    status: status === ALL ? undefined : status,
    limit,
    offset,
  });
  const cancel = useCancelAccessRequest();
  const [open, setOpen] = useState<{
    action: "approve" | "reject" | "cancel";
    request: WorkAccessRequest;
  } | null>(null);
  const close = () => setOpen(null);

  const columns = useMemo(
    () =>
      [
        createColumn<WorkAccessRequest>({
          id: "request",
          accessorFn: (row) => row.reason,
          labelKey: deciding
            ? "work.approvals.columns.person"
            : "work.approvals.reason",
          enableSorting: false,
          gridPrimary: true,
          cell: ({ row: { original } }) => (
            <div className="min-w-0">
              {deciding ? (
                <p className="text-sm font-medium">
                  {`${original.user.name} ${original.user.surname}`.trim()}
                </p>
              ) : null}
              <p className="text-sm font-normal break-words whitespace-normal">
                {original.reason}
              </p>
              <p className="text-muted-foreground text-xs font-normal">
                {datetime(original.created_at, undefined, locale)}
              </p>
            </div>
          ),
        }),
        createColumn<WorkAccessRequest>({
          id: "project",
          accessorFn: (row) => row.project?.name ?? "",
          labelKey: "work.approvals.columns.project",
          enableSorting: false,
          cell: ({ row: { original } }) =>
            original.project ? (
              <Link
                href={routes.cms.workProject(original.project_uuid)}
                className="font-medium underline-offset-4 hover:underline"
              >
                {original.project.name}
              </Link>
            ) : (
              <span className="text-muted-foreground">
                {t("work.approvals.project_hidden")}
              </span>
            ),
        }),
        createColumn<WorkAccessRequest>({
          id: "access",
          accessorFn: (row) => row.role,
          labelKey: "work.approvals.columns.access",
          enableSorting: false,
          cell: ({ row: { original } }) =>
            `${t(`work.projects.roles.${original.role}`)} · ${t(
              "work.approvals.day_count",
              { count: original.duration_days },
            )}`,
        }),
        createColumn<WorkAccessRequest>({
          accessorKey: "status",
          labelKey: "work.approvals.columns.status",
          enableSorting: false,
          cell: ({ row: { original } }) => (
            <div className="space-y-1">
              <Badge variant={STATUS_VARIANT[original.status]}>
                {t(`work.approvals.statuses.${original.status}`)}
              </Badge>
              {original.granted_role && original.expires_at ? (
                <p className="text-muted-foreground text-xs">
                  {t("work.approvals.granted", {
                    role: t(`work.projects.roles.${original.granted_role}`),
                    date: datetime(original.expires_at, undefined, locale),
                  })}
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
        createColumn<WorkAccessRequest>({
          id: "actions",
          labelKey: "common.actions",
          enableSorting: false,
          meta: { headerClassName: "text-right" },
          cell: ({ row: { original } }) =>
            original.status === "pending" ? (
              <div className="flex flex-wrap justify-end gap-2">
                {(deciding
                  ? (["reject", "approve"] as const)
                  : (["cancel"] as const)
                ).map((action) => (
                  <Button
                    key={action}
                    type="button"
                    size="sm"
                    variant={action === "approve" ? "default" : "outline"}
                    onClick={() => setOpen({ action, request: original })}
                  >
                    {t(`work.approvals.${action}`)}
                  </Button>
                ))}
              </div>
            ) : null,
        }),
      ] as ColumnDef<WorkAccessRequest, unknown>[],
    [deciding, locale, t],
  );

  return (
    <EntitySectionCard
      title={t("work.approvals.access_title")}
      description={t(`work.approvals.${box}_description`)}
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
          deciding && status === "pending"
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
                  {t(`work.approvals.statuses.${value}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        }
      />
      {open?.action === "approve" ? (
        <ApproveAccessDialog request={open.request} onClose={close} />
      ) : null}
      {open?.action === "reject" ? (
        <RejectAccessDialog request={open.request} onClose={close} />
      ) : null}
      <ConfirmDialog
        open={open?.action === "cancel"}
        title={t("work.approvals.cancel_title")}
        description={t("work.approvals.cancel_description")}
        confirmLabel={t("work.approvals.cancel")}
        isPending={cancel.isPending}
        onCancel={close}
        onConfirm={() =>
          open && cancel.mutate(open.request.uuid, { onSettled: close })
        }
      />
    </EntitySectionCard>
  );
}

"use client";

import type { ColumnDef } from "@tanstack/react-table";
import Link from "next/link";
import { useMemo, useState } from "react";

import {
  EntitySectionCard,
  EntityTable,
  EntityToolbar,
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
  useAcknowledgeAlert,
  useAuditAlerts,
} from "@/features/work/hooks/use-audit";
import { alertRecordsQuery } from "@/features/work/lib/audit-log";
import type { WorkAlert } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

const STATUSES = ["open", "acknowledged", "all"] as const;
type Status = (typeof STATUSES)[number];

/** "Alarmlar" tab: suspicious access found in the audit log (TMS-86). */
export function AuditAlertsTab() {
  const { t, locale } = useLocale();
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const [status, setStatus] = useState<Status>("open");
  const { limit, offset } = listState.params;
  const query = useAuditAlerts({
    limit,
    offset,
    status: status === "all" ? undefined : status,
  });
  const { isPending, mutate: acknowledge } = useAcknowledgeAlert();

  const columns = useMemo(() => {
    const actorName = ({ actor }: WorkAlert) =>
      actor
        ? `${actor.name} ${actor.surname}`.trim() ||
          actor.email ||
          t(`work.audit.actors.${actor.type}`)
        : "—";
    const time = (value: string) =>
      datetime(value, "dd.MM.yyyy HH:mm:ss", locale);
    return [
      createColumn<WorkAlert>({
        accessorKey: "rule",
        labelKey: "work.audit.alerts.rule",
        enableSorting: false,
        gridPrimary: true,
        cell: ({ row: { original } }) => (
          <div className="min-w-0">
            <p className="text-sm font-medium">
              {t(`work.audit.rules.${original.rule}.title`)}
            </p>
            <p className="text-muted-foreground text-xs font-normal break-words whitespace-normal">
              {original.rule === "broken_chain"
                ? t("work.audit.alerts.broken_at", {
                    seq: original.broken_seq ?? 0,
                  })
                : t("work.audit.alerts.count", {
                    count: original.event_count,
                  })}
            </p>
          </div>
        ),
      }),
      createColumn<WorkAlert>({
        id: "actor",
        accessorFn: actorName,
        labelKey: "work.audit.columns.actor",
        enableSorting: false,
        gridSecondary: true,
      }),
      createColumn<WorkAlert>({
        accessorKey: "created_at",
        labelKey: "work.audit.alerts.time",
        enableSorting: false,
        cell: ({ row: { original } }) => (
          <span className="tabular-nums">
            {original.first_at &&
            original.last_at &&
            original.first_at !== original.last_at
              ? `${time(original.first_at)} – ${time(original.last_at)}`
              : time(original.first_at ?? original.created_at)}
          </span>
        ),
      }),
      createColumn<WorkAlert>({
        accessorKey: "acknowledged_at",
        labelKey: "work.audit.alerts.status",
        enableSorting: false,
        cell: ({ row: { original } }) => (
          <div className="space-y-1">
            <Badge variant={original.acknowledged_at ? "secondary" : "warning"}>
              {t(
                `work.audit.alerts.statuses.${original.acknowledged_at ? "acknowledged" : "open"}`,
              )}
            </Badge>
            {original.acknowledged_at ? (
              <p className="text-muted-foreground text-xs">
                {original.acknowledged_by
                  ? `${original.acknowledged_by.name} ${original.acknowledged_by.surname} · `
                  : null}
                {time(original.acknowledged_at)}
              </p>
            ) : null}
          </div>
        ),
      }),
      createColumn<WorkAlert>({
        id: "actions",
        labelKey: "common.actions",
        enableSorting: false,
        meta: { headerClassName: "text-right" },
        cell: ({ row: { original } }) => (
          <div className="flex justify-end gap-2">
            <Button asChild size="sm" variant="ghost">
              <Link
                href={`${routes.cms.workAudit}${alertRecordsQuery(original)}`}
              >
                {t("work.audit.alerts.records")}
              </Link>
            </Button>
            {original.acknowledged_at ? null : (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={isPending}
                onClick={() => acknowledge(original.uuid)}
              >
                {t("work.audit.alerts.acknowledge")}
              </Button>
            )}
          </div>
        ),
      }),
    ] as ColumnDef<WorkAlert, unknown>[];
  }, [acknowledge, isPending, locale, t]);

  return (
    <EntitySectionCard
      title={t("work.audit.alerts.title")}
      description={t("work.audit.alerts.description")}
    >
      <EntityTable
        columns={columns}
        data={query.data?.items ?? []}
        getRowId={(row) => row.uuid}
        isLoading={query.isLoading}
        isError={query.isError}
        errorDescription={t("work.audit.alerts.load_failed")}
        onRetry={() => void query.refetch()}
        emptyTitle={t(`work.audit.alerts.empty_${status}`)}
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
          <>
            <Select
              value={status}
              onValueChange={(next) => {
                setStatus(next as Status);
                listState.setPagination((prev) => ({ ...prev, pageIndex: 0 }));
              }}
            >
              <SelectTrigger
                className="h-8 w-auto"
                aria-label={t("work.audit.alerts.status")}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {STATUSES.map((value) => (
                  <SelectItem key={value} value={value}>
                    {t(`work.audit.alerts.statuses.${value}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <EntityToolbar
              onRefresh={() => void query.refetch()}
              refreshDisabled={query.isFetching}
            />
          </>
        }
      />
    </EntitySectionCard>
  );
}

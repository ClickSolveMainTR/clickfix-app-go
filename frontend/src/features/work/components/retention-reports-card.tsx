"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { useMemo, useState } from "react";

import {
  EntitySectionCard,
  EntityTable,
  useServerListState,
} from "@/components/entity";
import { createColumn } from "@/components/tables";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { RetentionCounts } from "@/features/work/components/retention-counts";
import { useDestructionReports } from "@/features/work/hooks/use-privacy";
import { RETENTION_PERIODS } from "@/features/work/schemas/retention-form";
import type { WorkDestructionReport } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

/** The report of every destruction run (TMS-83). */
export function RetentionReportsCard() {
  const { t, locale } = useLocale();
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const { limit, offset } = listState.params;
  const query = useDestructionReports({ limit, offset });
  const [open, setOpen] = useState<WorkDestructionReport | null>(null);

  const columns = useMemo(
    () =>
      [
        createColumn<WorkDestructionReport>({
          accessorKey: "started_at",
          labelKey: "work.privacy.retention.columns.started_at",
          enableSorting: false,
          gridPrimary: true,
          cell: ({ row: { original } }) =>
            datetime(original.started_at, undefined, locale),
        }),
        createColumn<WorkDestructionReport>({
          accessorKey: "finished_at",
          labelKey: "work.privacy.retention.columns.finished_at",
          enableSorting: false,
          cell: ({ row: { original } }) =>
            original.finished_at
              ? datetime(original.finished_at, undefined, locale)
              : t("work.privacy.retention.running"),
        }),
        createColumn<WorkDestructionReport>({
          accessorKey: "destroyed",
          labelKey: "work.privacy.retention.columns.total",
          enableSorting: false,
          cell: ({ row: { original } }) =>
            Object.values(original.destroyed)
              .reduce((sum, n) => sum + n, 0)
              .toLocaleString(locale),
        }),
        createColumn<WorkDestructionReport>({
          accessorKey: "uuid",
          labelKey: "work.privacy.retention.columns.report",
          enableSorting: false,
          cell: ({ row: { original } }) => (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setOpen(original)}
            >
              {t("work.privacy.retention.open_report")}
            </Button>
          ),
        }),
      ] as ColumnDef<WorkDestructionReport, unknown>[],
    [locale, t],
  );

  return (
    <EntitySectionCard
      title={t("work.privacy.retention.reports_title")}
      description={t("work.privacy.retention.reports_description")}
    >
      <EntityTable
        columns={columns}
        data={query.data?.items ?? []}
        getRowId={(row) => row.uuid}
        isLoading={query.isLoading}
        isError={query.isError}
        errorDescription={t("work.privacy.retention.reports_failed")}
        onRetry={() => void query.refetch()}
        emptyTitle={t("work.privacy.retention.reports_empty")}
        emptyDescription=""
        total={query.data?.total ?? 0}
        state={listState.tableState}
        features={{
          globalFilter: false,
          viewMode: false,
          columnFilters: false,
          rowSelection: false,
        }}
      />
      <Dialog
        open={open !== null}
        onOpenChange={(next) => {
          if (!next) setOpen(null);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {t("work.privacy.retention.report_title")}
            </DialogTitle>
            <DialogDescription className="break-all">
              {open?.uuid}
            </DialogDescription>
          </DialogHeader>
          {open ? (
            <div className="space-y-4">
              <dl className="space-y-1 text-sm">
                <Row
                  label={t("work.privacy.retention.columns.started_at")}
                  value={datetime(open.started_at, undefined, locale)}
                />
                <Row
                  label={t("work.privacy.retention.columns.finished_at")}
                  value={
                    open.finished_at
                      ? datetime(open.finished_at, undefined, locale)
                      : t("work.privacy.retention.running")
                  }
                />
              </dl>
              <h3 className="text-sm font-semibold">
                {t("work.privacy.retention.destroyed")}
              </h3>
              <RetentionCounts counts={open.destroyed} />
              <h3 className="text-sm font-semibold">
                {t("work.privacy.retention.used_periods")}
              </h3>
              <dl className="space-y-1 text-sm">
                {RETENTION_PERIODS.map(({ name }) => (
                  <Row
                    key={name}
                    label={t(`work.privacy.retention.periods.${name}`)}
                    value={
                      open.periods[name] ?? t("work.privacy.retention.forever")
                    }
                  />
                ))}
              </dl>
            </div>
          ) : null}
        </DialogContent>
      </Dialog>
    </EntitySectionCard>
  );
}

function Row({ label, value }: { label: string; value: string | number }) {
  return (
    <div className="flex justify-between gap-4">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="text-right">{value}</dd>
    </div>
  );
}

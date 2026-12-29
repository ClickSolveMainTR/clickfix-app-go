"use client";

import type { ColumnDef } from "@tanstack/react-table";
import Link from "next/link";
import { useMemo, useState } from "react";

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
import { useAccessReviews } from "@/features/work/hooks/use-access-reviews";
import { isOverdue, quarterText } from "@/features/work/lib/access-review";
import type { WorkAccessReview } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

const ALL = "all";
const STATUS_VARIANT = {
  open: "warning",
  completed: "success",
  missed: "danger",
} as const;
type Status = WorkAccessReview["status"];

/** Status of a review, with "overdue" once its time is up. */
export function ReviewStatus({ review }: { review: WorkAccessReview }) {
  const { t } = useLocale();
  return (
    <span className="flex flex-wrap gap-1">
      <Badge variant={STATUS_VARIANT[review.status]}>
        {t(`work.reviews.statuses.${review.status}`)}
      </Badge>
      {isOverdue(review) ? (
        <Badge variant="danger">{t("work.reviews.overdue")}</Badge>
      ) : null}
    </span>
  );
}

/** The access reviews the caller may do (TMS-88); the open ones unless `history`. */
export function AccessReviewsCard({ history = false }: { history?: boolean }) {
  const { t, locale } = useLocale();
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const { limit, offset } = listState.params;
  const [status, setStatus] = useState<Status | typeof ALL>(
    history ? ALL : "open",
  );
  const query = useAccessReviews({
    status: status === ALL ? undefined : status,
    limit,
    offset,
  });

  const columns = useMemo(
    () =>
      [
        createColumn<WorkAccessReview>({
          id: "department",
          accessorFn: (row) => row.department?.name ?? "",
          labelKey: "work.reviews.columns.department",
          enableSorting: false,
          gridPrimary: true,
          cell: ({ row: { original } }) => (
            <div className="min-w-0">
              <p className="text-sm font-medium">
                {original.department?.name ?? t("work.reviews.no_department")}
              </p>
              <p className="text-muted-foreground text-xs font-normal">
                {quarterText(t, original.period)}
              </p>
            </div>
          ),
        }),
        createColumn<WorkAccessReview>({
          id: "progress",
          accessorFn: (row) => row.reviewed_count,
          labelKey: "work.reviews.columns.progress",
          enableSorting: false,
          cell: ({ row: { original } }) =>
            `${original.reviewed_count} / ${original.people_count}`,
        }),
        createColumn<WorkAccessReview>({
          accessorKey: "due_at",
          labelKey: "work.reviews.columns.due",
          enableSorting: false,
          cell: ({ row }) => datetime(row.original.due_at, undefined, locale),
        }),
        createColumn<WorkAccessReview>({
          accessorKey: "status",
          labelKey: "work.reviews.columns.status",
          enableSorting: false,
          cell: ({ row }) => <ReviewStatus review={row.original} />,
        }),
        createColumn<WorkAccessReview>({
          id: "actions",
          labelKey: "common.actions",
          enableSorting: false,
          meta: { headerClassName: "text-right" },
          cell: ({ row: { original } }) => (
            <div className="flex justify-end">
              <Button asChild size="sm" variant="outline">
                <Link href={routes.cms.workAccessReview(original.uuid)}>
                  {t(
                    original.status === "open"
                      ? "work.reviews.open"
                      : "work.reviews.view",
                  )}
                </Link>
              </Button>
            </div>
          ),
        }),
      ] as ColumnDef<WorkAccessReview, unknown>[],
    [locale, t],
  );

  return (
    <EntitySectionCard
      title={t("work.reviews.title")}
      description={t("work.reviews.description")}
    >
      <EntityTable
        columns={columns}
        data={query.data?.items ?? []}
        getRowId={(row) => row.uuid}
        isLoading={query.isLoading}
        isError={query.isError}
        errorDescription={t("work.reviews.load_failed")}
        onRetry={() => void query.refetch()}
        emptyTitle={t(
          status === "open" ? "work.reviews.empty_open" : "work.reviews.empty",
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
              aria-label={t("work.reviews.columns.status")}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>
                {t("work.approvals.all_statuses")}
              </SelectItem>
              {(Object.keys(STATUS_VARIANT) as Status[]).map((value) => (
                <SelectItem key={value} value={value}>
                  {t(`work.reviews.statuses.${value}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        }
      />
    </EntitySectionCard>
  );
}

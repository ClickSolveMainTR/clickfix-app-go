"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { useMemo, useState } from "react";

import {
  EntitySectionCard,
  EntityTable,
  useServerListState,
} from "@/components/entity";
import { createColumn } from "@/components/tables";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { usePrivacyPeople } from "@/features/work/hooks/use-privacy";
import type { WorkPrivacyPerson } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

type Status = "read" | "unread";

/** Who has read a version, and who still has to when it is the current one. */
export function PrivacyPeopleCard({
  notice,
  current,
}: {
  notice: string;
  current: boolean;
}) {
  const { t, locale } = useLocale();
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const { limit, offset } = listState.params;
  const [status, setStatus] = useState<Status>(current ? "unread" : "read");
  const query = usePrivacyPeople(notice, { status, limit, offset });

  const columns = useMemo(
    () =>
      [
        createColumn<WorkPrivacyPerson>({
          accessorKey: "name",
          labelKey: "work.privacy.columns.person",
          enableSorting: false,
          gridPrimary: true,
          cell: ({ row: { original } }) => (
            <div className="min-w-0">
              <p className="truncate font-medium">
                {original.name || t("work.privacy.deleted_person")}
              </p>
              <p className="text-muted-foreground truncate text-xs">
                {original.email}
              </p>
            </div>
          ),
        }),
        createColumn<WorkPrivacyPerson>({
          accessorKey: "read_at",
          labelKey: "work.privacy.columns.read_at",
          enableSorting: false,
          cell: ({ row: { original } }) =>
            original.read_at
              ? datetime(original.read_at, undefined, locale)
              : t("work.privacy.status.unread"),
        }),
      ] as ColumnDef<WorkPrivacyPerson, unknown>[],
    [locale, t],
  );

  return (
    <EntitySectionCard
      title={t("work.privacy.people_title")}
      description={t("work.privacy.people_description")}
    >
      <EntityTable
        columns={columns}
        data={query.data?.items ?? []}
        getRowId={(row) => row.uuid}
        isLoading={query.isLoading}
        isError={query.isError}
        errorDescription={t("work.privacy.people_failed")}
        onRetry={() => void query.refetch()}
        emptyTitle={t(`work.privacy.empty_${status}`)}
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
          current ? (
            <Select
              value={status}
              onValueChange={(next) => {
                setStatus(next as Status);
                listState.setPagination((prev) => ({ ...prev, pageIndex: 0 }));
              }}
            >
              <SelectTrigger
                className="h-8 w-auto"
                aria-label={t("work.privacy.columns.read_at")}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="unread">
                  {t("work.privacy.status.unread")}
                </SelectItem>
                <SelectItem value="read">
                  {t("work.privacy.status.read")}
                </SelectItem>
              </SelectContent>
            </Select>
          ) : null
        }
      />
    </EntitySectionCard>
  );
}

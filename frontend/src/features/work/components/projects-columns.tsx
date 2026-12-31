"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { useMemo } from "react";

import { createColumn } from "@/components/tables";
import { Badge } from "@/components/ui/badge";
import { TeamColorDot } from "@/features/teams/components/teams-columns";
import type { WorkProject } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

/** Columns follow `GET /v1/work/projects/meta` (TMS-20). */
export function useProjectsColumns() {
  const { t, locale } = useLocale();
  return useMemo(
    () =>
      [
        createColumn<WorkProject>({
          accessorKey: "key",
          labelKey: "work.projects.columns.key",
          enableSorting: false,
          cell: ({ row }) => (
            <Badge variant="outline" className="font-mono">
              {row.original.key}
            </Badge>
          ),
        }),
        createColumn<WorkProject>({
          accessorKey: "name",
          labelKey: "work.projects.columns.name",
          enableSorting: false,
          gridPrimary: true,
          cell: ({ row }) => (
            <span className="flex max-w-xs min-w-0 flex-col lg:max-w-md">
              <span className="truncate font-medium">{row.original.name}</span>
              {row.original.description ? (
                <span className="text-muted-foreground truncate text-xs">
                  {row.original.description}
                </span>
              ) : null}
            </span>
          ),
        }),
        createColumn<WorkProject>({
          id: "owner_department",
          accessorFn: (row) => row.owner_department.name,
          labelKey: "work.projects.columns.owner_department",
          enableSorting: false,
          gridSecondary: true,
          cell: ({ row }) => (
            <span className="flex min-w-0 items-center gap-2">
              <TeamColorDot color={row.original.owner_department.color} />
              <span className="truncate">
                {row.original.owner_department.name}
              </span>
            </span>
          ),
        }),
        createColumn<WorkProject>({
          accessorKey: "privacy",
          labelKey: "work.projects.columns.privacy",
          enableSorting: false,
          cell: ({ row }) => (
            <Badge variant="secondary">
              {t(`work.projects.privacy.${row.original.privacy}`)}
            </Badge>
          ),
        }),
        createColumn<WorkProject>({
          accessorKey: "updated_at",
          labelKey: "work.projects.columns.updated_at",
          enableSorting: false,
          cell: ({ row }) =>
            datetime(row.original.updated_at, undefined, locale),
        }),
      ] as ColumnDef<WorkProject, unknown>[],
    [locale, t],
  );
}

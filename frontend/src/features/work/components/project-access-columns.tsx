"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { useMemo } from "react";

import { createColumn } from "@/components/tables";
import { Badge } from "@/components/ui/badge";
import { reasonText } from "@/features/work/lib/access-text";
import type { WorkProjectAccess } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

/** Columns of the projects a person can view, and why (TMS-14, TMS-88). */
export function useProjectAccessColumns() {
  const { t, locale } = useLocale();
  return useMemo(
    () =>
      [
        createColumn<WorkProjectAccess>({
          id: "project",
          accessorFn: (row) => row.project.name,
          labelKey: "work.access.columns.project",
          enableSorting: false,
          gridPrimary: true,
          cell: ({ row: { original } }) => (
            <span className="flex min-w-0 flex-col items-start gap-1">
              <span className="font-medium">{original.project.name}</span>
              <span className="text-muted-foreground flex flex-wrap items-center gap-2 text-xs font-normal">
                <span className="font-mono">{original.project.key}</span>
                {t(`work.projects.privacy.${original.project.privacy}`)}
              </span>
            </span>
          ),
        }),
        createColumn<WorkProjectAccess>({
          accessorKey: "level",
          labelKey: "work.access.columns.level",
          enableSorting: false,
          cell: ({ row }) => (
            <Badge variant="secondary">
              {t(`work.access.levels.${row.original.level}`)}
            </Badge>
          ),
        }),
        createColumn<WorkProjectAccess>({
          id: "reasons",
          accessorFn: (row) => row.reasons.length,
          labelKey: "work.access.columns.reasons",
          enableSorting: false,
          cell: ({ row }) => (
            <ul className="space-y-1 text-sm whitespace-normal">
              {row.original.reasons.map((reason, index) => (
                <li key={index}>
                  {reasonText(t, reason, (value) =>
                    datetime(value, undefined, locale),
                  )}
                </li>
              ))}
            </ul>
          ),
        }),
      ] as ColumnDef<WorkProjectAccess, unknown>[],
    [locale, t],
  );
}

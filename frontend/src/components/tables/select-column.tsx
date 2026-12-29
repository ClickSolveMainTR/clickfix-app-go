"use client";

import type { ColumnDef, RowData } from "@tanstack/react-table";
import type { ComponentProps } from "react";

import { Checkbox } from "@/components/ui/checkbox";
import { useLocale } from "@/providers/locale-provider";

export function createSelectColumnDef<TData extends RowData>(): ColumnDef<
  TData,
  unknown
> {
  return {
    id: "__select",
    size: 40,
    enableSorting: false,
    enableHiding: false,
    enableColumnFilter: false,
    enableResizing: false,
    enablePinning: true,
    meta: {
      labelKey: "table.select",
      enableHiding: false,
    },
    header: ({ table }) => (
      <SelectCheckbox
        label="table.select_all"
        checked={
          table.getIsAllPageRowsSelected() ||
          (table.getIsSomePageRowsSelected() && "indeterminate")
        }
        onCheckedChange={(value) =>
          table.toggleAllPageRowsSelected(Boolean(value))
        }
      />
    ),
    cell: ({ row }) => (
      <SelectCheckbox
        label="table.select_row"
        checked={row.getIsSelected()}
        disabled={!row.getCanSelect()}
        onCheckedChange={(value) => row.toggleSelected(Boolean(value))}
      />
    ),
  };
}

/** Selection checkbox with a translated accessible name. */
function SelectCheckbox({
  label,
  ...props
}: { label: "table.select_all" | "table.select_row" } & Omit<
  ComponentProps<typeof Checkbox>,
  "aria-label"
>) {
  const { t } = useLocale();
  return <Checkbox aria-label={t(label)} {...props} />;
}

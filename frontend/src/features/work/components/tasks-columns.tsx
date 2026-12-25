"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { Lock } from "lucide-react";
import { useMemo } from "react";

import { createColumn, createSelectColumnDef } from "@/components/tables";
import { ItemChip } from "@/features/work/components/task-parts";
import type { WorkTask } from "@/features/work/types";
import { date, datetime } from "@/lib/utils/format";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

export type TaskFilterOptions = Record<
  "status" | "priority" | "assignee" | "label",
  { value: string; label: string }[]
>;

const isOpen = (task: WorkTask) =>
  task.status.category !== "done" && task.status.category !== "cancelled";

/**
 * Columns of `GET /v1/work/projects/{uuid}/tasks` (TMS-26). The ids are the
 * sort fields of the API, those with `filterVariant` its filters.
 */
export function useTasksColumns({
  options,
  selectable,
  storyPoints,
}: {
  options: TaskFilterOptions;
  selectable: boolean;
  /** The project measures in story points. */
  storyPoints: boolean;
}) {
  const { t, locale } = useLocale();
  return useMemo(() => {
    const today = date(new Date(), "yyyy-MM-dd");
    const none = <span className="text-muted-foreground">–</span>;
    return [
      ...(selectable ? [createSelectColumnDef<WorkTask>()] : []),
      createColumn<WorkTask>({
        id: "code",
        accessorKey: "code",
        labelKey: "work.tasks.fields.code",
        cell: ({ row }) => (
          <span className="text-muted-foreground tabular-nums">
            {row.original.code}
          </span>
        ),
      }),
      createColumn<WorkTask>({
        id: "title",
        accessorKey: "title",
        labelKey: "work.tasks.fields.title",
        gridPrimary: true,
        cell: ({ row: { original: task } }) => (
          <span className="flex min-w-0 flex-col">
            <span className="flex min-w-0 items-center gap-1.5">
              <span className="truncate font-medium">{task.title}</span>
              {task.open_blockers ? (
                <Lock
                  role="img"
                  aria-label={t("work.tasks.list.blocked")}
                  className="text-muted-foreground size-3.5 shrink-0"
                />
              ) : null}
            </span>
            {task.parent ? (
              <span className="text-muted-foreground truncate text-xs">
                {task.parent.code} {task.parent.title}
              </span>
            ) : null}
          </span>
        ),
      }),
      createColumn<WorkTask>({
        id: "status",
        accessorFn: (task) => task.status.name,
        labelKey: "work.tasks.fields.status",
        filterVariant: "faceted",
        filterOptions: options.status,
        gridSecondary: true,
        cell: ({ row }) => <ItemChip item={row.original.status} />,
      }),
      createColumn<WorkTask>({
        id: "priority",
        accessorFn: (task) => task.priority.name,
        labelKey: "work.tasks.fields.priority",
        filterVariant: "faceted",
        filterOptions: options.priority,
        cell: ({ row }) => <ItemChip item={row.original.priority} />,
      }),
      createColumn<WorkTask>({
        id: "assignee",
        accessorFn: (task) => task.assignee?.name ?? "",
        labelKey: "work.tasks.fields.assignee",
        filterVariant: "faceted",
        filterOptions: options.assignee,
        cell: ({ row: { original: task } }) =>
          task.assignee ? (
            <span className="truncate">
              {task.assignee.name} {task.assignee.surname}
            </span>
          ) : (
            none
          ),
      }),
      createColumn<WorkTask>({
        id: "labels",
        accessorFn: (task) => task.labels.map((label) => label.name).join(", "),
        labelKey: "work.tasks.fields.labels",
        filterVariant: "faceted",
        filterOptions: options.label,
        enableSorting: false,
        cell: ({ row }) =>
          row.original.labels.length ? (
            <span className="flex flex-wrap gap-x-3 gap-y-1">
              {row.original.labels.map((label) => (
                <ItemChip key={label.uuid} item={label} />
              ))}
            </span>
          ) : (
            none
          ),
      }),
      createColumn<WorkTask>({
        id: "start_date",
        accessorKey: "start_date",
        labelKey: "work.tasks.fields.start_date",
        defaultHidden: true,
        cell: ({ row }) =>
          row.original.start_date
            ? date(row.original.start_date, undefined, locale)
            : none,
      }),
      createColumn<WorkTask>({
        id: "due_date",
        accessorKey: "due_date",
        labelKey: "work.tasks.fields.due_date",
        cell: ({ row: { original: task } }) => {
          if (!task.due_date) return none;
          const late = isOpen(task) && task.due_date < today;
          return (
            <span className={cn("tabular-nums", late && "text-destructive")}>
              {date(task.due_date, undefined, locale)}
              {late ? (
                <span className="sr-only"> {t("work.tasks.list.late")}</span>
              ) : null}
            </span>
          );
        },
      }),
      createColumn<WorkTask>({
        id: "story_points",
        accessorKey: "story_points",
        labelKey: "work.tasks.fields.story_points",
        defaultHidden: !storyPoints,
        cell: ({ row }) => row.original.story_points ?? none,
      }),
      createColumn<WorkTask>({
        id: "updated_at",
        accessorKey: "updated_at",
        labelKey: "work.tasks.fields.updated_at",
        defaultHidden: true,
        cell: ({ row }) => datetime(row.original.updated_at, undefined, locale),
      }),
    ] as ColumnDef<WorkTask, unknown>[];
  }, [locale, options, selectable, storyPoints, t]);
}

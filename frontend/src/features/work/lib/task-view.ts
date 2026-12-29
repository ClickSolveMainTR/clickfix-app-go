import type { ColumnFiltersState, SortingState } from "@tanstack/react-table";

import type { WorkTaskViewFilters } from "@/features/work/types";

/** What narrows and orders the task list. */
export type TaskListState = {
  q: string;
  columnFilters: ColumnFiltersState;
  sorting: SortingState;
  /** Leaves subtasks out. */
  root: boolean;
};

/** Filter of the API by the id of its column. */
const COLUMNS = {
  status: "status",
  priority: "priority",
  assignee: "assignee",
  label: "labels",
} as const;
type FilterKey = keyof typeof COLUMNS;
const KEYS = Object.keys(COLUMNS) as FilterKey[];

const valuesOf = (state: TaskListState, key: FilterKey) =>
  (state.columnFilters.find((filter) => filter.id === COLUMNS[key])?.value ??
    []) as string[];

/** The list as a view stores it. Values that filter nothing are left out. */
export function toViewFilters(state: TaskListState): WorkTaskViewFilters {
  const out: WorkTaskViewFilters = {};
  if (state.q.trim()) out.q = state.q.trim();
  for (const key of KEYS) {
    const values = valuesOf(state, key);
    if (values.length) out[key] = [...values].sort();
  }
  if (state.root) out.root = true;
  const [sort] = state.sorting;
  if (sort) out.sort = `${sort.desc ? "-" : ""}${sort.id}`;
  return out;
}

/**
 * The list a view opens. `known` has the values the filters offer now: a status
 * that was removed since then would leave the list empty with no way to see why.
 */
export function fromViewFilters(
  filters: WorkTaskViewFilters,
  known: Partial<Record<FilterKey, readonly string[]>> = {},
): TaskListState {
  return {
    q: filters.q ?? "",
    columnFilters: KEYS.flatMap((key) => {
      const options = known[key];
      const value = (filters[key] ?? []).filter(
        (item) => !options || options.includes(item),
      );
      return value.length ? [{ id: COLUMNS[key], value }] : [];
    }),
    sorting: filters.sort
      ? [
          {
            id: filters.sort.replace(/^-/, ""),
            desc: filters.sort.startsWith("-"),
          },
        ]
      : [],
    root: filters.root ?? false,
  };
}

/** The query of `GET /v1/work/projects/{uuid}/tasks` for the filters. */
export function toListQuery(filters: WorkTaskViewFilters) {
  return {
    q: filters.q,
    status: filters.status?.join(),
    priority: filters.priority?.join(),
    label: filters.label?.join(),
    assignee: filters.assignee?.join(),
    parent: filters.root ? "none" : undefined,
    sort: filters.sort,
  };
}

export const sameFilters = (a: TaskListState, b: TaskListState) =>
  JSON.stringify(toViewFilters(a)) === JSON.stringify(toViewFilters(b));

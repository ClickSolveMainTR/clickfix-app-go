import type {
  WorkConfigItem,
  WorkConfigItemInput,
  WorkConfigKind,
  WorkStatusCategory,
} from "@/features/work/types";

/** The categories of the kinds that have them. */
export const KIND_CATEGORIES: Partial<
  Record<WorkConfigKind, readonly WorkStatusCategory[]>
> = {
  status: ["todo", "in_progress", "in_review", "done", "cancelled"],
  request_status: ["open", "pending", "resolved"],
};

export const CONFIG_NAME_MAX = 60;
export const CONFIG_ITEMS_MAX = 100;

/** One row of the editor. `id` is only for the list; `uuid` is a saved item. */
export type ConfigRow = {
  id: string;
  uuid?: string;
  name: string;
  color: string;
  category: WorkStatusCategory | null;
  is_default: boolean;
};

/**
 * Rows of a set. A scope that customizes an inherited set starts from a copy:
 * the same items, but new ones.
 */
export function toRows(items: WorkConfigItem[], copy: boolean): ConfigRow[] {
  return items.map((item) => ({
    id: item.uuid,
    uuid: copy ? undefined : item.uuid,
    name: item.name,
    color: item.color,
    category: item.category,
    is_default: item.is_default,
  }));
}

export function newRow(kind: WorkConfigKind, id: string): ConfigRow {
  return {
    id,
    name: "",
    color: "#3b82f6",
    category:
      kind === "status"
        ? "in_progress"
        : kind === "request_status"
          ? "open"
          : null,
    is_default: false,
  };
}

export function toInput(rows: ConfigRow[]): WorkConfigItemInput[] {
  return rows.map(({ uuid, name, color, category, is_default }) => ({
    ...(uuid ? { uuid } : {}),
    ...(category ? { category } : {}),
    name: name.trim(),
    color,
    is_default,
  }));
}

export function sameRows(a: ConfigRow[], b: ConfigRow[]) {
  return JSON.stringify(toInput(a)) === JSON.stringify(toInput(b));
}

export type ConfigProblem =
  | "name_required"
  | "name_taken"
  | "todo_required"
  | "done_required"
  | "request_states_required"
  | "default_required";

/** The first rule of the API that the rows break. */
export function findProblem(
  kind: WorkConfigKind,
  rows: ConfigRow[],
): ConfigProblem | null {
  const names = rows.map((row) => row.name.trim().toLowerCase());
  if (names.some((name) => !name)) return "name_required";
  if (new Set(names).size !== names.length) return "name_taken";
  if (kind === "status") {
    if (!rows.some((row) => row.category === "todo")) return "todo_required";
    if (!rows.some((row) => row.category === "done")) return "done_required";
  }
  if (
    kind === "request_status" &&
    !KIND_CATEGORIES.request_status?.every((category) =>
      rows.some((row) => row.category === category),
    )
  )
    return "request_states_required";
  if (kind === "priority" && !rows.some((row) => row.is_default))
    return "default_required";
  return null;
}

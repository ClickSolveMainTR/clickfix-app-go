import type { SortingState } from "@tanstack/react-table";

import type {
  WorkConfigItem,
  WorkTask,
  WorkTaskViewFilters,
} from "@/features/work/types";

/** Orders within a column. The status is missing: it is the column. */
export const BOARD_SORTS = [
  "updated_at",
  "priority",
  "due_date",
  "start_date",
  "assignee",
  "title",
  "code",
  "story_points",
] as const;
export type BoardSort = (typeof BOARD_SORTS)[number];

/** Newest first is what people look for with these. */
const NEWEST_FIRST: readonly string[] = ["updated_at", "code"];

export const defaultDesc = (id: BoardSort) => NEWEST_FIRST.includes(id);

/**
 * The order of the cards. Without one, or by status, the last changed task is
 * on top: a card stays where it was dropped.
 */
export function boardSort(sorting: SortingState): {
  id: BoardSort;
  desc: boolean;
} {
  const [first] = sorting;
  const id = BOARD_SORTS.find((sort) => sort === first?.id);
  return id ? { id, desc: first.desc } : { id: "updated_at", desc: true };
}

/** The statuses that have a column: all, or those the filter names. */
export const boardStatuses = (
  statuses: WorkConfigItem[],
  filter: WorkTaskViewFilters["status"],
) =>
  filter?.length
    ? statuses.filter((status) => filter.includes(status.uuid))
    : statuses;

type Box = { left: number; right: number; top: number };

/** How far beside the board a card may still be dropped, in pixels. */
const EDGE = 16;

/**
 * The column a card is dropped in. Below a column counts too: the page scrolls
 * while a card is held near the bottom, and the column may end above it.
 * Columns scrolled out of the `board` do not count, nor does above it.
 */
export function columnAt<C extends { rect: Box }>(
  { x, y }: { x: number; y: number },
  board: Box,
  columns: C[],
): C | undefined {
  if (x < board.left - EDGE || x > board.right + EDGE) return undefined;
  const at = Math.min(Math.max(x, board.left), board.right);
  return columns.find(
    ({ rect }) => at >= rect.left && at <= rect.right && y >= rect.top,
  );
}

/** A card on its way to another column, by the uuid of the task. */
export type BoardMove = {
  task: WorkTask;
  to: WorkConfigItem;
  /** Set when the task waits for others: the user decides (codes of them). */
  blockers?: string[];
};
export type BoardMoves = Record<string, BoardMove>;

/**
 * A column with the moves on their way: the server may still have a card in
 * its old column, or already in the new one. A task that shifted between two
 * pages while they loaded is shown once.
 */
export function withMoves(
  column: { items: WorkTask[]; total: number },
  status: string,
  moves: BoardMoves,
): { items: WorkTask[]; total: number } {
  const seen = new Set<string>();
  const items: WorkTask[] = [];
  let { total } = column;
  for (const task of column.items) {
    if (seen.has(task.uuid)) continue;
    seen.add(task.uuid);
    const move = moves[task.uuid];
    if (move && move.to.uuid !== status) total -= 1;
    else items.push(task);
  }
  for (const { task, to } of Object.values(moves)) {
    if (to.uuid !== status || seen.has(task.uuid)) continue;
    items.unshift({ ...task, status: to });
    total += 1;
  }
  return { items, total };
}

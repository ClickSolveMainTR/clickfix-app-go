import type { TreeNode } from "./goal-tree";

/** The pages a page may move below: not itself and nothing under it. */
export function pageParents<T extends TreeNode>(
  items: readonly T[],
  page: string,
): T[] {
  const parents = new Map(items.map((one) => [one.uuid, one.parent_uuid]));
  const under = (uuid: string) => {
    // The server allows no cycles; the counter is for a list read in between.
    let at: string | null | undefined = uuid;
    for (let left = items.length; at && left >= 0; left--) {
      if (at === page) return true;
      at = parents.get(at);
    }
    return false;
  };
  return items.filter((one) => !under(one.uuid));
}

export type PageText = { title: string; body: string };

/**
 * Whether saving `change` would replace what somebody else wrote: a field it
 * changes is not what the person started from any more.
 */
export function clashes(
  change: Partial<PageText>,
  start: PageText,
  now: PageText,
): boolean {
  return (["title", "body"] as const).some(
    (field) =>
      change[field] !== undefined &&
      now[field] !== start[field] &&
      now[field] !== change[field],
  );
}

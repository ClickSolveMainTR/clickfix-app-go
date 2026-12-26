export type TreeNode = { uuid: string; parent_uuid: string | null };

/**
 * The flat list as it is read from top to bottom: every goal right below its
 * parent, with its depth. The order within a level is the list's own.
 */
export function goalTree<T extends TreeNode>(
  items: readonly T[],
): { goal: T; depth: number }[] {
  const known = new Set(items.map((g) => g.uuid));
  const out: { goal: T; depth: number }[] = [];
  const walk = (parent: string | null, depth: number) => {
    for (const goal of items) {
      const above =
        goal.parent_uuid && known.has(goal.parent_uuid)
          ? goal.parent_uuid
          : null;
      if (above !== parent) continue;
      out.push({ goal, depth });
      walk(goal.uuid, depth + 1);
    }
  };
  walk(null, 0);
  return out;
}

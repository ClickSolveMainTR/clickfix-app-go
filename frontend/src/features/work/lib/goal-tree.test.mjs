import assert from "node:assert/strict";
import test from "node:test";

import { goalTree } from "./goal-tree.ts";

test("children follow their parent and an unknown parent is a root", () => {
  const rows = goalTree([
    { uuid: "b", parent_uuid: "a" },
    { uuid: "a", parent_uuid: null },
    { uuid: "c", parent_uuid: "gone" },
    { uuid: "d", parent_uuid: "b" },
  ]);
  assert.deepEqual(
    rows.map((r) => `${r.goal.uuid}${r.depth}`),
    ["a0", "b1", "d2", "c0"],
  );
});

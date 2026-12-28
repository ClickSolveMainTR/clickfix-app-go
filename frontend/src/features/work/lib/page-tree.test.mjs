import assert from "node:assert/strict";
import test from "node:test";

import { clashes, pageParents } from "./page-tree.ts";

test("a page does not move below itself", () => {
  const items = [
    { uuid: "a", parent_uuid: null },
    { uuid: "b", parent_uuid: "a" },
    { uuid: "c", parent_uuid: "b" },
    { uuid: "d", parent_uuid: "a" },
    { uuid: "e", parent_uuid: "gone" },
  ];
  const names = (page) => pageParents(items, page).map((one) => one.uuid);
  assert.deepEqual(names("b"), ["a", "d", "e"]);
  assert.deepEqual(names("a"), ["e"]);
});

test("only a change of the same field clashes", () => {
  const start = { title: "T", body: "B" };
  assert.equal(clashes({ body: "x" }, start, { title: "U", body: "B" }), false);
  assert.equal(clashes({ body: "x" }, start, { title: "T", body: "C" }), true);
  assert.equal(clashes({ body: "x" }, start, { title: "T", body: "x" }), false);
  assert.equal(clashes({ title: "x" }, start, { title: "U", body: "B" }), true);
});

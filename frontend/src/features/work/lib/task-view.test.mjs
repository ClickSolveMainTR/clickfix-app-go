import assert from "node:assert/strict";
import { test } from "node:test";

import {
  fromViewFilters,
  sameFilters,
  toListQuery,
  toViewFilters,
} from "./task-view.ts";

const state = {
  q: " giriş ",
  columnFilters: [
    { id: "labels", value: ["l1"] },
    { id: "status", value: ["s2", "s1"] },
    { id: "assignee", value: [] },
  ],
  sorting: [{ id: "due_date", desc: true }],
  root: true,
};

test("a view keeps only what narrows or orders the list", () => {
  assert.deepEqual(toViewFilters(state), {
    q: "giriş",
    status: ["s1", "s2"],
    label: ["l1"],
    root: true,
    sort: "-due_date",
  });
  assert.deepEqual(
    toViewFilters({ q: "", columnFilters: [], sorting: [], root: false }),
    {},
  );
});

test("a view opens the list it was saved from", () => {
  const opened = fromViewFilters(toViewFilters(state));
  assert.ok(sameFilters(opened, state));
  assert.deepEqual(opened.sorting, [{ id: "due_date", desc: true }]);
});

test("values that are gone do not filter", () => {
  const opened = fromViewFilters(
    { status: ["old", "s1"], label: ["old"], assignee: ["me"] },
    { status: ["s1"], label: [] },
  );
  assert.deepEqual(opened.columnFilters, [
    { id: "status", value: ["s1"] },
    { id: "assignee", value: ["me"] },
  ]);
});

test("the order of the values does not make a view different", () => {
  const other = {
    ...state,
    columnFilters: [
      { id: "status", value: ["s1", "s2"] },
      { id: "labels", value: ["l1"] },
    ],
  };
  assert.ok(sameFilters(state, other));
  assert.ok(!sameFilters(state, { ...state, root: false }));
});

test("the query joins values with commas", () => {
  const query = toListQuery({ status: ["a", "b"], root: true, sort: "code" });
  assert.equal(query.status, "a,b");
  assert.equal(query.parent, "none");
  assert.equal(query.sort, "code");
  assert.equal(query.label, undefined);
});

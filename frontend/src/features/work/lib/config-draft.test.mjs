import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { transform } from "esbuild";

const { code } = await transform(
  await readFile(new URL("config-draft.ts", import.meta.url), "utf8"),
  { loader: "ts", format: "esm" },
);
const { findProblem, newRow, sameRows, toInput, toRows } = await import(
  "data:text/javascript;base64," + Buffer.from(code).toString("base64")
);

const item = (name, category = null, is_default = false) => ({
  uuid: `id-${name}`,
  name,
  color: "#3b82f6",
  category,
  is_default,
});

test("a customized set is a copy without the inherited ids", () => {
  const items = [item("Yapılacak", "todo")];
  assert.equal(toInput(toRows(items, false))[0].uuid, "id-Yapılacak");
  assert.ok(!("uuid" in toInput(toRows(items, true))[0]));
});

test("category is sent for statuses only", () => {
  assert.equal(toInput([newRow("status", "1")])[0].category, "in_progress");
  assert.ok(!("category" in toInput([newRow("label", "1")])[0]));
});

test("order and content count as a change, outer spaces do not", () => {
  const rows = toRows([item("A", "todo"), item("B", "done")], false);
  assert.ok(sameRows(rows, [{ ...rows[0], name: " A " }, rows[1]]));
  assert.ok(!sameRows(rows, [rows[1], rows[0]]));
  assert.ok(!sameRows(rows, [{ ...rows[0], color: "#000000" }, rows[1]]));
});

test("the rules of a set", () => {
  const rows = (...items) => toRows(items, false);
  const ok = [item("A", "todo"), item("B", "done")];
  assert.equal(findProblem("status", rows(...ok)), null);
  assert.equal(findProblem("status", rows(ok[1])), "todo_required");
  assert.equal(findProblem("status", rows(ok[0])), "done_required");
  assert.equal(findProblem("label", rows()), null);
  assert.equal(findProblem("label", rows(item(" "))), "name_required");
  assert.equal(findProblem("label", rows(item("a"), item("A"))), "name_taken");
  assert.equal(findProblem("priority", rows(item("A"))), "default_required");
  assert.equal(findProblem("priority", rows(item("A", null, true))), null);
  const states = [
    item("A", "open"),
    item("B", "pending"),
    item("C", "resolved"),
  ];
  assert.equal(findProblem("request_status", rows(...states)), null);
  assert.equal(
    findProblem("request_status", rows(states[0], states[2])),
    "request_states_required",
  );
});

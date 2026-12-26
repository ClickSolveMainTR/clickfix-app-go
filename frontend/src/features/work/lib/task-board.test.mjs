import assert from "node:assert/strict";
import { test } from "node:test";

import {
  boardSort,
  boardStatuses,
  columnAt,
  defaultDesc,
  withMoves,
} from "./task-board.ts";

const todo = { uuid: "todo" };
const doing = { uuid: "doing" };
const task = (uuid, status = todo) => ({ uuid, status });
const uuids = (column) => column.items.map((item) => item.uuid);

test("without an order the last changed task is on top", () => {
  const byChange = { id: "updated_at", desc: true };
  assert.deepEqual(boardSort([]), byChange);
  // Every card of a column has the same status.
  assert.deepEqual(boardSort([{ id: "status", desc: false }]), byChange);
  assert.deepEqual(boardSort([{ id: "due_date", desc: false }]), {
    id: "due_date",
    desc: false,
  });
  assert.equal(defaultDesc("code"), true);
  assert.equal(defaultDesc("priority"), false);
});

test("the status filter chooses the columns and keeps their order", () => {
  assert.deepEqual(boardStatuses([todo, doing], undefined), [todo, doing]);
  assert.deepEqual(boardStatuses([todo, doing], []), [todo, doing]);
  assert.deepEqual(boardStatuses([todo, doing], ["doing"]), [doing]);
});

test("a card is dropped in the visible column it is over or below", () => {
  const board = { left: 300, right: 900, top: 100 };
  const column = (id, left) => ({
    id,
    rect: { left, right: left + 280, top: 100 },
  });
  // The first one is scrolled out to the left, under the sidebar.
  const columns = [column("a", 0), column("b", 300), column("c", 600)];
  const at = (x, y) => columnAt({ x, y }, board, columns)?.id;
  assert.equal(at(400, 300), "b");
  assert.equal(at(700, 5000), "c");
  assert.equal(at(700, 50), undefined);
  assert.equal(at(150, 300), undefined);
  assert.equal(at(590, 300), undefined); // between two columns
  assert.equal(at(290, 300), "b"); // the finger is just beside the board
});

test("a card on its way is only in the new column", () => {
  const moves = { a: { task: task("a"), to: doing } };
  const from = withMoves(
    { items: [task("a"), task("b")], total: 30 },
    "todo",
    moves,
  );
  assert.deepEqual(uuids(from), ["b"]);
  assert.equal(from.total, 29);

  const to = withMoves({ items: [task("c", doing)], total: 1 }, "doing", moves);
  assert.deepEqual(uuids(to), ["a", "c"]);
  assert.equal(to.total, 2);
  assert.equal(to.items[0].status, doing);
});

test("a move the server already shows changes nothing", () => {
  const moves = { a: { task: task("a"), to: doing } };
  const from = withMoves({ items: [task("b")], total: 1 }, "todo", moves);
  assert.deepEqual([uuids(from), from.total], [["b"], 1]);
  const to = withMoves(
    { items: [task("c", doing), task("a", doing)], total: 2 },
    "doing",
    moves,
  );
  assert.deepEqual([uuids(to), to.total], [["c", "a"], 2]);
});

test("a task on two pages is shown once", () => {
  const column = withMoves(
    { items: [task("a"), task("b"), task("b")], total: 3 },
    "todo",
    {},
  );
  assert.deepEqual(uuids(column), ["a", "b"]);
});

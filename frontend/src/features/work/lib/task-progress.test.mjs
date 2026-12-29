import assert from "node:assert/strict";
import test from "node:test";

import { taskProgressState } from "./task-progress.ts";

test("a request says how far its tasks are", () => {
  const state = (total, done, cancelled) =>
    taskProgressState({ total, done, cancelled });
  assert.equal(state(0, 0, 0), "none");
  assert.equal(state(1, 0, 0), "open");
  assert.equal(state(3, 1, 1), "open");
  assert.equal(state(2, 2, 0), "done");
  assert.equal(state(2, 1, 1), "done");
  assert.equal(state(2, 0, 2), "cancelled");
});

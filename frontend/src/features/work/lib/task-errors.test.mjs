import assert from "node:assert/strict";
import { test } from "node:test";

import { taskErrorKey } from "./task-errors.ts";

const failure = (field, code) => ({
  code: "VALIDATION_ERROR",
  details: [{ field, code }],
});

test("a conflict has its own text", () => {
  assert.equal(
    taskErrorKey({ code: "WORK_TASK_CHANGED", details: [] }),
    "work.tasks.errors.changed",
  );
});

test("a cycle is told apart by its field", () => {
  assert.equal(
    taskErrorKey(failure("parent_uuid", "cycle")),
    "work.tasks.errors.parent_cycle",
  );
  assert.equal(
    taskErrorKey(failure("task_uuid", "cycle")),
    "work.tasks.errors.dependency_cycle",
  );
});

test("an unknown problem keeps the message of the server", () => {
  assert.equal(taskErrorKey(failure("title", "invalid")), null);
});

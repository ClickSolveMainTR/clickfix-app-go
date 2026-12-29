import assert from "node:assert/strict";
import test from "node:test";

import { milestoneOverdue, milestonePercent } from "./milestone.ts";

const m = { tasks: 3, done_tasks: 1, points: 8, done_points: 5 };

test("percent counts tasks or points", () => {
  assert.equal(milestonePercent(m, "tasks"), 33);
  assert.equal(milestonePercent(m, "points"), 62);
  assert.equal(
    milestonePercent({ ...m, points: 0, done_points: 0 }, "points"),
    33,
  );
  assert.equal(milestonePercent({ ...m, tasks: 0, done_tasks: 0 }, "tasks"), 0);
});

test("overdue only with open work after the date", () => {
  const due = { ...m, due_date: "2026-12-01" };
  assert.equal(milestoneOverdue(due, "2026-12-02"), true);
  assert.equal(milestoneOverdue(due, "2026-12-01"), false);
  assert.equal(
    milestoneOverdue({ ...due, done_tasks: 3 }, "2026-12-02"),
    false,
  );
  assert.equal(
    milestoneOverdue({ ...due, due_date: null }, "2026-12-02"),
    false,
  );
});

import assert from "node:assert/strict";
import test from "node:test";

import {
  completionRate,
  dashboardGoals,
  dashboardSprint,
} from "./dashboard.ts";

const goal = (uuid, project, department) => ({
  uuid,
  project: project ? { uuid: project } : null,
  department: department ? { uuid: department } : null,
});
const goals = [
  goal("org"),
  goal("dep", null, "d1"),
  goal("p1", "p1"),
  goal("p2", "p2"),
];
const ids = (rows) => rows.map((g) => g.uuid);

test("a project shows its own goals", () => {
  assert.deepEqual(ids(dashboardGoals(goals, { project: "p1" })), ["p1"]);
});

test("a department shows its goals and those of its projects", () => {
  assert.deepEqual(
    ids(dashboardGoals(goals, { department: "d1", projects: ["p2"] })),
    ["dep", "p2"],
  );
});

test("cancelled tasks do not lower the completion rate", () => {
  const categories = [
    { category: "done", tasks: 1 },
    { category: "cancelled", tasks: 2 },
  ];
  assert.equal(completionRate({ tasks: 5, categories }), 33);
  assert.equal(completionRate({ tasks: 2, categories }), null);
});

test("the active sprint, else the one closed last", () => {
  const sprint = (uuid, status, closed_at = null) => ({
    uuid,
    status,
    closed_at,
  });
  const closed = [
    sprint("a", "closed", "2026-12-20T00:00:00Z"),
    sprint("b", "closed", "2026-12-10T00:00:00Z"),
  ];
  assert.equal(
    dashboardSprint([sprint("n", "planned"), sprint("x", "active"), ...closed])
      ?.uuid,
    "x",
  );
  assert.equal(dashboardSprint([sprint("n", "planned"), ...closed])?.uuid, "a");
  assert.equal(dashboardSprint([sprint("n", "planned")]), undefined);
});

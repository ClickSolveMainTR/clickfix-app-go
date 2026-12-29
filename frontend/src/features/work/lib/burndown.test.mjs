import assert from "node:assert/strict";
import { test } from "node:test";

import { burndownSeries } from "./burndown.ts";

const day = (date, total, remaining) => ({
  date,
  total_tasks: total,
  remaining_tasks: remaining,
  total_points: total * 3,
  remaining_points: remaining * 3,
});

test("burndown series covers the whole sprint and marks days not reached", () => {
  const sprint = { start_date: "2026-01-30", end_date: "2026-02-02" };
  const series = burndownSeries(
    { sprint, burndown: [day("2026-01-30", 4, 4), day("2026-01-31", 4, 3)] },
    "tasks",
  );
  assert.deepEqual(
    series.map((p) => [p.date, p.ideal, p.remaining]),
    [
      ["2026-01-30", 3, 4],
      ["2026-01-31", 2, 3],
      ["2026-02-01", 1, null],
      ["2026-02-02", 0, null],
    ],
  );
});

test("burndown series goes past the end of a late sprint", () => {
  const sprint = { start_date: "2026-01-01", end_date: "2026-01-01" };
  const series = burndownSeries(
    { sprint, burndown: [day("2026-01-01", 2, 2), day("2026-01-02", 2, 1)] },
    "points",
  );
  assert.deepEqual(
    series.map((p) => [p.ideal, p.remaining]),
    [
      [0, 6],
      [0, 3],
    ],
  );
});

test("a sprint that has not started has no series", () => {
  assert.deepEqual(burndownSeries({ sprint: {}, burndown: [] }, "tasks"), []);
});

test("the ideal line starts from the first day with tasks", () => {
  const sprint = { start_date: "2026-01-01", end_date: "2026-01-02" };
  const series = burndownSeries(
    { sprint, burndown: [day("2026-01-01", 0, 0), day("2026-01-02", 4, 4)] },
    "tasks",
  );
  assert.deepEqual(
    series.map((p) => p.ideal),
    [2, 0],
  );
});

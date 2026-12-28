import assert from "node:assert/strict";
import test from "node:test";

import { defaultRange, rangeProblem, rangeToApi } from "./chat-review.ts";

const now = new Date(2027, 0, 10, 15, 30);

test("the range starts with the last week", () => {
  assert.deepEqual(defaultRange(now), { from: "2027-01-04", to: "2027-01-10" });
  assert.equal(rangeProblem(defaultRange(now), now), null);
});

test("a range is in order, in the past and at most 90 days", () => {
  const problem = (from, to) => rangeProblem({ from, to }, now);
  assert.equal(problem("", "2027-01-10"), "order");
  assert.equal(problem("2027-01-09", "2027-01-08"), "order");
  assert.equal(problem("2027-01-09", "2027-01-11"), "future");
  assert.equal(problem("2026-10-13", "2027-01-10"), null);
  assert.equal(problem("2026-10-12", "2027-01-10"), "too_long");
});

test("whole days are sent, and never the future", () => {
  assert.deepEqual(rangeToApi({ from: "2027-01-08", to: "2027-01-09" }, now), {
    from: new Date(2027, 0, 8).toISOString(),
    to: new Date(2027, 0, 10).toISOString(),
  });
  assert.equal(
    rangeToApi({ from: "2027-01-10", to: "2027-01-10" }, now).to,
    now.toISOString(),
  );
  const long = rangeToApi({ from: "2026-10-13", to: "2027-01-10" }, now);
  assert.ok(new Date(long.to) - new Date(long.from) <= 90 * 24 * 3600 * 1000);
});

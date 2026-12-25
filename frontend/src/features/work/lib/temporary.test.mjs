import assert from "node:assert/strict";
import test from "node:test";

import { emptyPeriod, periodProblem, periodToTemporary } from "./temporary.ts";

const now = new Date(2026, 11, 25, 15, 30);
const period = (starts, ends) => ({ temporary: true, starts, ends });

test("permanent access has no window", () => {
  assert.equal(periodToTemporary(emptyPeriod(now), now), undefined);
  assert.equal(periodProblem(emptyPeriod(now), now), null);
});

test("seven days by default, over the end of the year", () => {
  assert.equal(emptyPeriod(now).ends, "2027-01-01");
});

test("without a start it begins now and lasts to the end of the day", () => {
  assert.deepEqual(periodToTemporary(period("", "2026-12-25"), now), {
    starts_at: null,
    expires_at: new Date(2026, 11, 25, 23, 59, 59).toISOString(),
  });
  // Today is now: its midnight has passed.
  assert.equal(
    periodToTemporary(period("2026-12-25", "2026-12-26"), now).starts_at,
    null,
  );
});

test("a later start is midnight of that day", () => {
  assert.equal(
    periodToTemporary(period("2027-01-04", "2027-01-05"), now).starts_at,
    new Date(2027, 0, 4).toISOString(),
  );
});

test("problems", () => {
  assert.equal(
    periodProblem(period("2026-12-24", "2026-12-30"), now),
    "starts_past",
  );
  assert.equal(periodProblem(period("", ""), now), "ends_before");
  assert.equal(periodProblem(period("", "2026-12-24"), now), "ends_before");
  assert.equal(
    periodProblem(period("2027-01-04", "2027-01-03"), now),
    "ends_before",
  );
  assert.equal(periodProblem(period("", "2027-01-23"), now), null);
  assert.equal(periodProblem(period("", "2027-01-24"), now), "too_long");
});

test("the longest period stays under 30 days", () => {
  for (const starts of ["", "2027-01-04", "2027-10-10"]) {
    const from = starts ? new Date(`${starts}T00:00:00`) : now;
    const last = new Date(
      from.getFullYear(),
      from.getMonth(),
      from.getDate() + 29,
    );
    const day = `${last.getFullYear()}-${String(last.getMonth() + 1).padStart(2, "0")}-${String(last.getDate()).padStart(2, "0")}`;
    assert.equal(periodProblem(period(starts, day), now), null);
    const { expires_at } = periodToTemporary(period(starts, day), now);
    assert.ok(new Date(expires_at) - from < 30 * 24 * 60 * 60 * 1000);
  }
});

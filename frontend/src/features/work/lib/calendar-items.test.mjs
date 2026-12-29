import assert from "node:assert/strict";
import test from "node:test";

import { calendarDay, calendarEnd } from "./calendar-items.ts";

test("a day is local midnight and the end is exclusive", () => {
  assert.equal(calendarDay("2027-03-31").getDate(), 31);
  assert.equal(calendarDay("2027-03-31").getHours(), 0);
  assert.equal(calendarEnd("2027-03-31").getMonth(), 3);
  assert.equal(calendarEnd("2027-03-31").getDate(), 1);
});

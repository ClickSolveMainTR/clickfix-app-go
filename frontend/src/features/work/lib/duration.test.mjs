import assert from "node:assert/strict";
import { test } from "node:test";

import { entryRange, formatDuration } from "./duration.ts";

test("formats seconds as hours and minutes", () => {
  assert.equal(formatDuration(0), "0:00");
  assert.equal(formatDuration(7559), "2:05");
  assert.equal(formatDuration(90061, true), "25:01:01");
});

test("an end before the start is on the next day", () => {
  const hours = ({ started_at, ended_at }) =>
    (Date.parse(ended_at) - Date.parse(started_at)) / 3600000;
  assert.equal(hours(entryRange("2026-12-24", "09:00", "10:30")), 1.5);
  assert.equal(hours(entryRange("2026-12-24", "23:00", "01:00")), 2);
});

import assert from "node:assert/strict";
import { test } from "node:test";

import {
  durationInWords,
  entryRange,
  formatDuration,
  roundEstimate,
} from "./duration.ts";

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

test("writes a duration with its units", () => {
  assert.equal(durationInWords(12600, "tr"), "3 saat 30 dakika");
  assert.equal(durationInWords(10800, "tr"), "3 saat");
  assert.equal(durationInWords(2700, "tr"), "45 dakika");
  assert.equal(durationInWords(3660, "en"), "1 hour 1 minute");
  assert.equal(durationInWords(3599, "tr"), "1 saat");
  assert.equal(durationInWords(5, "tr"), "1 dakika");
});

test("rounds an estimate to 5 minutes", () => {
  assert.equal(roundEstimate(12700), 12600);
  assert.equal(roundEstimate(20), 300);
});

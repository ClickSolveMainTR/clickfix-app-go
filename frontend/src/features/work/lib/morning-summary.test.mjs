import assert from "node:assert/strict";
import test from "node:test";

import {
  formatDay,
  formatInZone,
  groupByProject,
  hourLabel,
  isWebUrl,
  validHours,
} from "./morning-summary.ts";

const request = (number, project, created_at) => ({
  uuid: `r${number}`,
  number,
  subject: `Request ${number}`,
  created_at,
  project,
  analysis: null,
  pull_requests: [],
});

const beta = { uuid: "p2", name: "Beta", private: true };
const alpha = { uuid: "p1", name: "Alpha", private: false };

test("requests are grouped by project, oldest first", () => {
  const groups = groupByProject([
    request(3, beta, "2026-12-30T02:00:00Z"),
    request(2, alpha, "2026-12-30T01:00:00Z"),
    request(1, beta, "2026-12-29T22:00:00Z"),
  ]);
  assert.deepEqual(
    groups.map((g) => [g.name, g.private, g.requests.map((r) => r.number)]),
    [
      ["Alpha", false, [2]],
      ["Beta", true, [1, 3]],
    ],
  );
  assert.deepEqual(groupByProject([]), []);
});

test("only web links are opened", () => {
  assert.equal(isWebUrl("https://github.com/o/r/pull/1"), true);
  assert.equal(isWebUrl("http://example.com"), true);
  assert.equal(isWebUrl("javascript:alert(1)"), false);
  assert.equal(isWebUrl("not a url"), false);
  assert.equal(isWebUrl(""), false);
});

test("hours as the API accepts them", () => {
  assert.equal(validHours(9, 18), true);
  assert.equal(validHours(0, 24), true);
  assert.equal(validHours(18, 9), false);
  assert.equal(validHours(9, 9), false);
  assert.equal(validHours(24, 24), false);
  assert.equal(validHours(0, 0), false);
  assert.equal(hourLabel(9), "09:00");
  assert.equal(hourLabel(24), "24:00");
});

test("the day does not move with the zone", () => {
  assert.match(formatDay("2026-12-30", "en"), /December 30, 2026/);
  assert.match(formatDay("2026-12-30", "tr"), /30 Aralık 2026/);
});

test("moments are shown in the organization's zone", () => {
  // 06:00 UTC is 09:00 in Istanbul.
  assert.match(
    formatInZone("2026-12-30T06:00:00Z", "Europe/Istanbul", "tr"),
    /09:00/,
  );
  // An unknown zone falls back to the raw value.
  assert.equal(
    formatInZone("2026-12-30T06:00:00Z", "Not/AZone", "en"),
    "2026-12-30T06:00:00Z",
  );
});

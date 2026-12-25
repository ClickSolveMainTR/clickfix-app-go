import assert from "node:assert/strict";
import test from "node:test";

import { alertRecordsQuery, dayRange, maxSeqOf } from "./audit-log.ts";

test("a range covers whole local days", () => {
  assert.deepEqual(dayRange("2026-12-25", "2026-12-31"), {
    from: new Date(2026, 11, 25).toISOString(),
    to: new Date(2027, 0, 1).toISOString(),
  });
  assert.deepEqual(dayRange("2026-12-25", "2026-12-25"), {
    from: new Date(2026, 11, 25).toISOString(),
    to: new Date(2026, 11, 26).toISOString(),
  });
});

test("either end can be open", () => {
  assert.deepEqual(dayRange("", ""), { from: undefined, to: undefined });
  assert.equal(dayRange("2026-12-25", "").to, undefined);
  assert.equal(dayRange("", "2026-12-25").from, undefined);
});

test("days in the wrong order are swapped", () => {
  assert.deepEqual(
    dayRange("2026-12-31", "2026-12-25"),
    dayRange("2026-12-25", "2026-12-31"),
  );
});

test("later pages stay at the first page's newest record", () => {
  const anchor = { filters: "a", seq: 42 };
  assert.equal(maxSeqOf(anchor, "a", 50), 42);
  assert.equal(maxSeqOf(anchor, "a", 0), undefined);
  assert.equal(maxSeqOf(anchor, "b", 50), undefined);
  assert.equal(maxSeqOf(null, "a", 50), undefined);
});

test("an alarm opens the records it counted", () => {
  const first_at = new Date(2026, 11, 25, 23, 58).toISOString();
  const last_at = new Date(2026, 11, 26, 0, 3).toISOString();
  const actor = { type: "user", uuid: "u-1" };
  assert.equal(
    alertRecordsQuery({ rule: "mass_delete", actor, first_at, last_at }),
    "?actor=u-1&from=2026-12-25&to=2026-12-26",
  );
  // Reading the log is hidden unless asked for.
  assert.equal(
    alertRecordsQuery({
      rule: "audit_export",
      actor: { type: "user", uuid: null },
      first_at,
      last_at: first_at,
    }),
    "?from=2026-12-25&to=2026-12-25&reads=1",
  );
  assert.equal(
    alertRecordsQuery({
      rule: "broken_chain",
      actor: null,
      first_at: null,
      last_at: null,
    }),
    "",
  );
});

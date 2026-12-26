import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { grantText, isOverdue, quarterText } from "./access-review.ts";

const texts = (locale) => {
  const file = new URL(`../../../locales/${locale}/work.json`, import.meta.url);
  const all = JSON.parse(readFileSync(file, "utf8"));
  return (key, params = {}) => {
    const text = all[key.replace(/^work\./, "")];
    assert.ok(text, `${locale}: ${key}`);
    return text.replace(/\{\{(\w+)\}\}/g, (_, name) => params[name]);
  };
};
const now = new Date("2027-01-10T00:00:00Z");
const grant = (type, more = {}) => ({
  scope: { type, uuid: "s", name: "Satış" },
  role: "editor",
  custom_role: null,
  starts_at: null,
  expires_at: null,
  can_revoke: true,
  ...more,
});

test("quarters", () => {
  assert.equal(quarterText(texts("tr"), "2027-01-01"), "2027, 1. çeyrek");
  assert.equal(quarterText(texts("en"), "2027-10-01"), "Q4 2027");
});

test("only an open review is overdue", () => {
  const due_at = "2027-01-09T00:00:00Z";
  assert.equal(isOverdue({ status: "open", due_at }, now), true);
  assert.equal(isOverdue({ status: "missed", due_at }, now), false);
  assert.equal(
    isOverdue({ status: "open", due_at: "2027-01-11T00:00:00Z" }, now),
    false,
  );
});

test("grants on every kind of scope, in both languages", () => {
  for (const type of ["organization", "department", "team", "project"]) {
    for (const locale of ["tr", "en"]) {
      assert.ok(grantText(texts(locale), grant(type), String, now));
    }
  }
});

test("a custom role that starts later and ends", () => {
  assert.equal(
    grantText(
      texts("tr"),
      grant("department", {
        role: "custom",
        custom_role: { uuid: "r", name: "Planlayıcı" },
        starts_at: "2027-01-11",
        expires_at: "2027-01-20",
      }),
      String,
      now,
    ),
    "Satış departmanında Planlayıcı, 2027-01-11 tarihinde başlar, 2027-01-20 tarihine kadar",
  );
});

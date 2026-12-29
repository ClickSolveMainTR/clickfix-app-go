import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { reasonText } from "./access-text.ts";

const texts = (locale) => {
  const file = new URL(`../../../locales/${locale}/work.json`, import.meta.url);
  const all = JSON.parse(readFileSync(file, "utf8"));
  return (key, params = {}) => {
    const text = all[key.replace(/^work\./, "")];
    assert.ok(text, `${locale}: ${key}`);
    return text.replace(/\{\{(\w+)\}\}/g, (_, name) => params[name]);
  };
};
const day = () => "11.01.2027";
const role = (scope, subject, more = {}) => ({
  kind: "role",
  role: "editor",
  custom_role: null,
  scope: { type: scope, uuid: "s", name: "Satış" },
  subject: { type: subject, uuid: "u", name: "Destek" },
  expires_at: null,
  ...more,
});

test("a role through a team, with an end", () => {
  assert.equal(
    reasonText(
      texts("tr"),
      role("department", "team", { expires_at: "2027-01-11T20:59:59Z" }),
      day,
    ),
    "Satış departmanında Düzenleyen, Destek ekibinin üyesi olduğu için, 11.01.2027 tarihine kadar",
  );
});

test("a custom role shows its own name and a person no detour", () => {
  assert.equal(
    reasonText(
      texts("tr"),
      role("project", "user", {
        role: "custom",
        custom_role: { uuid: "r", name: "Planlayıcı" },
      }),
      day,
    ),
    "Bu projede Planlayıcı",
  );
});

test("every kind has a text in both languages", () => {
  for (const t of [texts("tr"), texts("en")]) {
    for (const scope of ["project", "department", "organization"])
      for (const subject of ["user", "team", "department"])
        assert.ok(reasonText(t, role(scope, subject), day));
    for (const kind of ["internal", "owner", "break_glass"])
      assert.ok(
        reasonText(
          t,
          { ...role("project", "user"), kind, scope: null, subject: null },
          day,
        ),
      );
  }
});

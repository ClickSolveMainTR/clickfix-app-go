import assert from "node:assert/strict";
import test from "node:test";

import { grantableRoles, requestableRoles } from "./access-request.ts";

const project = (more = {}) => ({
  archived_at: null,
  can_edit: false,
  ...more,
});
const member = (role, expires_at = "2027-01-02T10:00:00Z") => ({
  role,
  expires_at,
});

test("what can be asked for on a project the caller sees", () => {
  for (const [name, input, own, want] of [
    ["not a member", project(), undefined, ["editor"]],
    ["edits by other means", project({ can_edit: true }), undefined, []],
    ["temporary viewer", project(), member("viewer"), ["viewer", "editor"]],
    [
      "temporary editor",
      project({ can_edit: true }),
      member("editor"),
      ["editor"],
    ],
    ["temporary manager", project({ can_edit: true }), member("manager"), []],
    ["permanent viewer", project(), member("viewer", null), []],
    [
      "archived",
      project({ archived_at: "2026-12-01T00:00:00Z" }),
      member("viewer"),
      [],
    ],
  ]) {
    assert.deepEqual(requestableRoles(input, own), want, name);
  }
});

test("an approval gives the role asked for or a lower one", () => {
  assert.deepEqual(grantableRoles("viewer"), ["viewer"]);
  assert.deepEqual(grantableRoles("editor"), ["viewer", "editor"]);
});

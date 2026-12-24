import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { transform } from "esbuild";

const { code } = await transform(
  await readFile(new URL("tree.ts", import.meta.url), "utf8"),
  { loader: "ts", format: "esm" },
);
const { buildDepartmentTree, moveOptions, placeInput } = await import(
  "data:text/javascript;base64," + Buffer.from(code).toString("base64")
);

const team = (uuid, department_uuid, parent_uuid = null, depth = 0) => ({
  uuid,
  name: uuid.toUpperCase(),
  color: "",
  department_uuid,
  parent_uuid,
  depth,
  member_count: 0,
});
const department = (uuid) => ({
  uuid,
  name: uuid.toUpperCase(),
  color: "",
  sort_order: 0,
  member_count: 0,
});

// d1: a > b > c, e; d2: empty; no department: f
const tree = {
  departments: [department("d1"), department("d2")],
  teams: [
    team("a", "d1"),
    team("e", "d1"),
    team("f", null),
    team("b", "d1", "a", 1),
    team("c", "d1", "b", 2),
  ],
};
const byUuid = (uuid) => tree.teams.find((t) => t.uuid === uuid);
const places = (uuid) => moveOptions(tree, byUuid(uuid)).map((o) => o.place);

test("teams nest under their parent, those without a department come last", () => {
  const [d1, d2, none] = buildDepartmentTree(tree);
  assert.deepEqual(
    d1.teams.map((t) => t.uuid),
    ["a", "e"],
  );
  assert.equal(d1.teams[0].children[0].children[0].uuid, "c");
  assert.deepEqual(d2.teams, []);
  assert.equal(none.department, null);
  assert.equal(none.teams[0].uuid, "f");
});

test("a team cannot move to itself, its sub-teams or where it is", () => {
  assert.deepEqual(places("a"), ["team:e", "department:d2", "none", "team:f"]);
  assert.deepEqual(places("b"), [
    "department:d1",
    "team:e",
    "department:d2",
    "none",
    "team:f",
  ]);
  assert.ok(!places("f").includes("none"));
});

test("options carry the path and department of the place", () => {
  const option = moveOptions(tree, byUuid("f")).find(
    (o) => o.place === "team:c",
  );
  assert.deepEqual(option.path, ["D1", "A", "B", "C"]);
  assert.equal(option.departmentUuid, "d1");
});

test("the request leaves the department to the parent team", () => {
  assert.deepEqual(placeInput("team:a"), { parent_uuid: "a" });
  assert.deepEqual(placeInput("department:d1"), {
    parent_uuid: null,
    department_uuid: "d1",
  });
  assert.deepEqual(placeInput("none"), {
    parent_uuid: null,
    department_uuid: null,
  });
});

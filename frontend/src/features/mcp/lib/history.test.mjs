import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { transform } from "esbuild";

async function load(name) {
  const { code } = await transform(
    await readFile(new URL(name, import.meta.url), "utf8"),
    { loader: "ts", format: "esm" },
  );
  return import(
    `data:text/javascript;base64,${Buffer.from(code).toString("base64")}`
  );
}

const { resultTone, resultKey, argumentsLine } = await load("./history.ts");

test("every recorded result has a tone and a label", () => {
  assert.equal(resultTone("ok"), "success");
  assert.equal(resultTone("approval_required"), "warning");
  assert.equal(resultTone("not_allowed"), "danger");
  assert.equal(resultTone("something_new"), "secondary");
  assert.equal(resultKey("not_allowed"), "mcp.history.result.not_allowed");
  assert.equal(resultKey("something_new"), "mcp.history.result.other");
});

test("arguments become one short line", () => {
  assert.equal(
    argumentsLine({ project_uuid: "p", email: "***", empty: "", role: "all" }),
    "project_uuid: p, email: ***, role: all",
  );
  assert.equal(argumentsLine(null), "");
  assert.equal(argumentsLine(["x"]), "");
  const long = argumentsLine({ q: "x".repeat(300) }, 20);
  assert.equal(long.length, 20);
  assert.ok(long.endsWith("…"));
});

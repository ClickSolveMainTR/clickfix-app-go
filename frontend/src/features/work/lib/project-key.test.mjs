import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { transform } from "esbuild";

const { code } = await transform(
  await readFile(new URL("project-key.ts", import.meta.url), "utf8"),
  { loader: "ts", format: "esm" },
);
const { normalizeProjectKey, suggestProjectKey } = await import(
  "data:text/javascript;base64," + Buffer.from(code).toString("base64")
);

test("suggests a key from the project name", () => {
  for (const [name, key] of [
    ["Mobil", "MOB"],
    ["Mobil Uygulama", "MU"],
    ["İnsan Kaynakları", "IK"],
    ["ışık", "ISI"],
    ["Çağrı Şubesi Ödeme", "CSO"],
    ["Bir iki üç dört beş altı", "BIUDB"],
    ["Web 2", "W2"],
  ]) {
    assert.equal(suggestProjectKey(name), key, name);
  }
});

test("suggests nothing when the name gives no valid key", () => {
  for (const name of ["", "  ", "A", "2026 Planı", "日本"]) {
    assert.equal(suggestProjectKey(name), "", name);
  }
});

test("keeps only the characters a key may have", () => {
  assert.equal(normalizeProjectKey("mob-ıi 1"), "MOBII1");
  assert.equal(normalizeProjectKey("abcdefghijklm"), "ABCDEFGHIJ");
});

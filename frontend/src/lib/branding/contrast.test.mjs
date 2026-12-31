import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { transform } from "esbuild";

const { code } = await transform(
  await readFile(new URL("./contrast.ts", import.meta.url), "utf8"),
  { loader: "ts", format: "esm" },
);
const c = await import(
  `data:text/javascript;base64,${Buffer.from(code).toString("base64")}`
);

test("parseHex reads short and long forms only", () => {
  assert.deepEqual(c.parseHex("#fff"), [255, 255, 255]);
  assert.deepEqual(c.parseHex("087313"), [8, 115, 19]);
  assert.equal(c.parseHex("rgb(0,0,0)"), null);
  assert.equal(c.parseHex("#12345"), null);
});

test("contrastRatio follows WCAG", () => {
  assert.equal(c.contrastRatio("#000", "#fff"), 21);
  assert.equal(c.contrastRatio("#777", "#777"), 1);
  assert.equal(c.contrastRatio("red", "#fff"), null);
});

test("readableText picks the text that reads better", () => {
  // ClickFix green and dark brands keep white.
  assert.equal(c.readableText("#087313"), c.LIGHT_TEXT);
  assert.equal(c.readableText("#1e3a8a"), c.LIGHT_TEXT);
  // Light brands (yellow, cyan, pastel) get dark text.
  for (const light of ["#facc15", "#22d3ee", "#fde68a", "#ffffff"]) {
    assert.equal(c.readableText(light), c.DARK_TEXT, light);
  }
  // Unknown formats keep the old white.
  assert.equal(c.readableText("oklch(0.7 0.1 200)"), c.LIGHT_TEXT);
});

test("the chosen text reaches at least 3:1 (WCAG large text and icons) on saturated brands", () => {
  for (const bg of ["#e11d48", "#2563eb", "#16a34a", "#f97316", "#a855f7"]) {
    const ratio = c.contrastRatio(bg, c.readableText(bg));
    assert.ok(ratio >= 3, `${bg}: ${ratio}`);
  }
});

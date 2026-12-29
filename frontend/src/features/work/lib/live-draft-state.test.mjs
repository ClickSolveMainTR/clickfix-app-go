import assert from "node:assert/strict";
import { test } from "node:test";

import { isOutdated, needsText } from "./live-draft-state.ts";

const draft = { base: "Merhaba", version: 3, written: "Merhaba" };

test("a new draft needs the text, a kept one does not", () => {
  const saved = { text: "", version: 1 };
  const none = { base: null, version: 0, written: null };
  assert.equal(needsText(none, saved, ""), true);
  assert.equal(needsText({ ...none, base: "" }, saved, "yazı"), false);
  assert.equal(
    needsText(draft, { text: "Merhaba", version: 3 }, "Merhaba dünya"),
    false,
  );
});

test("a text changed elsewhere replaces only an untouched draft", () => {
  const saved = { text: "Selam", version: 4 };
  assert.equal(needsText(draft, saved, "Merhaba"), true);
  assert.equal(needsText(draft, saved, "Merhaba dünya"), false);
});

test("a page that is behind does not bring the old text back", () => {
  assert.equal(isOutdated(draft, { text: "Eski", version: 2 }), false);
  // Another field of the task changed.
  assert.equal(isOutdated(draft, { text: "Merhaba", version: 9 }), false);
  assert.equal(isOutdated(draft, { text: "Selam", version: 4 }), true);
});

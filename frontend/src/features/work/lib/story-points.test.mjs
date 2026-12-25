import assert from "node:assert/strict";
import { test } from "node:test";

import { pointOptions, pointSize, pointStep } from "./story-points.ts";

const t = (key) => key.split("_").at(-1);

test("names a value by the next step of the scale", () => {
  assert.deepEqual([0, 1, 4, 5, 21, 40].map(pointStep), [1, 1, 5, 5, 21, 21]);
  assert.equal(pointSize(4, t), "5");
});

test("lists the scale and a current value outside it", () => {
  assert.equal(pointOptions("", t).length, 7);
  assert.equal(pointOptions("5", t).length, 7);
  assert.deepEqual(pointOptions("4", t)[0], { value: "4", label: "4 · 5" });
});

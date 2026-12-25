import assert from "node:assert/strict";
import test from "node:test";

import { requestErrorKey } from "./request-errors.ts";

test("a refused change of a request has its own text", () => {
  const refused = { field: "status_uuid", code: "refused" };
  assert.equal(
    requestErrorKey({ code: "VALIDATION_ERROR", details: [refused] }),
    "work.requests.errors.not_resolvable",
  );
  assert.equal(
    requestErrorKey({ code: "WORK_REQUEST_LINKED", details: [] }),
    "work.requests.errors.linked",
  );
  assert.equal(requestErrorKey({ code: "INTERNAL_ERROR", details: [] }), null);
});

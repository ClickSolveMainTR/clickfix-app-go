import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { transform } from "esbuild";

const { code } = await transform(
  await readFile(new URL("./portal-session.ts", import.meta.url), "utf8"),
  { loader: "ts", format: "esm" },
);
const { portalCookie, readPortalToken, validPortalSegment } = await import(
  `data:text/javascript;base64,${Buffer.from(code).toString("base64")}`
);

const token = "ab".repeat(32);

test("the session cookie is out of reach of scripts and of other portals", () => {
  const expires = new Date(Date.now() + 60_000).toISOString();
  const cookie = portalCookie("acme", token, expires, true);
  assert.match(cookie, new RegExp(`^clickfix-portal=${token}; `));
  assert.match(cookie, /; Path=\/api\/v1\/work\/portal\/acme; /);
  assert.match(cookie, /; Max-Age=(59|60); HttpOnly; SameSite=Lax; Secure$/);
});

test("signing out and a bad expiry end the session", () => {
  assert.match(portalCookie("acme", null, undefined, false), /Max-Age=0;/);
  assert.match(portalCookie("acme", token, "soon", false), /Max-Age=0;/);
});

test("only a well-formed token is read", () => {
  assert.equal(readPortalToken(`a=1; clickfix-portal=${token}; b=2`), token);
  assert.equal(readPortalToken("clickfix-portal=x"), null);
  assert.equal(readPortalToken(`other-clickfix-portal=${token}`), null);
  assert.equal(readPortalToken(null), null);
});

test("segments cannot leave the portal or the cookie path", () => {
  assert.ok(validPortalSegment("acme"));
  for (const bad of ["", ".", "..", "a/b", "a%2f", "a;b", "a b", "a?b"]) {
    assert.ok(!validPortalSegment(bad), bad);
  }
});

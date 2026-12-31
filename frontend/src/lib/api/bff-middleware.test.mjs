import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import { transform } from "esbuild";
import createClient from "openapi-fetch";

async function load(name) {
  const { code } = await transform(
    await readFile(new URL(name, import.meta.url), "utf8"),
    { loader: "ts", format: "esm" },
  );
  return import(
    `data:text/javascript;base64,${Buffer.from(code).toString("base64")}`
  );
}

const { createBffMiddleware } = await load("./bff-middleware.ts");

const json = (status, body) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });

const stepUpRequired = () =>
  json(403, { success: false, error: { code: "STEP_UP_REQUIRED" } });

/**
 * A client as the app builds it, with the first answer given by `first` and
 * every repeated request recorded with the body that actually went out.
 */
function setup({ first, stepUp = true, refresh = true } = {}) {
  const sent = [];
  const resent = [];
  const calls = { stepUp: 0, refresh: 0, authFailure: 0 };
  const client = createClient({
    baseUrl: "http://app.test",
    // The first send consumes the body, as the browser's fetch does.
    fetch: async (request) => {
      sent.push({ method: request.method, body: await request.text() });
      return first();
    },
  });
  client.use(
    createBffMiddleware({
      fetch: async (request) => {
        resent.push({
          method: request.method,
          url: request.url,
          body: await request.text(),
          organization: request.headers.get("X-Organization"),
        });
        return json(200, { success: true, data: { ok: true } });
      },
      stepUp: async () => {
        calls.stepUp++;
        return stepUp;
      },
      refresh: async () => {
        calls.refresh++;
        return refresh;
      },
      onAuthFailure: () => {
        calls.authFailure++;
      },
      organizationSlug: () => "acme",
    }),
  );
  return { client, sent, resent, calls };
}

for (const method of ["POST", "PUT", "PATCH"]) {
  test(`${method} goes out again with its body after a step-up`, async () => {
    const { client, sent, resent, calls } = setup({ first: stepUpRequired });
    const body = { reason: "incident", minutes: 30 };
    const result = await client[method]("/v1/work/break-glass", { body });

    assert.equal(calls.stepUp, 1);
    assert.equal(sent.length, 1);
    assert.deepEqual(JSON.parse(sent[0].body), body);
    assert.equal(resent.length, 1);
    assert.equal(resent[0].method, method);
    assert.deepEqual(JSON.parse(resent[0].body), body);
    assert.equal(resent[0].organization, "acme");
    assert.equal(result.response.status, 200);
    assert.deepEqual(result.data, { success: true, data: { ok: true } });
  });

  test(`${method} goes out again with its body after a session refresh`, async () => {
    const { client, resent, calls } = setup({
      first: () => json(401, { success: false }),
    });
    const body = { name: "Kayıt", tags: ["a", "b"] };
    const result = await client[method]("/v1/tenant/contacts", { body });

    assert.equal(calls.refresh, 1);
    assert.equal(resent.length, 1);
    assert.equal(resent[0].method, method);
    assert.deepEqual(JSON.parse(resent[0].body), body);
    assert.equal(result.response.status, 200);
  });
}

test("a failed step-up returns the 403 and sends nothing again", async () => {
  const { client, resent } = setup({ first: stepUpRequired, stepUp: false });
  const result = await client.POST("/v1/work/break-glass", {
    body: { reason: "x" },
  });
  assert.equal(resent.length, 0);
  assert.equal(result.response.status, 403);
});

test("another 403 is not retried and asks for no step-up", async () => {
  const { client, resent, calls } = setup({
    first: () => json(403, { success: false, error: { code: "FORBIDDEN" } }),
  });
  const result = await client.POST("/v1/tenant/contacts", { body: {} });
  assert.equal(calls.stepUp, 0);
  assert.equal(resent.length, 0);
  assert.equal(result.response.status, 403);
});

test("a failed refresh reports the auth failure and returns the 401", async () => {
  const { client, resent, calls } = setup({
    first: () => json(401, { success: false }),
    refresh: false,
  });
  const result = await client.PUT("/v1/tenant/contacts", { body: { a: 1 } });
  assert.equal(calls.authFailure, 1);
  assert.equal(resent.length, 0);
  assert.equal(result.response.status, 401);
});

test("auth routes are not refreshed on 401", async () => {
  const { client, calls } = setup({ first: () => json(401, {}) });
  await client.POST("/v1/auth/login", { body: { email: "a" } });
  assert.equal(calls.refresh, 0);
});

test("the organization goes only to tenant and work routes", async () => {
  const seen = [];
  const client = createClient({
    baseUrl: "http://app.test",
    fetch: async (request) => {
      seen.push(request.headers.get("X-Organization"));
      return json(200, {});
    },
  });
  client.use(
    createBffMiddleware({
      fetch: async () => json(200, {}),
      stepUp: async () => false,
      refresh: async () => false,
      onAuthFailure: () => {},
      organizationSlug: () => "acme",
    }),
  );
  await client.GET("/v1/work");
  await client.GET("/v1/tenant/contacts");
  await client.GET("/v1/platform/users");
  assert.deepEqual(seen, ["acme", "acme", null]);
});

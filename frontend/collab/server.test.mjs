import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import {
  HocuspocusProvider,
  HocuspocusProviderWebsocket,
} from "@hocuspocus/provider";
import * as Y from "yjs";

import { createCollabServer, draftsApi } from "./server.mjs";

const until = async (check, what) => {
  const end = Date.now() + 5_000;
  while (!check()) {
    if (Date.now() > end) assert.fail(`timed out: ${what}`);
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
};

const kept = new Map();
const revoked = new Set();
let failStores = false;
const api = {
  // The token of these tests is the name of the person.
  authorize: async (_document, token) => {
    if (!token || token === "stranger" || revoked.has(token)) {
      throw Object.assign(new Error("no"), { status: 403 });
    }
    return { uuid: token, name: `${token} T` };
  },
  stillAllowed: async (_document, people) =>
    people.filter((one) => !revoked.has(one)),
  load: async (document) => kept.get(document) ?? null,
  store: async (document, bytes) => {
    if (failStores) throw Object.assign(new Error("down"), { status: 500 });
    kept.set(document, bytes);
  },
};

let server;
const open = [];
before(async () => {
  server = createCollabServer({
    api,
    port: 0,
    debounce: 20,
    stopOnSignals: false,
  });
  await server.listen();
});
after(async () => {
  open.forEach((one) => one.close());
  await server.destroy();
});

function join(name, token) {
  const document = new Y.Doc();
  const socket = new HocuspocusProviderWebsocket({
    url: `ws://127.0.0.1:${server.port}`,
  });
  const messages = [];
  const seen = { refused: false };
  const provider = new HocuspocusProvider({
    websocketProvider: socket,
    name,
    document,
    token,
    onStateless: ({ payload }) => messages.push(payload),
    onAuthenticationFailed: () => (seen.refused = true),
  });
  provider.attach();
  const client = {
    document,
    provider,
    messages,
    seen,
    text: document.getText("t"),
    close: () => {
      provider.destroy();
      socket.destroy();
    },
  };
  open.push(client);
  return client;
}
const joined = async (name, token) => {
  const client = join(name, token);
  await until(
    () => client.provider.isAuthenticated && client.provider.synced,
    `${token} joins`,
  );
  return client;
};

test("two people write one text, and it is kept", async () => {
  const [a, b] = await Promise.all([joined("d1", "eda"), joined("d1", "ali")]);
  a.text.insert(0, "Merhaba");
  await until(() => b.text.toString() === "Merhaba", "b sees a");
  a.text.insert(0, "A ");
  b.text.insert(b.text.length, " B");
  await until(
    () => [a, b].every((one) => one.text.toString() === "A Merhaba B"),
    "both texts merge",
  );
  a.close();
  b.close();
  await until(() => {
    const doc = new Y.Doc();
    if (kept.has("d1")) Y.applyUpdate(doc, kept.get("d1"));
    return doc.getText("t").toString() === "A Merhaba B";
  }, "the text is kept");
  const c = await joined("d1", "can");
  assert.equal(c.text.toString(), "A Merhaba B");
});

test("who may not edit gets nothing", async () => {
  const a = await joined("d2", "eda");
  a.text.insert(0, "gizli");
  const stranger = join("d2", "stranger");
  await until(() => stranger.seen.refused, "the stranger is refused");
  stranger.text.insert(0, "x");
  await new Promise((resolve) => setTimeout(resolve, 100));
  assert.equal(stranger.text.toString(), "x");
  assert.equal(a.text.toString(), "gizli");
});

test("who loses access is thrown out and stays out", async () => {
  const [a, b] = await Promise.all([joined("d3", "eda"), joined("d3", "veli")]);
  revoked.add("veli");
  await server.recheck();
  await until(
    () => !b.provider.isAuthenticated || b.seen.refused,
    "veli is out",
  );
  a.text.insert(0, "sonra");
  await new Promise((resolve) => setTimeout(resolve, 100));
  assert.equal(b.text.toString(), "");
  assert.ok(a.provider.isAuthenticated);

  // The connection stays, so the page can ask again on it.
  await b.provider.authenticate();
  await until(() => b.seen.refused, "veli is told");
  revoked.delete("veli");
  await b.provider.authenticate();
  await until(() => b.text.toString() === "sonra", "veli is back");
});

test("one at a time writes the first text", async () => {
  const [a, b] = await Promise.all([joined("d4", "eda"), joined("d4", "ali")]);
  a.provider.sendStateless("seed:ask");
  await until(() => a.messages.includes("seed:go"), "a gets the turn");
  b.provider.sendStateless("seed:ask");
  b.provider.sendStateless("seed:done"); // not theirs to end
  a.text.insert(0, "ilk");
  await new Promise((resolve) => setTimeout(resolve, 50));
  assert.deepEqual(b.messages, []);
  a.provider.sendStateless("seed:done");
  await until(() => b.messages.includes("seed:free"), "b hears of it");
  assert.equal(b.text.toString(), "ilk");
  assert.ok(kept.has("d4"));
});

test("the turn is free again when its holder leaves", async () => {
  const [a, b] = await Promise.all([joined("d5", "eda"), joined("d5", "ali")]);
  a.provider.sendStateless("seed:ask");
  await until(() => a.messages.includes("seed:go"), "a gets the turn");
  a.close();
  await until(() => b.messages.includes("seed:free"), "the turn is free");
  b.provider.sendStateless("seed:ask");
  await until(() => b.messages.includes("seed:go"), "b gets the turn");
});

test("names come from the api", async () => {
  const [a, b] = await Promise.all([joined("d6", "eda"), joined("d6", "ali")]);
  a.provider.setAwarenessField("name", "Genel Müdür");
  const names = () =>
    [...b.provider.awareness.getStates().values()].map((one) => one.name);
  await until(() => names().includes("eda T"), "the real name shows");
  assert.ok(!names().includes("Genel Müdür"));
});

test("a text that could not be kept is not lost", async () => {
  failStores = true;
  const error = console.error;
  console.error = () => {};
  const a = await joined("d7", "eda");
  a.text.insert(0, "önemli");
  await new Promise((resolve) => setTimeout(resolve, 100));
  a.close();
  await new Promise((resolve) => setTimeout(resolve, 100));
  failStores = false;
  console.error = error;
  const b = await joined("d7", "ali");
  assert.equal(b.text.toString(), "önemli");
  b.close();
  await new Promise((resolve) => setTimeout(resolve, 50));
  server.retry();
  await until(() => kept.has("d7"), "it is kept once the api is back");
});

test("health", async () => {
  const get = (path) => fetch(`http://127.0.0.1:${server.port}${path}`);
  assert.equal((await get("/health")).status, 200);
  assert.equal((await get("/")).status, 404);
});

test("the api client signs in and passes bytes", async () => {
  const calls = [];
  const client = draftsApi({
    url: "http://api/v1",
    secret: "s",
    fetch: async (url, init) => {
      calls.push([init.method ?? "GET", url, init.headers["X-Collab-Key"]]);
      if (url.endsWith("authorize"))
        return Response.json({ data: { uuid: "u" } });
      if (url.includes("none")) return new Response(null, { status: 204 });
      if (url.includes("bad")) return new Response("", { status: 403 });
      return new Response(new Uint8Array([0, 255]));
    },
  });
  assert.deepEqual(await client.authorize("d", "t"), { uuid: "u" });
  assert.deepEqual(await client.load("a:b"), new Uint8Array([0, 255]));
  assert.equal(await client.load("none"), null);
  await assert.rejects(client.load("bad"), { status: 403 });
  assert.deepEqual(calls[0], [
    "POST",
    "http://api/v1/internal/work/drafts/authorize",
    "s",
  ]);
  assert.match(calls[1][1], /state\?document=a%3Ab$/);
});

// Carries live editing of texts between people (TMS-37): Hocuspocus over Yjs.
// It knows nothing about tasks or rights. The Go API says who may join and
// keeps the documents; see docs/work/gorevler.md, "Ortak düzenleme".
//
// Runs as one instance: people on two of them would not see each other.
import { Server } from "@hocuspocus/server";
import { applyUpdate, encodeStateAsUpdate } from "yjs";

const SEED_TIMEOUT = 15_000;
const MAX_MESSAGE = 5 * 1024 * 1024;

/** Talks to the /v1/internal/work/drafts routes. */
export function draftsApi({ url, secret, fetch = globalThis.fetch }) {
  const call = async (path, init = {}) => {
    const response = await fetch(`${url}/internal/work/drafts/${path}`, {
      ...init,
      headers: { ...init.headers, "X-Collab-Key": secret },
      signal: AbortSignal.timeout(10_000),
    });
    if (!response.ok) {
      const error = new Error(`drafts api: ${response.status}`);
      error.status = response.status;
      throw error;
    }
    return response;
  };
  const post = async (path, body) =>
    (
      await (
        await call(path, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        })
      ).json()
    ).data;
  const state = (document) => `state?document=${encodeURIComponent(document)}`;
  return {
    authorize: (document, token) => post("authorize", { document, token }),
    stillAllowed: async (document, people) =>
      (await post("still-allowed", { document, people })).people,
    load: async (document) => {
      const response = await call(state(document));
      return response.status === 204
        ? null
        : new Uint8Array(await response.arrayBuffer());
    },
    store: (document, bytes) =>
      call(state(document), {
        method: "PUT",
        headers: { "Content-Type": "application/octet-stream" },
        body: bytes,
      }),
  };
}

export function createCollabServer({
  api,
  port,
  recheckEvery = 30_000,
  ...options
}) {
  // The first text of a document comes from a browser, since only the editor
  // reads Markdown. Two browsers doing it at once would double the text, so one
  // at a time gets the turn.
  /** @type {WeakMap<object, { connection: object, timer: NodeJS.Timeout }>} */
  const seeders = new WeakMap();
  const release = (document, connection) => {
    const seeder = seeders.get(document);
    if (!seeder || seeder.connection !== connection) return;
    clearTimeout(seeder.timer);
    seeders.delete(document);
    // What was written goes out before the news that the turn is free.
    document.flush();
    document.broadcastStateless("seed:free");
  };

  const store = async (document) => {
    try {
      await api.store(document.name, encodeStateAsUpdate(document));
    } catch (error) {
      // The task is gone or the text outgrew the limit: trying again would not
      // help. Anything else is thrown, which keeps the text in memory.
      if (error.status !== 404 && error.status !== 413) throw error;
      console.warn(`collab: draft not kept (${error.status})`);
      instance().closeConnections(document.name);
    }
  };

  const server = new Server({
    port,
    quiet: true,
    websocketOptions: { maxPayload: MAX_MESSAGE },
    ...options,

    async onAuthenticate({ documentName, token }) {
      return { person: await api.authorize(documentName, token) };
    },
    async onLoadDocument({ document, documentName }) {
      const state = await api.load(documentName);
      if (state) applyUpdate(document, state);
    },
    async onStoreDocument({ document }) {
      await store(document);
    },
    // Hocuspocus forgets a document when the last person leaves, even if it
    // could not be kept. It stays until retryFailedStores has done it.
    async beforeUnloadDocument({ instance: hocuspocus, documentName }) {
      if (
        hocuspocus.failedStores.has(documentName) &&
        !hocuspocus.isShuttingDown
      ) {
        throw null;
      }
    },
    // Names come from the API, not from the browser.
    async beforeHandleAwareness({ states, context }) {
      for (const state of states.values()) {
        if (state && context?.person) state.name = context.person.name;
      }
    },
    async onStateless({ connection, document, payload }) {
      if (payload === "seed:ask") {
        if (seeders.has(document)) return; // "seed:free" follows
        const timer = setTimeout(
          () => release(document, connection),
          SEED_TIMEOUT,
        );
        seeders.set(document, { connection, timer });
        connection.sendStateless("seed:go");
      } else if (payload === "seed:done") {
        if (seeders.get(document)?.connection !== connection) return;
        // Kept before anybody else goes on: a lost first text would be written
        // a second time, next to the copies in the open browsers.
        await store(document).catch((error) =>
          console.error("collab: first store failed", error),
        );
        release(document, connection);
      }
    },
    async onDisconnect({ document }) {
      const seeder = seeders.get(document);
      if (seeder && !document.hasConnection(seeder.connection)) {
        release(document, seeder.connection);
      }
    },
    async onRequest({ request, response }) {
      const found = request.url === "/health";
      response.writeHead(found ? 200 : 404, { "Content-Type": "text/plain" });
      response.end(found ? "ok" : "not found");
      throw null; // answered
    },
  });
  const instance = () => server.hocuspocus;

  // Rights can end while somebody is writing. An API that does not answer
  // throws nobody out.
  const recheck = async () => {
    for (const document of instance().documents.values()) {
      const connections = document.getConnections();
      const uuids = [
        ...new Set(connections.map((one) => one.context.person.uuid)),
      ];
      if (!uuids.length) continue;
      try {
        const allowed = new Set(await api.stillAllowed(document.name, uuids));
        for (const connection of connections) {
          if (!allowed.has(connection.context.person.uuid)) {
            connection.close({ code: 4403, reason: "Forbidden" });
          }
        }
      } catch (error) {
        console.error("collab: recheck failed", error);
      }
    }
  };
  let running = false;
  const timer = setInterval(async () => {
    if (running) return;
    running = true;
    await recheck();
    instance().retryFailedStores();
    running = false;
  }, recheckEvery);
  timer.unref();

  return {
    listen: () => server.listen(),
    recheck,
    retry: () => instance().retryFailedStores(),
    get port() {
      return server.address.port;
    },
    destroy: () => {
      clearInterval(timer);
      return server.destroy();
    },
  };
}

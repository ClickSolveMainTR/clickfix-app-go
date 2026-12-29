import {
  HocuspocusProvider,
  HocuspocusProviderWebsocket,
} from "@hocuspocus/provider";
import type { Provider } from "@lexical/yjs";
import * as Y from "yjs";

import type { LiveState } from "@/features/work/lib/live-draft-state";

type Session = { url: string; document: string; token: string };

const RETRY = 5_000;

/**
 * The draft several people write together (TMS-37). It lives in the collab
 * service and is saved to the task only when somebody presses save.
 */
export class LiveDraft {
  readonly doc = new Y.Doc();
  /** Uuid to name of everybody somebody has mentioned. */
  readonly people = this.doc.getMap<string>("people");
  /** What the editor talks to. */
  readonly lexical: Provider;

  private readonly meta = this.doc.getMap<string | number | null>("meta");
  private readonly socket: HocuspocusProviderWebsocket;
  private readonly provider: HocuspocusProvider;
  private readonly listeners = new Set<() => void>();
  private readonly turns = new Set<(turn: "go" | "free") => void>();
  private retry: ReturnType<typeof setTimeout> | undefined;
  private started = false;
  private destroyed = false;
  private online = false;
  private denied = false;
  private state: LiveState;

  constructor(
    session: Session,
    /** A token lives for a minute: each connection takes a new one. */
    renew: () => Promise<string>,
    isDenied: (error: unknown) => boolean,
  ) {
    let first: string | null = session.token;
    this.socket = new HocuspocusProviderWebsocket({
      url: session.url,
      autoConnect: false,
    });
    this.provider = new HocuspocusProvider({
      websocketProvider: this.socket,
      name: session.document,
      document: this.doc,
      token: async () => {
        const token = first;
        first = null;
        if (token) return token;
        try {
          return await renew();
        } catch (error) {
          this.denied = isDenied(error);
          throw error;
        }
      },
      onSynced: () => this.setOnline(true),
      // Also when the service closes only this document: the connection stays
      // then, and nobody else would ask again whether the person may edit.
      onClose: () => this.askAgain(1_000),
      onAuthenticationFailed: () => this.askAgain(RETRY),
      onAwarenessChange: () => this.changed(),
      onStateless: ({ payload }) => {
        const turn =
          payload === "seed:go"
            ? "go"
            : payload === "seed:free"
              ? "free"
              : null;
        if (turn) this.turns.forEach((listener) => listener(turn));
      },
    });
    this.provider.attach();
    this.state = this.read();
    this.meta.observe(() => this.changed());

    const { provider, socket } = this;
    this.lexical = {
      awareness: provider.awareness as unknown as Provider["awareness"],
      // The editor disconnects and connects again while it sets itself up. The
      // socket takes the second call for "still connected" and stays closed, so
      // it opens once and closes in destroy().
      connect: () => {
        if (this.started || this.destroyed) return;
        this.started = true;
        void socket.connect();
      },
      disconnect: () => {},
      // The editor has nothing to do on these events: the text is written by
      // LiveDraftPlugin.
      on: () => {},
      off: () => {},
    };
  }

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  };
  readonly snapshot = () => this.state;

  /** Hears when it is this page's turn to write the text, or anybody's. */
  onTurn(listener: (turn: "go" | "free") => void) {
    this.turns.add(listener);
    return () => void this.turns.delete(listener);
  }
  askTurn = () => this.provider.sendStateless("seed:ask");
  endTurn = () => this.provider.sendStateless("seed:done");

  /** Notes which saved text the draft belongs to from now on. */
  settle(base: string, version: number, written: string | null) {
    this.doc.transact(() => {
      this.meta.set("base", base);
      this.meta.set("version", version);
      this.meta.set("written", written);
    });
  }

  destroy() {
    if (this.destroyed) return;
    this.destroyed = true;
    clearTimeout(this.retry);
    this.listeners.clear();
    this.turns.clear();
    this.provider.destroy();
    this.socket.destroy();
    this.doc.destroy();
  }

  /** Does nothing where the connection itself is gone: it comes back alone. */
  private askAgain(delay: number) {
    this.setOnline(false);
    clearTimeout(this.retry);
    if (this.denied || this.destroyed) return;
    this.retry = setTimeout(() => void this.provider.authenticate(), delay);
  }

  private setOnline(online: boolean) {
    this.online = online;
    this.changed();
  }

  private changed() {
    this.state = this.read();
    this.listeners.forEach((listener) => listener());
  }

  private read(): LiveState {
    const base = this.meta.get("base");
    const written = this.meta.get("written");
    const others = new Set<string>();
    this.provider.awareness?.getStates().forEach((state, client) => {
      const name: unknown = state.name;
      if (client !== this.doc.clientID && typeof name === "string" && name) {
        others.add(name);
      }
    });
    return {
      ready: typeof base === "string" && !this.denied,
      online: this.online,
      denied: this.denied,
      others: [...others].sort((a, b) => a.localeCompare(b)),
      base: typeof base === "string" ? base : null,
      version: Number(this.meta.get("version") ?? 0),
      written: typeof written === "string" ? written : null,
    };
  }
}

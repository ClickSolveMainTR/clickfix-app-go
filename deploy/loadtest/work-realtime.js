// Live connections (TMS-89): VUS people keep a Centrifugo socket open while a
// few writers post chat messages and move tasks. work-socket.js runs it with
// idle readers, work-mixed.js with readers who also browse and search.
//
// The delivery time is measured by the writer, from just before its write until
// the event arrives on its own socket. Each writer has a project to itself, so
// the event cannot come from somebody else.
import http from "k6/http";
import { check, fail } from "k6";
import exec from "k6/execution";
import { Counter, Rate, Trend } from "k6/metrics";
import { WebSocket } from "k6/websockets";
import { API, headers, loginAs, ok, pick } from "./lib.js";
import { browse, email, get, search, signIn, USERS } from "./work-lib.js";

const VUS = Number(__ENV.VUS || 5);
const WRITERS = Math.min(Number(__ENV.WRITERS || 20), 20);
const ORIGIN = __ENV.WS_ORIGIN || "http://loadtest.local";

const delivery = new Trend("ws_delivery", true);
const delivered = new Rate("ws_delivered");
const connected = new Counter("ws_connected");
const socketErrors = new Counter("ws_errors");

function seconds(value) {
  const m = /^(\d+)(s|m)$/.exec(value);
  if (!m) fail(`duration ${value}: use whole seconds or minutes, such as 90s or 5m`);
  return Number(m[1]) * (m[2] === "m" ? 60 : 1);
}

const RAMP = seconds(__ENV.RAMP || "1m");
const DURATION = seconds(__ENV.DURATION || "3m");

export function realtimeOptions(thresholds = {}) {
  return {
    scenarios: {
      // One long session per person, joining evenly over RAMP.
      readers: { executor: "per-vu-iterations", vus: VUS, iterations: 1, maxDuration: `${RAMP + DURATION + 60}s`, exec: "reader" },
      writers: { executor: "per-vu-iterations", vus: WRITERS, iterations: 1, startTime: `${RAMP}s`, maxDuration: `${DURATION + 60}s`, exec: "writer" },
    },
    thresholds: Object.assign(
      {
        http_req_failed: ["rate<0.01"],
        checks: ["rate>0.99"],
        ws_delivery: ["p(95)<1000"],
        ws_delivered: ["rate>0.99"],
        ws_connected: [`count>=${VUS + WRITERS}`],
      },
      thresholds,
    ),
    userAgent: "clickfix-loadtest/1.0 (k6)",
  };
}

export function setup() {
  // Organization staff without settings access cannot read the organization.
  const admin = loginAs(__ENV.ADMIN_EMAIL || "elif.kara@anadolu-yazilim.example.com");
  const res = http.get(`${API}/tenant/organization`, { headers: headers(admin), tags: { name: "tenant.organization" } });
  if (res.status !== 200) fail(`organization: ${res.status}`);
  return { org: res.json("data.uuid"), endAt: Date.now() + (RAMP + DURATION) * 1000 };
}

function token(auth, path, body, name) {
  const res = http.post(`${API}/realtime/${path}`, body ? JSON.stringify(body) : null, { headers: headers(auth), tags: { name, kind: "token" } });
  if (!ok(res, name)) return null;
  return res.json("data");
}

// open connects and subscribes to the channels, then calls ready. Publications
// go to onEvent; the server's empty ping is answered so it keeps the socket.
function open(me, channels, ready, onEvent) {
  const conn = token(me.auth, "connection-token", null, "realtime.connection");
  if (!conn) return null;
  const subscriptions = channels.map((channel) => ({ channel, sub: token(me.auth, "subscription-token", { channel }, "realtime.subscription") }));
  const ws = new WebSocket(__ENV.WS_URL || conn.ws_url, null, { headers: { Origin: ORIGIN } });
  let pending = subscriptions.length;

  ws.onopen = () => ws.send(JSON.stringify({ id: 1, connect: { token: conn.token } }));
  ws.onerror = () => socketErrors.add(1);
  ws.onmessage = (event) => {
    for (const line of event.data.split("\n")) {
      if (!line) continue;
      const msg = JSON.parse(line);
      if (Object.keys(msg).length === 0) {
        ws.send("{}");
      } else if (msg.error) {
        socketErrors.add(1);
      } else if (msg.connect) {
        connected.add(1);
        subscriptions.forEach((s, i) => ws.send(JSON.stringify({ id: i + 2, subscribe: { channel: s.channel, token: s.sub && s.sub.token } })));
      } else if (msg.subscribe) {
        if (--pending === 0) ready(ws);
      } else if (msg.push && msg.push.pub) {
        onEvent(msg.push.channel, msg.push.pub.data);
      }
    }
  };
  return ws;
}

export function reader(data, { active = false } = {}) {
  // Spread the logins and connections over the ramp.
  const delay = (exec.scenario.iterationInTest / VUS) * RAMP * 1000;
  setTimeout(() => {
    const me = signIn(((exec.vu.idInTest - 1) % USERS) + 1);
    const user = get(me.auth, "/auth/me", "auth.me").json("data");
    const channels = [
      `user:${user.uuid || user.user.uuid}`,
      `org:${data.org}`,
      `work:${data.org}:project:${me.project}`,
      `work:${data.org}:channel:${me.channel}`,
    ];
    const timers = [];
    const ws = open(
      me,
      channels,
      () => {
        timers.push(
          setInterval(() => {
            const res = http.post(`${API}/tenant/presence/heartbeat`, null, { headers: headers(me.auth), tags: { name: "presence.heartbeat" } });
            ok(res, "presence.heartbeat");
          }, 30000),
        );
        if (!active) return;
        // Every 10 to 30 seconds the person opens something.
        const act = () => {
          if (Math.random() < 0.15) search(me);
          else browse(me);
          timers.push(setTimeout(act, 10000 + Math.random() * 20000));
        };
        timers.push(setTimeout(act, Math.random() * 20000));
      },
      () => {},
    );
    if (!ws) return;
    ws.onclose = () => timers.forEach((t) => clearTimeout(t));
    setTimeout(() => ws.close(), Math.max(data.endAt - Date.now(), 1000));
  }, delay);
}

export function writer(data) {
  const n = exec.scenario.iterationInTest + 1;
  // work-seed.sql puts user 19 + n on project LTn.
  const me = signIn(19 + n, `LT${n}`);
  const task = pick(get(me.auth, `/work/projects/${me.project}/tasks?limit=20`, "work.tasks").json("data.items")).uuid;
  const statuses = get(me.auth, `/work/projects/${me.project}/config`, "work.config").json("data.statuses.items");
  const channelName = `work:${data.org}:channel:${me.channel}`;
  const projectName = `work:${data.org}:project:${me.project}`;

  let waiting = null;
  const settle = (ms) => {
    delivered.add(ms !== null);
    if (ms !== null) delivery.add(ms, { write: waiting.kind });
    clearTimeout(waiting.timer);
    waiting = null;
  };
  // expect starts the clock before the write: the event may be on its way
  // before the response is.
  const expect = (channel, kind) => {
    if (waiting) settle(null);
    waiting = { channel, kind, since: Date.now() };
    waiting.timer = setTimeout(() => settle(null), 10000);
  };

  let turn = 0;
  const write = () => {
    turn++;
    if (turn % 3 !== 0) {
      expect(channelName, "message");
      const res = http.post(`${API}/tenant/work/channels/${me.channel}/messages`, JSON.stringify({ body: `Yük testi canlı mesajı ${turn}`, client_id: uuid() }), {
        headers: headers(me.auth),
        tags: { name: "work.message.post", kind: "write" },
      });
      check(res, { "work.message.post 201": (r) => r.status === 201 });
    } else {
      const current = get(me.auth, `/work/tasks/${task}`, "work.task").json("data");
      const next = statuses.find((s) => s.uuid !== current.status.uuid);
      expect(projectName, "task");
      const res = http.patch(`${API}/work/tasks/${task}`, JSON.stringify({ version: current.version, status_uuid: next.uuid }), {
        headers: headers(me.auth),
        tags: { name: "work.task.patch", kind: "write" },
      });
      ok(res, "work.task.patch");
    }
  };

  let interval;
  const ws = open(
    me,
    [channelName, projectName],
    () => {
      interval = setInterval(write, Number(__ENV.WRITE_EVERY_MS || 5000));
    },
    (channel) => {
      if (waiting && waiting.channel === channel) settle(Date.now() - waiting.since);
    },
  );
  if (!ws) return;
  ws.onclose = () => clearInterval(interval);
  setTimeout(
    () => {
      clearInterval(interval);
      if (waiting) clearTimeout(waiting.timer);
      ws.close();
    },
    Math.max(data.endAt - Date.now(), 1000),
  );
}

function uuid() {
  return "xxxxxxxx-xxxx-4xxx-8xxx-xxxxxxxxxxxx".replace(/x/g, () => Math.floor(Math.random() * 16).toString(16));
}

// Shared parts of the work management load tests (TMS-89). The accounts and
// data come from work-seed.sql; see README.md.
import http from "k6/http";
import { fail, sleep } from "k6";
import exec from "k6/execution";
import { API, headers, loginAs, ok, pick } from "./lib.js";

export const USERS = Number(__ENV.USERS || 500);

export const LIST_THRESHOLDS = { "http_req_duration{kind:list}": ["p(95)<500"] };
export const SEARCH_THRESHOLDS = { "http_req_duration{kind:search}": ["p(95)<400"] };

// Words that occur in the seeded titles and messages.
const WORDS = ["rapor", "fatura", "giriş", "bildirim", "arama", "mobil", "sürüm", "düzeltmesi"];

export function email(n) {
  return `load${String(n).padStart(3, "0")}@loadtest.example.com`;
}

export function get(auth, path, name, kind = "list") {
  const res = http.get(`${API}${path}`, { headers: headers(auth), tags: { name, kind } });
  ok(res, name);
  return res;
}

// signIn logs user n in and finds what that user works on. The project is one
// of the three work-seed.sql made the user a member of, unless key names one.
export function signIn(n, key) {
  const auth = loginAs(email(n));
  const wanted = key || `LT${(n % 20) + 1}`;
  const projects = get(auth, "/work/projects?limit=100", "work.projects").json("data.items") || [];
  const project = projects.find((p) => p.key === wanted);
  if (!project) fail(`user ${n} does not see project ${wanted}; was work-seed.sql run?`);
  const channels = get(auth, "/tenant/work/channels?limit=100", "work.channels").json("data.items") || [];
  const channel = channels.find((c) => c.scope === "project" && c.scope_uuid === project.uuid);
  if (!channel) fail(`user ${n} has no channel for project ${wanted}`);
  return { auth, user: n, project: project.uuid, channel: channel.uuid };
}

// vuUser gives every virtual user its own account.
export function vuUser() {
  return ((exec.vu.idInTest - 1) % USERS) + 1;
}

function tasks(me) {
  const offset = Math.floor(Math.random() * 10) * 20;
  return get(me.auth, `/work/projects/${me.project}/tasks?limit=20&offset=${offset}`, "work.tasks").json("data.items") || [];
}

// browse is one thing a person opens: mostly task lists and tasks.
export function browse(me) {
  const roll = Math.random();
  if (roll < 0.45) {
    const items = tasks(me);
    if (items.length) {
      const task = pick(items).uuid;
      get(me.auth, `/work/tasks/${task}`, "work.task");
      get(me.auth, `/work/tasks/${task}/comments`, "work.comments");
    }
  } else if (roll < 0.65) {
    get(me.auth, `/tenant/work/channels/${me.channel}/messages?limit=50`, "work.messages");
  } else if (roll < 0.8) {
    get(me.auth, "/work/projects?limit=20", "work.projects");
  } else if (roll < 0.9) {
    get(me.auth, `/work/projects/${me.project}/requests?limit=20`, "work.requests");
  } else {
    get(me.auth, "/work/dispatched-tasks?limit=20", "work.dispatched");
  }
}

export function search(me) {
  get(me.auth, `/tenant/search?q=${encodeURIComponent(pick(WORDS))}&limit=20`, "work.search", "search");
}

// think waits like a person between two clicks.
export function think(min = 3, max = 10) {
  sleep(min + Math.random() * (max - min));
}

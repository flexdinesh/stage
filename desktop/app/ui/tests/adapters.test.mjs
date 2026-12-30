import assert from "node:assert/strict";
import { test } from "node:test";
import { desktopAppIdentity } from "../src/platform/appIdentity.ts";
import { desktopHost } from "../src/platform/host.ts";
import { desktopLinks } from "../src/platform/links.ts";
import { INITIAL_STATE } from "../src/platform/native.ts";
import { desktopNotifications, toPushState } from "../src/platform/notifications.ts";
import { desktopStorage } from "../src/platform/storage.ts";
import { desktopTransport } from "../src/platform/transport.ts";

function fakeNative(over = {}) {
  const stateListeners = new Set();
  const navListeners = new Set();
  const calls = [];
  const native = {
    state: () => Promise.resolve({ ...INITIAL_STATE, phase: "ready", epoch: 1 }),
    onState: (l) => (stateListeners.add(l), () => stateListeners.delete(l)),
    onNavigate: (l) => (navListeners.add(l), () => navListeners.delete(l)),
    takeNavigation: () => Promise.resolve(""),
    retry: async () => void calls.push("retry"),
    startServer: async () => void calls.push("start"),
    restartServer: async () => void calls.push("restart"),
    diagnostics: async () => "report",
    copyText: async (t) => void calls.push(["copy", t]),
    openExternal: async (u) => void calls.push(["external", u]),
    openApp: async (u) => void calls.push(["app", u]),
    backgroundAtLogin: async () => true,
    setBackgroundAtLogin: async (on) => void calls.push(["background", on]),
    appAtLogin: async () => false,
    setAppAtLogin: async (on) => void calls.push(["app-login", on]),
    ...over,
  };
  return { native, calls, emit: (s) => stateListeners.forEach((l) => l(s)), navigate: (p) => navListeners.forEach((l) => l(p)) };
}

const tick = () => new Promise((r) => setTimeout(r, 0));

test("desktop preferences isolate saved targets and shared accounts", () => {
  const data = new Map();
  const backing = { getItem: (k) => data.get(k) ?? null, setItem: (k, v) => data.set(k, v), removeItem: (k) => data.delete(k) };
  let state = INITIAL_STATE;
  const storage = desktopStorage(() => state, () => backing);
  storage.set("stage-theme", "dark");
  storage.set("project", "7");
  const remote = { id: "s-studio", name: "Studio", kind: "remote", url: "https://studio.example" };
  state = { ...state, target: remote };
  assert.equal(storage.get("project"), null);
  storage.set("project", "7");
  state = { ...state, server: { sharedAccess: true }, accountEpoch: 1 };
  assert.equal(storage.get("project"), null);
  storage.set("project", "7");
  assert.equal(storage.get("project"), "7");
  state = { ...state, accountEpoch: 2 };
  assert.equal(storage.get("project"), null);
  assert.equal(storage.get("stage-theme"), "dark");
  // The startup script reads these before any server is known.
  storage.set("stage-boot", "app");
  storage.set("stage-sidebar-width", "300");
  assert.equal(backing.getItem("stage-boot"), "app");
  assert.equal(backing.getItem("stage-sidebar-width"), "300");
  state = INITIAL_STATE;
  assert.equal(storage.get("project"), "7");
});

test("attachment URLs change on an address edit and an account change", () => {
  let state = INITIAL_STATE;
  const transport = desktopTransport(undefined, () => state);
  const path = "/attachments/7";
  assert.equal(transport.assetUrl(path), "/api/attachments/7?stage-target=local%7C%7C0%7C0");
  state = { ...state, target: { id: "s-studio", kind: "remote", name: "Studio", url: "https://one.example" } };
  const original = transport.assetUrl(path);
  state = { ...state, target: { ...state.target, url: "https://two.example" } };
  const edited = transport.assetUrl(path);
  assert.notEqual(original, edited);
  state = { ...state, accountEpoch: 1 };
  assert.notEqual(edited, transport.assetUrl(path));
});

test("host: starts in starting, takes the snapshot, then follows events", async () => {
  const f = fakeNative();
  const host = desktopHost(f.native);
  assert.equal(host.connection.current().phase, "starting");
  const seen = [];
  host.connection.subscribe((s) => seen.push(s.phase));
  await tick();
  assert.equal(host.connection.current().phase, "ready");
  const next = { ...INITIAL_STATE, phase: "reconnecting", epoch: 1 };
  f.emit(next);
  assert.equal(host.connection.current(), next);
  assert.deepEqual(seen, ["ready", "reconnecting"]);
});

test("host: an event before the snapshot wins over the stale snapshot", async () => {
  let resolve;
  const f = fakeNative({ state: () => new Promise((r) => (resolve = r)) });
  const host = desktopHost(f.native);
  f.emit({ ...INITIAL_STATE, phase: "failed" });
  resolve({ ...INITIAL_STATE, phase: "starting" });
  await tick();
  assert.equal(host.connection.current().phase, "failed");
});

test("host: launch deep link and later navigations reach the app", async () => {
  const f = fakeNative({ takeNavigation: () => Promise.resolve("/tasks/12") });
  const host = desktopHost(f.native);
  const paths = [];
  const off = host.onNavigate((p) => paths.push(p));
  await tick();
  f.navigate("/sessions/t-1");
  off();
  f.navigate("/");
  assert.deepEqual(paths, ["/tasks/12", "/sessions/t-1"]);
});

test("host: actions and both login startup settings go to the shell", async () => {
  const f = fakeNative();
  const host = desktopHost(f.native);
  await host.connection.retry();
  await host.connection.startServer();
  await host.connection.restartServer();
  await host.backgroundAtLogin.set(false);
  await host.openAppAtLogin.set(true);
  assert.equal(await host.backgroundAtLogin.get(), true);
  assert.equal(await host.openAppAtLogin.get(), false);
  assert.equal(await host.connection.diagnostics(), "report");
  assert.deepEqual(f.calls, ["retry", "start", "restart", ["background", false], ["app-login", true]]);
});

function fakeServers() {
  const calls = [];
  const listeners = new Set();
  const local = { id: "local", name: "This machine", kind: "local", url: "", active: true, needsInput: 1 };
  const native = {
    servers: async () => [local],
    addServer: async (input) => (calls.push(["add", input]), { id: "s-1", ...input, kind: "remote", active: false, needsInput: null }),
    updateServer: async (id, input) => (calls.push(["update", id, input]), { id, ...input, kind: "remote", active: false, needsInput: null }),
    removeServer: async (id) => void calls.push(["remove", id]),
    switchServer: async (id) => void calls.push(["switch", id]),
    testServer: async (url) => (calls.push(["test", url]), { reachable: false, apiVersion: 0, identity: "", version: "", error: "refused", hint: "h", command: "" }),
    onServers: (l) => (listeners.add(l), () => listeners.delete(l)),
  };
  return { native, calls, emit: (list) => listeners.forEach((l) => l(list)), listeners };
}

test("host: no servers service without the shell's server calls", () => {
  assert.equal(desktopHost(fakeNative().native).servers, undefined);
});

test("host: servers go to the shell; subscribe follows servers:changed until unsubscribed", async () => {
  const s = fakeServers();
  const { servers } = desktopHost(fakeNative().native, s.native);
  assert.ok(servers);
  assert.deepEqual((await servers.list()).map((e) => e.id), ["local"]);
  const input = { name: "Box", url: "http://10.0.0.2:7380" };
  assert.equal((await servers.add(input)).id, "s-1");
  assert.equal((await servers.update("s-1", { ...input, name: "Big box" })).name, "Big box");
  await servers.switch("s-1");
  await servers.remove("s-1");
  assert.equal((await servers.test("http://x")).error, "refused");
  assert.deepEqual(s.calls, [
    ["add", input],
    ["update", "s-1", { ...input, name: "Big box" }],
    ["switch", "s-1"],
    ["remove", "s-1"],
    ["test", "http://x"],
  ]);
  const own = s.listeners.size;
  const seen = [];
  const off = servers.subscribe((list) => seen.push(list.length));
  s.emit([1, 2]);
  off();
  s.emit([1]);
  assert.deepEqual(seen, [2]);
  assert.equal(s.listeners.size, own);
});

test("host: the initial state targets this machine, before any ready", () => {
  const host = desktopHost(fakeNative({ state: () => new Promise(() => {}) }).native);
  const s = host.connection.current();
  assert.deepEqual(s.target, { id: "local", name: "This machine", kind: "local", url: "" });
  assert.equal(s.serverEpoch, 0);
  assert.equal("worker" in s, false);
  assert.equal("worker" in host, false);
});

test("links: public URL when the server has one, else the app's deep link, never mygo://", () => {
  const f = fakeNative();
  const server = { version: "1", apiVersion: 1, identity: "stage", publicUrl: null, socket: "/s", managed: true, pid: 1 };
  let state = { ...INITIAL_STATE, app: { ...INITIAL_STATE.app, identity: "stage-dev" }, server };
  const links = desktopLinks(f.native, () => state);
  assert.equal(links.stageLink("/tasks/12"), "stage-dev://tasks/12");
  assert.equal(links.stageLink("/sessions/a%3Ab"), "stage-dev://sessions/a%3Ab");
  state = { ...state, server: { ...server, publicUrl: "https://stage.example.ts.net/" } };
  assert.equal(links.stageLink("/tasks/12"), "https://stage.example.ts.net/tasks/12");
  state = { ...INITIAL_STATE };
  assert.equal(links.stageLink("/tasks/3"), "stage://tasks/3");
});

test("links: opens go through the shell", async () => {
  const f = fakeNative();
  const links = desktopLinks(f.native, () => INITIAL_STATE);
  links.openExternal("https://github.com/o/r/pull/1");
  links.openApp("t3code://threads/e/t");
  await tick();
  assert.deepEqual(f.calls, [["external", "https://github.com/o/r/pull/1"], ["app", "t3code://threads/e/t"]]);
});

function fakeNotifications(over = {}) {
  const calls = [];
  const delivered = new Set();
  const native = {
    notificationState: async () => "on",
    enableNotifications: async () => void calls.push("enable"),
    disableNotifications: async () => void calls.push("disable"),
    testNotification: async () => void calls.push("test"),
    closeNotifications: async (tag) => void calls.push(["close", tag]),
    syncNotifications: async () => void calls.push("sync"),
    openNotificationSettings: async () => false,
    onNotificationDelivered: (l) => (delivered.add(l), () => delivered.delete(l)),
    ...over,
  };
  return { native, calls, deliver: () => delivered.forEach((l) => l()), listeners: delivered };
}

test("notifications: native channel, state names map, unknown reads as unsupported", async () => {
  for (const [name, want] of [["on", "on"], ["off", "off"], ["blocked", "blocked"], ["unsupported", "unsupported"], ["weird", "unsupported"]]) {
    const n = desktopNotifications(fakeNotifications({ notificationState: async () => name }).native);
    assert.equal(n.channel, "native");
    assert.equal(await n.state(), want);
  }
  assert.equal(toPushState(""), "unsupported");
});

test("notifications: controls reach the shell; closeShown() closes all with an empty tag", async () => {
  const f = fakeNotifications();
  const n = desktopNotifications(f.native);
  await n.enable();
  await n.test();
  await n.disable();
  await n.closeShown("task-12");
  await n.closeShown();
  await n.syncShown();
  assert.deepEqual(f.calls, ["enable", "test", "disable", ["close", "task-12"], ["close", ""], "sync"]);
  assert.equal(n.openSystemSettings === undefined ? null : await n.openSystemSettings(), false);
});

const fail = async () => {
  throw new Error("down");
};

test("notifications: closeShown and syncShown never reject; enable errors surface", async () => {
  const n = desktopNotifications(fakeNotifications({ closeNotifications: fail, syncNotifications: fail, enableNotifications: fail }).native);
  await n.closeShown("task-1");
  await n.syncShown();
  await assert.rejects(n.enable(), /down/);
});

test("notifications: onDelivered follows the shell's event until unsubscribed", () => {
  const f = fakeNotifications();
  const n = desktopNotifications(f.native);
  let count = 0;
  const off = n.onDelivered(() => count++);
  f.deliver();
  off();
  f.deliver();
  assert.equal(count, 1);
  assert.equal(f.listeners.size, 0);
});

test("the app is on the server's machine only while it shows this machine's server", () => {
  let state = INITIAL_STATE;
  const links = desktopLinks(fakeNative().native, () => state);
  assert.equal(links.onServerMachine(), true);
  state = { ...INITIAL_STATE, target: { id: "other", name: "Remote", kind: "remote", url: "https://stage.example" } };
  assert.equal(links.onServerMachine(), false);
});

test("app identity: set() reaches the shell and swallows its failure", async () => {
  const calls = [];
  const identity = desktopAppIdentity({ setAppIdentity: async (version, name) => void calls.push([version, name]) });
  identity.set({ iconVersion: "v1", name: "stage · studio" });
  assert.deepEqual(calls, [["v1", "stage · studio"]]);
  let rejected = false;
  desktopAppIdentity({
    setAppIdentity: () => {
      rejected = true;
      return Promise.reject(new Error("down"));
    },
  }).set({ iconVersion: "v2", name: "stage" });
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.equal(rejected, true);
});

test("transport: requests, streams and attachments carry the team view they were made in; none before a selection", async () => {
  const fetches = [];
  const sources = [];
  let state = INITIAL_STATE;
  let view = 0;
  const transport = desktopTransport({
    fetch: async (input, init) => (fetches.push({ input, init }), new Response("{}")),
    eventSource: (url) => (sources.push(url), { readyState: 0, addEventListener() {}, close() {} }),
  }, () => state, () => view);
  await transport.request("/tasks", { method: "GET", headers: { "Stage-Team-Id": "4" } });
  assert.equal(new Headers(fetches[0].init.headers).get("Stage-View"), null, "personal and pre-Teams requests are unchanged");
  transport.subscribe("/notifications/stream", { events: {} });
  assert.equal(sources[0], "/api/notifications/stream");

  state = { ...state, target: { id: "s-x", kind: "remote", name: "X", url: "https://x.example" }, accountEpoch: 2 };
  view = 7;
  await transport.request("/tasks", { method: "GET", headers: { "Stage-Team-Id": "4" } });
  const sent = new Headers(fetches[1].init.headers);
  assert.equal(sent.get("Stage-View"), "7");
  assert.equal(sent.get("Stage-Team-Id"), "4");
  transport.subscribe("/notifications/stream?teamId=4", { events: {} });
  assert.equal(sources[1], "/api/notifications/stream?teamId=4&stage-view=7");
  assert.equal(transport.assetUrl("/attachments/9"), "/api/attachments/9?stage-target=s-x%7Chttps%3A%2F%2Fx.example%7C2%7C7");
  view = 8;
  assert.equal(transport.assetUrl("/attachments/9"), "/api/attachments/9?stage-target=s-x%7Chttps%3A%2F%2Fx.example%7C2%7C8", "another view, another URL");
});

test("teams: hints and selections go to the shell for the expected view; the newest view generation wins", async () => {
  const { native, emit } = fakeNative();
  const calls = [];
  const teams = {
    teamHint: async (expect) => (calls.push(["hint", expect]), 0),
    selectTeam: async (selection) => (calls.push(["select", selection]), selection.team === 0 ? 11 : 10),
  };
  const host = desktopHost(native, undefined, teams);
  assert.equal(host.view(), 0);
  const x = { ...INITIAL_STATE, target: { id: "s-x", kind: "remote", name: "X", url: "https://x.example" }, accountEpoch: 2 };
  emit(x);
  const expect = { targetId: "s-x", targetUrl: "https://x.example", accountEpoch: 2 };
  assert.equal(await host.teams.hint(expect), null, "0 is no saved team");
  assert.equal(await host.teams.select({ ...expect, team: 4 }), 10);
  assert.equal(host.view(), 10);
  assert.equal(await host.teams.select({ ...expect, team: null }), 11);
  assert.deepEqual(calls, [["hint", expect], ["select", { ...expect, team: 4 }], ["select", { ...expect, team: 0 }]]);
  emit({ ...x, viewGeneration: 15 });
  assert.equal(host.view(), 15, "a view the host ended is newer than the page's own");
  emit({ ...x, target: { id: "s-y", kind: "remote", name: "Y", url: "https://y.example" }, viewGeneration: 0 });
  assert.equal(host.view(), 0, "another server's page starts without a view");
  emit({ ...x, accountEpoch: 3, viewGeneration: 0 });
  assert.equal(host.view(), 0, "another sign-in starts without a view");
  const refused = desktopHost(native, undefined, { teamHint: async () => 0, selectTeam: async () => { throw new Error("stale"); } });
  await assert.rejects(refused.teams.select({ ...expect, team: 4 }), /stale/);
  assert.equal(desktopHost(native).teams, undefined, "no team selection without the shell's team calls");
});

test("a copied deep link names its server; other links do not", async () => {
  const f = fakeNative();
  const listeners = new Set();
  const entry = { id: "local", name: "This machine", kind: "local", url: "", active: true, needsInput: null, installation: "inst-1", publicUrl: "" };
  const host = desktopHost(f.native, { servers: async () => [entry], onServers: (l) => (listeners.add(l), () => listeners.delete(l)) });
  const links = desktopLinks(f.native, () => ({ ...host.current(), app: { ...INITIAL_STATE.app, identity: "stage" } }), host.installation);
  assert.equal(links.stageLink("/tasks/12"), "stage://tasks/12");
  await tick();
  assert.equal(links.stageLink("/tasks/12"), "stage://tasks/12?server=inst-1");
  assert.equal(links.stageLink("/t/5/trees/4?entry=45"), "stage://t/5/trees/4?entry=45&server=inst-1");
  assert.equal(links.stageLink("/mcp"), "stage://mcp");
});

test("link notices follow the shell", async () => {
  let emit = null;
  const none = { kind: "", path: "", fromId: "", fromName: "", toName: "", installation: "", url: "" };
  const host = desktopHost(fakeNative().native, undefined, undefined, {
    linkNotice: async () => ({ ...none, kind: "unknown", path: "/tasks/12", installation: "inst-9", url: "https://x.example" }),
    onLinkNotice: (l) => ((emit = l), () => {}),
  });
  assert.equal(host.links.current(), null);
  await tick();
  assert.deepEqual(host.links.current(), { kind: "unknown", path: "/tasks/12", installation: "inst-9", url: "https://x.example" });
  emit({ ...none, kind: "switched", fromId: "s-1", fromName: "Studio", toName: "This machine" });
  assert.deepEqual(host.links.current(), { kind: "switched", from: { id: "s-1", name: "Studio" }, to: "This machine" });
  emit(none);
  assert.equal(host.links.current(), null);
});

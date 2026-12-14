import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { stripTypeScriptTypes } from "node:module";
import { test } from "node:test";
import { runInNewContext } from "node:vm";

const workerSource = stripTypeScriptTypes(readFileSync(new URL("../src/sw.ts", import.meta.url), "utf8"));
const origin = "https://stage.example";
const ref = { binding: "opaque-binding", eventId: 12 };
const payload = { title: "Needs input", body: "Account work", url: "/tasks/7", tag: "task-7", badge: 2 };
const deliveryPath = "/api/push/delivery";
const statusPath = "/api/auth/status";
const tagsPath = "/api/notifications/unread-tags";

function runWorker({ respond, userAgent = "Firefox/100", focused = false, windows = [{ path: "/dashboard", focused }] }) {
  const handlers = new Map();
  const requests = [];
  const shown = [];
  const badges = [];
  const messages = [];
  const destinations = [];
  const opened = [];
  const clients = windows.map(({ path, focused: isFocused = false }) => {
    const client = {
      focused: isFocused,
      visibilityState: "visible",
      url: `${origin}${path}`,
      postMessage: (message) => messages.push({ ...structuredClone(message), to: path }),
      focus: async () => client,
      navigate: async (url) => destinations.push(url),
    };
    return client;
  });
  const self = {
    location: { origin },
    navigator: {
      userAgent,
      setAppBadge: async (count) => badges.push(count),
      clearAppBadge: async () => badges.push(0),
    },
    clients: { matchAll: async () => clients, openWindow: async (url) => opened.push(url) },
    registration: {
      getNotifications: async () => shown.filter((item) => !item.closed),
      async showNotification(title, options) {
        const notification = {
          title, ...structuredClone(options), closed: false,
          close() { this.closed = true; },
        };
        shown.push(notification);
      },
    },
    addEventListener: (name, handler) => handlers.set(name, handler),
  };
  function fetch(path, init) {
    requests.push([path, structuredClone(init)]);
    if (path === tagsPath) return Response.json({ tags: [payload.tag] });
    return respond(path, init);
  }
  runInNewContext(workerSource, { self, fetch, URL });
  function dispatch(type, data) {
    let pending;
    handlers.get(type)({ ...data, waitUntil(promise) { pending = promise; } });
    return pending;
  }
  return {
    push: (data) => dispatch("push", { data: { json: () => data } }),
    click: (notification) => dispatch("notificationclick", { notification }),
    clear: () => dispatch("message", { data: { type: "notification-session-changed" } }),
    scope: (teamId) => dispatch("message", { data: { type: "notification-scope-changed", teamId } }),
    requests, shown, badges, messages, destinations, opened,
  };
}

test("shared push redeems the reference with the current cookie and shows the server payload", async () => {
  const worker = runWorker({ respond: () => Response.json(payload) });
  await worker.push({ ...ref, title: "Stale transport title", url: "/tasks/99" });
  assert.deepEqual(worker.requests[0], [deliveryPath, {
    method: "POST", credentials: "same-origin", cache: "no-store", redirect: "error",
    headers: { "Content-Type": "application/json" }, body: JSON.stringify(ref),
  }]);
  assert.deepEqual(worker.badges, [2]);
  assert.deepEqual(worker.messages, [{ type: "push", to: "/dashboard" }]);
  const [shown] = worker.shown;
  assert.equal(shown.title, payload.title);
  assert.equal(shown.body, payload.body);
  assert.deepEqual(shown.data, { ...ref, tag: payload.tag });
  await worker.click(shown);
  assert.equal(shown.closed, true);
  assert.deepEqual(worker.destinations, [payload.url]);
  assert.deepEqual(worker.requests[2], worker.requests[0], "click authorizes the reference again");
});

test("test pushes use event ID zero and retain their test tag", async () => {
  const worker = runWorker({ respond: () => Response.json({ ...payload, tag: "test", badge: 0 }) });
  await worker.push({ binding: ref.binding, eventId: 0 });
  assert.equal(JSON.parse(worker.requests[0][1].body).eventId, 0);
  assert.equal(worker.shown[0].closed, false);
  assert.deepEqual(worker.badges, [0]);
});

test("shared pushes from stale or unavailable sessions never show work or notify clients", async (t) => {
  for (const [name, respond] of [
    ["stale", () => new Response(null, { status: 204 })],
    ["revoked", () => new Response(null, { status: 401 })],
    ["offline", () => { throw new TypeError("offline"); }],
    ["invalid JSON", () => new Response("broken")],
    ["incomplete payload", () => Response.json({ title: payload.title })],
    ["external URL", () => Response.json({ ...payload, url: `${origin}//outside.example` })],
  ]) {
    await t.test(name, async () => {
      const worker = runWorker({ respond });
      await worker.push(ref);
      assert.deepEqual(worker.shown, []);
      assert.deepEqual(worker.messages, []);
      assert.ok(worker.badges.every((count) => count === 0));
    });
  }
});

test("a malformed shared reference cannot fall back to legacy details", async () => {
  const worker = runWorker({ respond: () => Response.json({ mode: "personal" }) });
  await worker.push({ ...payload, binding: ref.binding });
  await worker.push({ ...payload, eventId: -1 });
  assert.deepEqual(worker.shown, []);
  assert.deepEqual(worker.requests, []);
});

test("legacy payloads and click destinations require a verified personal server", async () => {
  let mode = "personal";
  const worker = runWorker({ respond: (path) => {
    assert.equal(path, statusPath);
    return Response.json({ mode, installationId: "stage-installation" });
  } });
  await worker.push(payload);
  assert.equal(worker.shown[0].title, payload.title);
  assert.deepEqual(worker.badges, [2]);
  assert.equal(worker.requests[0][1].cache, "no-store");
  await worker.click(worker.shown[0]);
  assert.deepEqual(worker.destinations, [payload.url]);
  for (mode of ["setup_pending", "claimed", "unknown"]) await worker.push(payload);
  mode = "claimed";
  await worker.click(worker.shown[0]);
  assert.equal(worker.shown.length, 1);
  assert.deepEqual(worker.destinations, [payload.url, "/"]);
});

test("verified personal pushes still update a focused Chromium client without showing an OS alert", async () => {
  const worker = runWorker({ userAgent: "Chrome/100", focused: true, respond: () => Response.json({ mode: "personal" }) });
  await worker.push(payload);
  assert.deepEqual(worker.shown, []);
  assert.deepEqual(worker.badges, [2]);
  assert.deepEqual(worker.messages, [{ type: "push", to: "/dashboard" }]);
});

test("a previously shown shared alert opens home after this browser changes accounts", async () => {
  let bound = true;
  const worker = runWorker({ respond: () => bound ? Response.json(payload) : new Response(null, { status: 204 }) });
  await worker.push(ref);
  bound = false;
  await worker.click(worker.shown[0]);
  assert.equal(worker.shown[0].closed, true);
  assert.deepEqual(worker.destinations, ["/"]);
});

test("session teardown closes displayed notifications and discards an in-flight delivery", async () => {
  const pending = Promise.withResolvers();
  const worker = runWorker({ respond: (_path, init) => JSON.parse(init.body).eventId === ref.eventId ? Response.json(payload) : pending.promise });
  await worker.push(ref);
  const second = worker.push({ ...ref, eventId: ref.eventId + 1 });
  await worker.clear();
  pending.resolve(Response.json(payload));
  await second;
  assert.equal(worker.shown.length, 1);
  assert.equal(worker.shown[0].closed, true);
  assert.deepEqual(worker.badges, [2, 0]);
  assert.deepEqual(worker.messages, [{ type: "push", to: "/dashboard" }]);
});

test("tiers set how loudly the alert shows, with the monochrome badge and the event time", async (t) => {
  for (const [tier, want] of [
    ["loud", { renotify: true, requireInteraction: true, silent: undefined }],
    ["normal", { renotify: true, requireInteraction: undefined, silent: undefined }],
    ["quiet", { renotify: false, requireInteraction: undefined, silent: true }],
    [undefined, { renotify: true, requireInteraction: undefined, silent: undefined }],
  ]) {
    await t.test(String(tier), async () => {
      const worker = runWorker({ respond: () => Response.json({ ...payload, tier, timestamp: 1794650400000 }) });
      await worker.push(ref);
      const [shown] = worker.shown;
      assert.equal(shown.tag, payload.tag);
      assert.equal(shown.renotify, want.renotify);
      assert.equal(shown.requireInteraction, want.requireInteraction);
      assert.equal(shown.silent, want.silent);
      assert.equal(shown.badge, "/icons/badge-96.png");
      assert.equal(shown.icon, "/icons/icon-192.png");
      assert.equal(shown.timestamp, 1794650400000);
    });
  }
});

test("an unknown tier or bad timestamp falls back to a normal alert stamped by the browser", async () => {
  const worker = runWorker({ respond: () => Response.json({ ...payload, tier: "shout", timestamp: -5 }) });
  await worker.push(ref);
  const [shown] = worker.shown;
  assert.equal(shown.renotify, true);
  assert.equal(shown.silent, undefined);
  assert.equal(shown.timestamp, undefined);
});

// Teams v1 (#903): a device binds push to one team; the worker keeps alerts, badges and clicks in that team.
const redTeam = 3;
const blueTeam = 4;
const redPayload = { ...payload, url: `/t/${redTeam}/tasks/7`, teamId: redTeam };
const bluePayload = { ...payload, url: `/t/${blueTeam}/tasks/8`, teamId: blueTeam };

test("a team push reaches only that team's windows, and another team's focused window does not swallow it", async () => {
  const worker = runWorker({
    userAgent: "Chrome/100",
    windows: [{ path: `/t/${blueTeam}/dashboard`, focused: true }, { path: `/t/${redTeam}/tasks` }],
    respond: () => Response.json(redPayload),
  });
  await worker.push(ref);
  assert.deepEqual(worker.messages, [{ type: "push", to: `/t/${redTeam}/tasks` }]);
  assert.equal(worker.shown.length, 1, "the focused Blue window is not Red's toast surface");
  assert.deepEqual(worker.shown[0].data, { ...ref, tag: payload.tag, team: redTeam });
  assert.deepEqual(worker.requests.at(-1), [tagsPath, {
    credentials: "same-origin", cache: "no-store", redirect: "error", headers: { "Stage-Team-Id": String(redTeam) },
  }], "viewed alerts are cleared against the push's own team");
});

test("a focused window of the push's team still replaces the system alert on Chromium", async () => {
  const worker = runWorker({
    userAgent: "Chrome/100",
    windows: [{ path: `/t/${redTeam}/dashboard`, focused: true }],
    respond: () => Response.json(redPayload),
  });
  await worker.push(ref);
  assert.deepEqual(worker.shown, []);
  assert.deepEqual(worker.badges, [2]);
});

test("a click opens the team's own window and never navigates another team's", async () => {
  const worker = runWorker({ windows: [{ path: `/t/${blueTeam}/dashboard` }], respond: () => Response.json(redPayload) });
  await worker.push(ref);
  await worker.click(worker.shown[0]);
  assert.deepEqual(worker.destinations, [], "the Blue window stays where it is");
  assert.deepEqual(worker.opened, [redPayload.url]);
});

test("a payload whose link leaves its team is dropped", async () => {
  const worker = runWorker({ respond: () => Response.json({ ...redPayload, url: `/t/${blueTeam}/tasks/7` }) });
  await worker.push(ref);
  assert.deepEqual(worker.shown, []);
  assert.deepEqual(worker.messages, []);
});

test("moving this device to another team closes the old team's alerts and drops its delayed pushes", async () => {
  const pending = Promise.withResolvers();
  let delayed = false;
  const worker = runWorker({
    windows: [{ path: `/t/${redTeam}/dashboard` }, { path: `/t/${blueTeam}/dashboard` }],
    respond: () => (delayed ? pending.promise : Response.json(redPayload)),
  });
  await worker.scope(redTeam);
  await worker.push(ref);
  assert.equal(worker.shown[0].closed, false);
  delayed = true;
  const late = worker.push({ ...ref, eventId: ref.eventId + 1 });
  await worker.scope(blueTeam);
  pending.resolve(Response.json(redPayload));
  await late;
  assert.equal(worker.shown.length, 1, "the in-flight Red delivery never shows");
  assert.equal(worker.shown[0].closed, true);
  assert.equal(worker.badges.at(-1), 0);
  delayed = false;
  await worker.push({ ...ref, eventId: ref.eventId + 2 });
  assert.equal(worker.shown.length, 1, "a later Red delivery is stale on a Blue-bound device");
});

test("after a scope change the bound team's alerts stay and its pushes still show", async () => {
  let next = redPayload;
  const worker = runWorker({ respond: () => Response.json(next) });
  await worker.scope(blueTeam);
  next = bluePayload;
  await worker.push(ref);
  const badges = worker.badges.length;
  await worker.scope(blueTeam);
  assert.equal(worker.shown[0].closed, false, "a passive re-announce keeps the bound team's alerts");
  assert.equal(worker.badges.length, badges, "and its badge");
  next = redPayload;
  await worker.push({ ...ref, eventId: ref.eventId + 1 });
  assert.equal(worker.shown.length, 1);
});

test("an unredeemable team alert opens home inside its own team's window", async () => {
  let bound = true;
  const worker = runWorker({
    windows: [{ path: `/t/${blueTeam}/dashboard` }, { path: `/t/${redTeam}/dashboard` }],
    respond: () => (bound ? Response.json(redPayload) : new Response(null, { status: 204 })),
  });
  await worker.push(ref);
  bound = false;
  await worker.click(worker.shown[0]);
  assert.deepEqual(worker.destinations, ["/"]);
  assert.deepEqual(worker.opened, []);
});

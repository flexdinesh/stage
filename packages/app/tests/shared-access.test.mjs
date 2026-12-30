import assert from "node:assert/strict";
import { test } from "node:test";
import { ApiError, createApi } from "../src/api/client.ts";
import { grantKind, returnToWork } from "../src/lib/accessPaths.ts";
import { observeAccess } from "../src/lib/accessState.ts";
import { adminScope } from "../src/lib/adminAccess.ts";
import { createSharedSession } from "../src/lib/sharedSession.ts";
import { SIDEBAR_WIDTH_KEY } from "../src/lib/sidebarWidth.ts";
import { LAST_DESTINATION_KEY } from "../src/lib/taskForm.ts";

const to = (pathname, search = "", hash = "") => returnToWork({ pathname, search, hash });
const tick = () => new Promise((resolve) => setImmediate(resolve));

test("sign-in restores Stage paths while rejecting authority and auth-route redirects", () => {
  assert.equal(to("/trees/15", "?task=20", "#activity"), "/trees/15?task=20#activity");
  for (const path of [
    "//evil.test", "/\\evil.test", "/\t/evil.test", "https://evil.test", "/work/..//evil.test",
    "/auth/login", "/AUTH/SETUP", "/tasks/../auth/invite",
  ]) assert.equal(to(path), "/", path);
  assert.equal(grantKind("/auth/invite/"), "invite");
  assert.equal(grantKind("/tasks/15"), null);
});

test("a second account starts with an empty cache and cannot receive the prior session's in-flight response", async () => {
  const preferences = new Map([["stage-theme", "dark"], ["stage-scope", "personal-only"]]);
  const closed = [];
  const attention = [];
  let release;
  let requestInit;
  const platform = {
    transport: {
      request: (_path, init) => {
        requestInit = init;
        return new Promise((resolve) => { release = resolve; });
      },
      assetUrl: (path) => path,
      subscribe: (path) => ({ close: () => closed.push(path) }),
    },
    storage: {
      get: (key) => preferences.get(key) ?? null,
      set: (key, value) => preferences.set(key, value),
    },
    attention: { setNeedsInput: (value) => attention.push(value) },
  };
  const owner = createSharedSession(platform, () => {}, () => {});
  const ownerAPI = createApi(owner.platform.transport);
  owner.client.setQueryData(["admin", "invitations"], ["owner-only invitation"]);
  owner.client.setQueryData(["device", "push"], "on");
  owner.platform.storage.set("stage-scope", "owner-project");
  owner.platform.storage.set(SIDEBAR_WIDTH_KEY, "320");
  assert.equal(owner.platform.storage.get("stage-theme"), "dark");

  const stream = owner.platform.transport.subscribe("/notifications/stream", { events: {} });
  const pending = ownerAPI.account();
  owner.close();
  owner.platform.storage.set(SIDEBAR_WIDTH_KEY, "400");
  stream.close();
  assert.deepEqual(closed, ["/notifications/stream"]);
  assert.deepEqual(attention, [0]);
  assert.equal(requestInit.cache, "no-store");
  assert.equal(requestInit.signal.aborted, true);

  const member = createSharedSession(platform, () => {}, () => {});
  release(Response.json({ id: 1, email: "owner@example.test", role: "admin" }));
  await assert.rejects(pending, { name: "AbortError" });
  assert.equal(owner.client.getQueryData(["admin", "invitations"]), undefined);
  assert.equal(member.client.getQueryData(["admin", "invitations"]), undefined);
  assert.equal(member.client.getQueryData(["device", "push"]), undefined);
  assert.equal(member.platform.storage.get("stage-scope"), null);
  assert.equal(member.platform.storage.get(SIDEBAR_WIDTH_KEY), "320");
  assert.equal(preferences.get("stage-scope"), "personal-only");
  member.close();
});

test("cross-tab identity changes retire the owner view before the member is verified", async (t) => {
  let mode = "personal";
  let account = null;
  let onLifecycle;
  let accountReads = 0;
  let hostResets = 0;
  const views = [];
  const platform = {
    sessionLifecycle: {
      clearPrivateState() { hostResets++; },
      subscribe: (listener) => { onLifecycle = listener; return () => {}; },
    },
    storage: { get: () => null, set() {} },
    attention: { setNeedsInput() {} },
  };
  const api = {
    async accessStatus() { return { mode, installationId: "installation" }; },
    async account() {
      accountReads++;
      if (account === null) throw new ApiError(401, "Sign in to Stage.", "authentication_required");
      return account;
    },
  };
  const observation = observeAccess(api, platform, (view) => views.push(view));
  t.after(() => observation.close());
  await tick();
  assert.equal(views.at(-1).kind, "personal");
  assert.equal(accountReads, 0);

  mode = "setup_pending";
  onLifecycle("resume");
  await tick();
  assert.equal(views.at(-1).kind, "setup_pending");
  assert.equal(accountReads, 0);

  mode = "claimed";
  await observation.check();
  assert.equal(views.at(-1).kind, "signed_out");
  account = { id: 1, role: "admin", email: "owner@example.test", status: "active" };
  await observation.check();
  const owner = views.at(-1);
  assert.equal(owner.account.role, "admin");
  owner.session.client.setQueryData(["admin", "invitations"], "owner-only");

  account = { id: 2, role: "member", email: "member@example.test", status: "active" };
  onLifecycle("changed");
  assert.equal(views.at(-1).kind, "checking");
  assert.equal(hostResets, 1);
  assert.equal(owner.session.client.getQueryData(["admin", "invitations"]), undefined);
  await tick();
  const member = views.at(-1);
  assert.equal(member.account.role, "member");
  assert.notEqual(member.session, owner.session);
  assert.equal(member.session.client.getQueryData(["admin", "invitations"]), undefined);
  onLifecycle("suspend");
  assert.equal(views.at(-1).kind, "checking");
  assert.equal(hostResets, 2);
  account = null;
  onLifecycle("resume");
  await tick();
  assert.equal(views.at(-1).kind, "signed_out");
});

test("a missing status route only falls back for a healthy personal Stage server", async (t) => {
  const views = [];
  const health = { status: "ok", service: "stage", instanceId: "stage-instance" };
  const api = {
    async accessStatus() { throw new ApiError(404, "Not found."); },
    async health() { return health; },
  };
  const observation = observeAccess(api, {}, (view) => views.push(view));
  t.after(() => observation.close());
  await tick();
  assert.equal(views.at(-1).kind, "personal");
  health.sharedAccess = true;
  await observation.check();
  assert.equal(views.at(-1).kind, "error");
});

// ---- Teams v1 (only servers that report instanceAdmin; internal until cutover) ----

const RED = { id: 2, name: "Red", role: "admin" };
const BLUE = { id: 5, name: "Blue", role: "member" };
const forbiddenTeam = () => new ApiError(403, "You do not have access to that team.", "team_forbidden");

/** A Teams server: memberships and per-team checks are settable; every call is logged. */
function teamsWorld({ memberships = [RED, BLUE], instanceAdmin = false, id = 7, role = "member", storage = new Map() } = {}) {
  const calls = [];
  const requests = [];
  const streams = [];
  const lifecycle = { cleared: 0, changed: 0, listener: null };
  const world = {
    memberships,
    teamReply: (teamId) => {
      const team = world.memberships.find((t) => t.id === teamId);
      if (team === undefined) throw forbiddenTeam();
      return team;
    },
    respond: () => Response.json({}),
    account: { id, role, email: `a${id}@example.test`, status: "active", displayName: "A", instanceAdmin },
  };
  world.api = {
    async accessStatus() { calls.push("status"); return { mode: "claimed", installationId: "inst" }; },
    async account() { calls.push("me"); return world.account; },
    async teams() { calls.push("teams"); return world.memberships; },
    async team(teamId) { calls.push(`team:${teamId}`); return world.teamReply(teamId); },
  };
  world.platform = {
    transport: {
      request: async (path, init) => { requests.push({ path, init }); return world.respond(path, init); },
      assetUrl: (path) => `/api${path}`,
      subscribe: (path, handlers) => {
        const stream = { path, handlers, closed: false, close() { stream.closed = true; } };
        streams.push(stream);
        return stream;
      },
    },
    links: { stageLink: (path) => `https://stage.test${path}` },
    storage: { get: (key) => storage.get(key) ?? null, set: (key, value) => value === null ? storage.delete(key) : storage.set(key, value) },
    attention: { setNeedsInput() {} },
    sessionLifecycle: {
      clearPrivateState() { lifecycle.cleared++; },
      changed() { lifecycle.changed++; },
      subscribe(listener) { lifecycle.listener = listener; return () => {}; },
    },
  };
  return { world, calls, requests, streams, lifecycle, storage };
}

function observe(t, world, location = "/") {
  const views = [];
  const observer = observeAccess(world.api, world.platform, (view) => views.push(view), { location: () => location });
  t.after(() => observer.close());
  return { views, observer, last: () => views.at(-1) };
}

const header = (request) => new Headers(request.init.headers).get("Stage-Team-Id");

test("a pre-Teams shared server and personal startup read no teams", async (t) => {
  const { world, calls } = teamsWorld();
  delete world.account.instanceAdmin;
  const { last } = observe(t, world);
  await tick();
  assert.equal(last().kind, "signed_in");
  assert.equal(last().teams, null);
  assert.equal(last().team, null);
  assert.deepEqual(calls, ["status", "me"]);

  const personal = teamsWorld();
  personal.world.api.accessStatus = async () => { personal.calls.push("status"); return { mode: "personal", installationId: "inst" }; };
  const solo = observe(t, personal.world);
  await tick();
  assert.equal(solo.last().kind, "personal");
  assert.deepEqual(personal.calls, ["status"]);
});

test("one membership enters its team; the session sends the team on every scoped request and nowhere else", async (t) => {
  const { world, calls, requests, streams, storage } = teamsWorld({ memberships: [BLUE] });
  const { last } = observe(t, world, "/tasks/3");
  await tick();
  const view = last();
  assert.equal(view.kind, "signed_in");
  assert.deepEqual(view.team, BLUE);
  assert.deepEqual(view.entry, { path: "/tasks/3", switched: false });
  assert.deepEqual(calls, ["status", "me", "teams", "team:5"]);
  assert.equal(storage.get("stage-team:inst:7"), "5");

  const api = createApi(view.session.platform.transport);
  await api.tasks({});
  await api.account();
  await api.team(2);
  assert.equal(header(requests.find((r) => r.path.startsWith("/tasks"))), "5");
  assert.equal(header(requests.find((r) => r.path === "/me")), "5", "ignored by account routes, harmless");
  assert.equal(header(requests.find((r) => r.path === "/teams/2")), null, "team administration names the team in its path");

  view.session.platform.transport.subscribe("/notifications/stream", { events: {} });
  view.session.platform.transport.subscribe("/projects/4/events", { events: {} });
  view.session.platform.transport.subscribe("/other/stream", { events: {} });
  assert.deepEqual(streams.map((s) => s.path), ["/notifications/stream?teamId=5", "/projects/4/events?teamId=5", "/other/stream"]);
  assert.equal(view.session.platform.transport.assetUrl("/attachments/9"), "/api/attachments/9?teamId=5");
  assert.equal(view.session.platform.links.stageLink("/tasks/3"), "https://stage.test/t/5/tasks/3");
  assert.equal(view.session.platform.links.stageLink("/mcp"), "https://stage.test/mcp");
});

test("several memberships wait for a choice: no work and no team check before it, then the held link opens there", async (t) => {
  const { world, calls, requests } = teamsWorld();
  const { last, observer } = observe(t, world, "/tasks/15");
  await tick();
  assert.equal(last().kind, "teams");
  assert.deepEqual(last().step, { kind: "choose", path: "/tasks/15", unnamed: true });
  assert.deepEqual(calls, ["status", "me", "teams"]);
  assert.deepEqual(requests, []);
  // The account-only session refuses team work without reaching the server.
  const refused = await last().session.platform.transport.request("/tasks", { method: "GET" });
  assert.equal(refused.status, 400);
  assert.deepEqual(requests, []);

  observer.chooseTeam(2);
  await tick();
  assert.equal(last().kind, "signed_in");
  assert.deepEqual(last().team, RED);
  assert.equal(last().team.role, "admin");
  assert.deepEqual(last().entry, { path: "/tasks/15", switched: false });
});

test("a saved team opens a reload directly, a link's own team wins over it, and a stale one asks again", async (t) => {
  const storage = new Map([["stage-team:inst:7", "5"]]);
  const reload = teamsWorld({ storage });
  const first = observe(t, reload.world, "/");
  await tick();
  assert.deepEqual(first.last().team, BLUE);

  const link = teamsWorld({ storage });
  const second = observe(t, link.world, "/t/2/trees/4");
  await tick();
  assert.deepEqual(second.last().team, RED);
  assert.deepEqual(second.last().entry, { path: "/trees/4", switched: false });

  const stale = teamsWorld({ storage: new Map([["stage-team:inst:7", "9"]]) });
  const third = observe(t, stale.world, "/");
  await tick();
  assert.equal(third.last().step.kind, "choose");
  assert.equal(stale.storage.has("stage-team:inst:7"), false);
});

test("a link to a team the account is not in is refused without checking or reading that team", async (t) => {
  const { world, calls, requests } = teamsWorld();
  const { last } = observe(t, world, "/t/9/tasks/3");
  await tick();
  assert.deepEqual(last().step, { kind: "forbidden", path: "/tasks/3" });
  assert.ok(!calls.includes("team:9"));
  assert.deepEqual(requests, []);
});

test("rapid switching A to B to A ignores late answers and retires each view before the next", async (t) => {
  const { world, lifecycle } = teamsWorld({ memberships: [RED] });
  const { last, observer } = observe(t, world, "/");
  await tick();
  const red = last();
  assert.deepEqual(red.team, RED);
  world.memberships = [RED, BLUE];
  await observer.check();
  assert.equal(last().session, red.session, "a new membership does not remount work");
  assert.equal(last().teams.memberships.length, 2);

  const pending = new Map();
  world.teamReply = (teamId) => new Promise((resolve) => pending.set(`${teamId}:${pending.size}`, () => resolve(world.memberships.find((x) => x.id === teamId))));
  red.session.client.setQueryData(["tasks"], "red work");
  observer.switchTeam(5);
  assert.equal(last().step.kind, "opening");
  assert.equal(red.session.client.getQueryData(["tasks"]), undefined, "Red's cache is gone before Blue is checked");
  await assert.rejects(red.session.platform.transport.request("/tasks", {}), { name: "AbortError" });
  assert.equal(lifecycle.cleared, 0, "a team switch leaves host-wide state alone");
  assert.equal(lifecycle.changed, 0, "and tells no other tab");
  observer.chooseTeam(2);
  const [blueReply, redReply] = [...pending.values()];
  redReply();
  await tick();
  assert.deepEqual(last().team, RED);
  const generation = last().generation;
  blueReply();
  await tick();
  assert.deepEqual(last().team, RED, "Blue's late answer never mounts");
  assert.equal(last().generation, generation);
  assert.deepEqual(last().entry, { path: "/", switched: false });
});

test("two tabs keep independent teams and roles", async (t) => {
  const storage = new Map();
  const tabA = teamsWorld({ storage });
  const tabB = teamsWorld({ storage });
  const a = observe(t, tabA.world, "/t/2/");
  const b = observe(t, tabB.world, "/t/5/");
  await tick();
  assert.equal(a.last().team.role, "admin");
  assert.equal(b.last().team.role, "member");
  const bSession = b.last().session;
  a.observer.switchTeam(5);
  await tick();
  assert.deepEqual(a.last().team, BLUE);
  assert.equal(b.last().session, bSession, "the other tab keeps its view");
  await createApi(bSession.platform.transport).tasks({});
  assert.equal(header(tabB.requests.at(-1)), "5");
  a.observer.switchTeam(2);
  await tick();
  await createApi(bSession.platform.transport).tasks({});
  assert.equal(header(tabB.requests.at(-1)), "5");
});

test("a late stream event from a retired team never reaches the next one", async (t) => {
  const { world, streams } = teamsWorld();
  const { last, observer } = observe(t, world, "/t/2/");
  await tick();
  const seen = [];
  last().session.platform.transport.subscribe("/notifications/stream", { events: { notification: (data) => seen.push(data) } });
  observer.switchTeam(5);
  await tick();
  assert.equal(streams[0].closed, true);
  streams[0].handlers.events.notification("red event");
  assert.deepEqual(seen, []);
});

// ---- Delayed answers across a team switch (#910): each reply is held until the test releases it ----

/** Holds every scoped reply until the test resolves it; `team` is the selector the request carried. */
function holdReplies(world) {
  const held = [];
  world.respond = (path, init) => {
    const reply = Promise.withResolvers();
    held.push({ path, team: new Headers(init.headers).get("Stage-Team-Id"), reply });
    return reply.promise;
  };
  return held;
}

/** Holds the next team checks (`GET /teams/{id}`) until the test allows them. */
function holdTeamChecks(world) {
  const checks = new Map();
  world.teamReply = (teamId) => new Promise((resolve) => {
    checks.set(teamId, { allow: () => resolve(world.memberships.find((x) => x.id === teamId)) });
  });
  return checks;
}

/**
 * A query of a mounted view, read through that view's own client and transport (as its screens do). Settles to
 * `{ value }` or `{ error }`, so a query cancelled by a retiring view is observed, never unhandled.
 */
const fetchIn = (view, queryKey, read) => view.session.client
  .fetchQuery({ queryKey, queryFn: () => read(createApi(view.session.platform.transport)) })
  .then((value) => ({ value }), (error) => ({ error }));
const failed = async (outcome) => assert.ok("error" in await outcome, "the retired view's query never resolves with data");

test("a draft typed in A and A's late answers never reach B when B mounts while A's requests are pending", async (t) => {
  const { world } = teamsWorld();
  const badge = [];
  world.platform.attention = { setNeedsInput: (count) => badge.push(count) };
  const { last, observer } = observe(t, world, "/t/2/tasks/7");
  await tick();
  const red = last();
  assert.deepEqual(red.team, RED);
  // The view's private store (task form destination, scope, folds): the only draft state a view keeps outside React.
  const draft = JSON.stringify({ connectionId: 1, workspace: null });
  red.session.platform.storage.set(LAST_DESTINATION_KEY, draft);
  const held = holdReplies(world);
  const redTask = fetchIn(red, ["task", 7], (api) => api.task(7));
  const redTasks = fetchIn(red, ["tasks"], (api) => api.tasks({}));
  // A direct read outside the cache (the badge count a screen turns into the host badge).
  const redBadge = createApi(red.session.platform.transport).badge();
  await tick();
  assert.deepEqual(held.map((h) => h.team), ["2", "2", "2"]);

  const checks = holdTeamChecks(world);
  observer.switchTeam(5);
  assert.equal(last().step.kind, "opening");
  assert.deepEqual(red.session.client.getQueryCache().getAll(), [], "A's pending queries are dropped before B is checked");
  assert.equal(red.session.platform.storage.get(LAST_DESTINATION_KEY), null, "and so is its draft");
  // Red answers while Blue is still being checked.
  held[0].reply.resolve(Response.json({ id: 7, title: "Red secret" }));
  await failed(redTask);
  checks.get(5).allow();
  await tick();
  const blue = last();
  assert.deepEqual(blue.team, BLUE);
  assert.equal(blue.session.platform.storage.get(LAST_DESTINATION_KEY), null, "A's draft is not B's");

  // Red's other answer lands after Blue asked the same question, then Blue's own answer.
  const blueTasks = fetchIn(blue, ["tasks"], (api) => api.tasks({}));
  await tick();
  assert.equal(held[3].team, "5");
  held[1].reply.resolve(Response.json({ tasks: ["red work"] }));
  await failed(redTasks);
  held[2].reply.resolve(Response.json({ count: 4 }));
  await assert.rejects(redBadge, { name: "AbortError" }, "the retired transport drops the answer that arrives");
  assert.equal(blue.session.client.getQueryData(["tasks"]), undefined, "A's late answer does not fill B's pending query");
  held[3].reply.resolve(Response.json({ tasks: ["blue work"] }));
  assert.deepEqual(await blueTasks, { value: { tasks: ["blue work"] } });
  assert.deepEqual(blue.session.client.getQueryData(["tasks"]), { tasks: ["blue work"] });
  assert.equal(blue.session.client.getQueryData(["task", 7]), undefined);
  assert.equal(red.session.client.getQueryData(["tasks"]), undefined);
  assert.equal(red.session.client.getQueryData(["task", 7]), undefined);

  // A retired view's late writes land nowhere: not in its draft store, not on the host badge.
  red.session.platform.storage.set(LAST_DESTINATION_KEY, draft);
  red.session.platform.attention.setNeedsInput(4);
  assert.equal(red.session.platform.storage.get(LAST_DESTINATION_KEY), null);
  assert.equal(blue.session.platform.storage.get(LAST_DESTINATION_KEY), null);
  blue.session.platform.attention.setNeedsInput(1);
  assert.ok(!badge.includes(4), "A's late count never reaches the badge");
  assert.equal(badge.at(-1), 1);
});

test("attachment URLs carry their own view's team, and A's pending attachment list never gives B a URL of A", async (t) => {
  const { world } = teamsWorld();
  const { last, observer } = observe(t, world, "/t/2/tasks/7");
  await tick();
  const red = last();
  assert.equal(createApi(red.session.platform.transport).attachmentUrl(9), "/api/attachments/9?teamId=2");
  const held = holdReplies(world);
  const redTask = fetchIn(red, ["task", 7], (api) => api.task(7));
  await tick();
  observer.switchTeam(5);
  await tick();
  const blue = last();
  assert.deepEqual(blue.team, BLUE);
  held[0].reply.resolve(Response.json({ id: 7, attachments: [{ id: 9, name: "red.png" }] }));
  await failed(redTask);
  assert.equal(blue.session.client.getQueryData(["task", 7]), undefined, "B has no A attachment list to render");
  const blueApi = createApi(blue.session.platform.transport);
  assert.equal(blueApi.attachmentUrl(9), "/api/attachments/9?teamId=5", "the same id in B names B's team, so the server checks it there");

  const blueTask = fetchIn(blue, ["task", 7], (api) => api.task(7));
  await tick();
  assert.equal(held[1].team, "5");
  held[1].reply.resolve(Response.json({ id: 7, attachments: [{ id: 11, name: "blue.png" }] }));
  const { value: { attachments } } = await blueTask;
  const urls = attachments.map((a) => blueApi.attachmentUrl(a.id));
  assert.deepEqual(urls, ["/api/attachments/11?teamId=5"]);
  assert.ok(urls.every((url) => !url.includes("teamId=2")));
});

test("a deep link to A opened in B asks first, reads nothing of A, and late answers never render in the other team", async (t) => {
  const { world, calls } = teamsWorld();
  const { last, observer } = observe(t, world, "/t/2/tasks/7");
  await tick();
  const red = last();
  const held = holdReplies(world);
  const redTask = fetchIn(red, ["task", 7], (api) => api.task(7));
  await tick();
  observer.switchTeam(5);
  await tick();
  const blue = last();
  assert.deepEqual(blue.team, BLUE);
  blue.session.platform.storage.set(LAST_DESTINATION_KEY, "blue draft");
  const redChecks = () => calls.filter((c) => c === "team:2").length;
  const checked = redChecks();

  // The link (Back, a pasted URL, a host deep link) is held; nothing of A is checked or fetched meanwhile.
  assert.equal(observer.locate("/t/2/tasks/7"), null);
  assert.deepEqual(last().prompt, { kind: "confirm", team: RED, path: "/tasks/7" });
  assert.equal(last().session, blue.session, "B's work stays mounted under the question");
  assert.equal(redChecks(), checked);
  assert.equal(held.length, 1);
  held[0].reply.resolve(Response.json({ id: 7, title: "Red secret" }));
  await failed(redTask);
  assert.equal(blue.session.client.getQueryData(["task", 7]), undefined, "A's late task never renders in B");

  // Staying keeps B as it was, its own draft included.
  observer.dismiss();
  assert.equal(last().session, blue.session);
  assert.equal(last().generation, blue.generation);
  assert.equal(blue.session.platform.storage.get(LAST_DESTINATION_KEY), "blue draft");

  // Switching rechecks A before a fresh A view mounts at the link; B's pending answer and draft stay behind.
  const blueTask = fetchIn(blue, ["task", 7], (api) => api.task(7));
  await tick();
  assert.equal(held[1].team, "5");
  assert.equal(observer.locate("/t/2/tasks/7"), null);
  const checks = holdTeamChecks(world);
  observer.confirmSwitch();
  assert.equal(last().step.kind, "opening");
  assert.equal(redChecks(), checked + 1);
  assert.equal(blue.session.platform.storage.get(LAST_DESTINATION_KEY), null, "B's draft goes with B's view");
  checks.get(2).allow();
  await tick();
  const again = last();
  assert.deepEqual(again.team, RED);
  assert.deepEqual(again.entry, { path: "/tasks/7", switched: true });
  assert.notEqual(again.session, red.session);
  held[1].reply.resolve(Response.json({ id: 7, title: "Blue secret" }));
  await failed(blueTask);
  assert.equal(again.session.client.getQueryData(["task", 7]), undefined, "neither B's nor the retired A view's answer");
  assert.equal(again.session.platform.storage.get(LAST_DESTINATION_KEY), null);
});

test("a retired team's push delivery is bound to its own view: its late viewed-check answer closes nothing", async (t) => {
  const { world } = teamsWorld();
  const closed = [];
  // The host's per-team delivery (apps/web webPush forTeam) reads unread tags through the transport it is given.
  world.platform.notifications = {
    forTeam: (team, transport) => ({
      team,
      async syncShown() {
        const { tags } = await createApi(transport).unreadNotificationTags();
        closed.push([team, tags]);
      },
    }),
  };
  const { last, observer } = observe(t, world, "/t/2/");
  await tick();
  const red = last();
  assert.equal(red.session.platform.notifications.team, 2);
  const held = holdReplies(world);
  const redSync = red.session.platform.notifications.syncShown();
  await tick();
  observer.switchTeam(5);
  await tick();
  const blue = last();
  assert.equal(blue.session.platform.notifications.team, 5);
  const blueSync = blue.session.platform.notifications.syncShown();
  await tick();
  assert.deepEqual(held.map((h) => [h.path, h.team]), [["/notifications/unread-tags", "2"], ["/notifications/unread-tags", "5"]]);
  held[0].reply.resolve(Response.json({ tags: [] }));
  await assert.rejects(redSync, { name: "AbortError" });
  held[1].reply.resolve(Response.json({ tags: ["task-1"] }));
  await blueSync;
  assert.deepEqual(closed, [[5, ["task-1"]]], "only Blue's sync acts, on Blue's answer");
});

test("losing the active team closes its work at once, explains it and offers the rest", async (t) => {
  const { world, calls, storage } = teamsWorld();
  const { last, observer } = observe(t, world, "/t/2/");
  await tick();
  const red = last();
  red.session.client.setQueryData(["tasks"], "red work");
  // A route that is not team-scoped yet also refuses; the team still checks out, so nothing changes.
  world.respond = () => Response.json({ error: "no", code: "team_forbidden" }, { status: 403 });
  await createApi(red.session.platform.transport).tasks({}).catch(() => {});
  await tick();
  assert.equal(last().session, red.session);
  // Then the membership ends.
  world.memberships = [BLUE];
  await createApi(red.session.platform.transport).tasks({}).catch(() => {});
  await tick();
  assert.equal(last().kind, "teams");
  assert.deepEqual(last().step, { kind: "lost", team: RED });
  assert.deepEqual(last().teams.memberships, [BLUE]);
  assert.equal(red.session.client.getQueryData(["tasks"]), undefined);
  assert.equal(storage.has("stage-team:inst:7"), false);
  assert.ok(calls.filter((c) => c === "team:2").length >= 3);
  observer.chooseTeam(5);
  await tick();
  assert.deepEqual(last().team, BLUE);
});

test("the periodic recheck notices a removed membership too", async (t) => {
  const { world } = teamsWorld();
  const { last, observer } = observe(t, world, "/t/5/");
  await tick();
  world.memberships = [RED];
  await observer.check();
  await tick();
  assert.deepEqual(last().step, { kind: "lost", team: BLUE });
});

test("no membership: account-only view with instance authority and no team work", async (t) => {
  const { world, requests } = teamsWorld({ memberships: [], instanceAdmin: true, role: "admin" });
  const { last, observer } = observe(t, world, "/tasks/3");
  await tick();
  assert.deepEqual(last().step, { kind: "none" });
  assert.equal(last().teams.instanceAdmin, true);
  const transport = last().session.platform.transport;
  assert.equal((await transport.request("/badge", {})).status, 400);
  assert.equal((await transport.request("/projects/1/events", {})).status, 400);
  assert.deepEqual(requests, []);
  await transport.request("/admin/accounts", {});
  await transport.request("/me", {});
  assert.deepEqual(requests.map((r) => r.path), ["/admin/accounts", "/me"]);
  assert.equal(header(requests[0]), null);
  assert.equal(transport.assetUrl("/attachments/1"), "about:blank");
  // Invited later: Check again enters the team.
  world.memberships = [RED];
  await observer.check();
  await tick();
  assert.deepEqual(last().team, RED);
});

test("a failed selection offers Retry without restoring old work", async (t) => {
  const { world } = teamsWorld({ memberships: [RED] });
  world.teamReply = () => { throw new Error("offline"); };
  const { last, observer } = observe(t, world, "/");
  await tick();
  assert.equal(last().step.kind, "failed");
  world.teamReply = () => RED;
  observer.retry();
  await tick();
  assert.deepEqual(last().team, RED);
});

test("in-tab navigation into another team is held: confirm switches, dismiss stays, a foreign team is refused", async (t) => {
  const { world } = teamsWorld();
  const { last, observer } = observe(t, world, "/t/2/");
  await tick();
  assert.equal(observer.locate("/t/2/tasks/4"), "/tasks/4");
  assert.equal(observer.locate("/tasks/4"), "/tasks/4");
  assert.equal(observer.locate("/t/5/tasks/9"), null);
  assert.deepEqual(last().prompt, { kind: "confirm", team: BLUE, path: "/tasks/9" });
  observer.dismiss();
  assert.equal(last().prompt, null);
  assert.deepEqual(last().team, RED);
  assert.equal(observer.locate("/t/9/x"), null);
  assert.deepEqual(last().prompt, { kind: "forbidden", path: "/x" });
  observer.dismiss();
  observer.locate("/t/5/tasks/9");
  observer.confirmSwitch();
  await tick();
  assert.deepEqual(last().team, BLUE);
  assert.deepEqual(last().entry, { path: "/tasks/9", switched: true });
});

test("sign-out clears the identity and the saved team; a switch never does", async (t) => {
  const { world, lifecycle, storage } = teamsWorld();
  const { last, observer } = observe(t, world, "/t/2/");
  await tick();
  observer.switchTeam(5);
  await tick();
  assert.equal(storage.get("stage-team:inst:7"), "5");
  assert.equal(lifecycle.cleared, 0);
  world.api.account = async () => { throw new ApiError(401, "Sign in to Stage.", "authentication_required"); };
  await observer.check(true);
  assert.equal(last().kind, "signed_out");
  assert.equal(lifecycle.cleared, 1);
  assert.equal(storage.has("stage-team:inst:7"), false);
});

test("without Teams a team path is just its inner path", async (t) => {
  const { world } = teamsWorld();
  delete world.account.instanceAdmin;
  const { observer } = observe(t, world, "/");
  await tick();
  assert.equal(observer.locate("/t/5/tasks/1"), "/tasks/1");
});

// ---- Invitations and team administration (#905) ----

test("an invitation link enters at its route; joining refreshes the memberships, then opens the new team's Dashboard", async (t) => {
  const { world, calls } = teamsWorld({ memberships: [RED] });
  const { last, observer } = observe(t, world, "/auth/invite");
  await tick();
  assert.deepEqual(last().team, RED);
  assert.deepEqual(last().entry, { path: "/auth/invite", switched: false });
  const red = last().session;
  // Accepted elsewhere on the screen: Blue now lists.
  world.memberships = [RED, BLUE];
  calls.length = 0;
  await observer.join(5);
  await tick();
  assert.deepEqual(calls, ["teams", "team:5"], "memberships first, then the joined team is verified");
  assert.deepEqual(last().team, BLUE);
  assert.deepEqual(last().entry, { path: "/", switched: true });
  assert.deepEqual(last().teams.memberships, [RED, BLUE]);
  await assert.rejects(red.platform.transport.request("/tasks", {}), { name: "AbortError" }, "Red's view is retired");
});

test("a new account joins its only team; an account with no team enters once it has one", async (t) => {
  const { world } = teamsWorld({ memberships: [] });
  const { last, observer } = observe(t, world, "/auth/invite");
  await tick();
  assert.deepEqual(last().step, { kind: "none" });
  world.memberships = [BLUE];
  await observer.join(null);
  await tick();
  assert.deepEqual(last().team, BLUE);
  assert.deepEqual(last().entry, { path: "/", switched: true });
});

test("a join that is overtaken by a newer check never mounts", async (t) => {
  const { world } = teamsWorld({ memberships: [RED], storage: new Map([["stage-team:inst:7", "2"]]) });
  const { last, observer } = observe(t, world, "/");
  await tick();
  let release;
  const teams = world.api.teams;
  world.api.teams = () => new Promise((resolve) => { release = resolve; });
  const joining = observer.join(5);
  world.api.teams = teams;
  world.memberships = [RED, BLUE];
  await observer.check(true);
  await tick();
  assert.deepEqual(last().team, RED);
  const generation = last().generation;
  release([RED, BLUE]);
  await joining;
  await tick();
  assert.deepEqual(last().team, RED, "the stale join is discarded");
  assert.equal(last().generation, generation);
});

test("demoting yourself updates this view's role at once without remounting; another tab's team is unaffected", async (t) => {
  const storage = new Map();
  const tabA = teamsWorld({ storage });
  const tabB = teamsWorld({ storage });
  const a = observe(t, tabA.world, "/t/2/team/people");
  const b = observe(t, tabB.world, "/t/5/");
  await tick();
  const red = a.last().session;
  const blue = b.last().session;
  assert.equal(adminScope({ role: "member", instanceAdmin: false, team: a.last().team }).teamAdmin, true);
  tabA.world.memberships = [{ ...RED, role: "member" }, BLUE];
  await a.observer.check();
  assert.equal(a.last().session, red, "same team, same work");
  assert.equal(a.last().team.role, "member");
  assert.equal(adminScope({ role: "member", instanceAdmin: false, team: a.last().team }).teamAdmin, false, "Manage team closes");
  assert.equal(b.last().session, blue);
  assert.deepEqual(b.last().team, BLUE);
  // Removing yourself ends the team's work and explains it; the other membership remains.
  tabA.world.memberships = [BLUE];
  await a.observer.check();
  await tick();
  assert.deepEqual(a.last().step, { kind: "lost", team: { ...RED, role: "member" } });
  assert.deepEqual(a.last().teams.memberships, [BLUE]);
});

/** A native host (desktop) that holds the team selection of its sign-in: every hint and selection is logged. */
function withHost(world, { hint = null, refuse = false } = {}) {
  delete world.platform.sessionLifecycle;
  const listeners = new Set();
  const host = {
    hints: [],
    selects: [],
    refuse,
    generation: 0,
    state: { target: { id: "s-x", name: "X", kind: "remote", url: "https://x.test" }, accountEpoch: 3, viewGeneration: 0 },
    publish(next) {
      host.state = next;
      for (const listener of listeners) listener(next);
    },
    /** The host ends the view (a team-ended stream event): a newer generation the page did not ask for. */
    end() {
      host.generation++;
      host.publish({ ...host.state, viewGeneration: host.generation });
    },
  };
  world.platform.host = {
    connection: { current: () => host.state, subscribe: (listener) => { listeners.add(listener); return () => listeners.delete(listener); } },
    teams: {
      async hint(expect) { host.hints.push(expect); return hint; },
      async select(selection) {
        host.selects.push(selection);
        if (host.refuse) throw new Error("Stage changed the server or account. Try again.");
        host.generation++;
        host.state = { ...host.state, viewGeneration: host.generation };
        return host.generation;
      },
    },
    onNavigate: () => () => {},
  };
  return host;
}

const EXPECT = { targetId: "s-x", targetUrl: "https://x.test", accountEpoch: 3 };

test("a desktop host resumes its saved team after a restart and holds each selection before work mounts", async (t) => {
  const { world } = teamsWorld();
  const host = withHost(world, { hint: 5 });
  const mounted = [];
  const observer = observeAccess(world.api, world.platform, (view) => {
    if (view.kind === "signed_in") mounted.push(host.selects.length);
  }, { location: () => "/" });
  t.after(() => observer.close());
  await tick();
  await tick();
  assert.deepEqual(host.hints, [EXPECT]);
  assert.deepEqual(host.selects, [{ ...EXPECT, team: 5 }]);
  assert.deepEqual(mounted, [1], "the host's view is the team's before its session mounts");

  observer.switchTeam(2);
  await tick();
  await tick();
  assert.deepEqual(host.selects.at(-1), { ...EXPECT, team: 2 });
});

test("choosing, losing or having no team tells the host there is none", async (t) => {
  const { world } = teamsWorld();
  const host = withHost(world);
  const { last, observer } = observe(t, world, "/tasks/15");
  await tick();
  await tick();
  assert.equal(last().step.kind, "choose");
  assert.deepEqual(host.selects, [{ ...EXPECT, team: null }]);
  observer.chooseTeam(2);
  await tick();
  await tick();
  assert.deepEqual(last().team, RED);
  assert.deepEqual(host.selects.map((s) => s.team), [null, 2]);
});

test("a host that refuses a stale selection mounts no work", async (t) => {
  const { world } = teamsWorld({ memberships: [BLUE] });
  withHost(world, { refuse: true });
  const { views, last } = observe(t, world);
  await tick();
  await tick();
  assert.equal(last().kind, "teams");
  assert.equal(last().step.kind, "failed");
  assert.ok(!views.some((v) => v.kind === "signed_in"));
});

test("when the host ends the team view, the page rechecks: a removed team is lost, a kept one is selected again", async (t) => {
  const removed = teamsWorld();
  const host = withHost(removed.world, { hint: 5 });
  const first = observe(t, removed.world);
  await tick();
  await tick();
  const blue = first.last();
  assert.deepEqual(blue.team, BLUE);
  removed.world.memberships = [RED];
  host.end();
  await tick();
  await tick();
  assert.deepEqual(first.last().step, { kind: "lost", team: BLUE });
  assert.equal(host.selects.at(-1).team, null);

  const kept = teamsWorld();
  const again = withHost(kept.world, { hint: 5 });
  const second = observe(t, kept.world);
  await tick();
  await tick();
  const view = second.last();
  again.end();
  await tick();
  await tick();
  assert.equal(second.last().session, view.session, "still a member: the view stays");
  assert.deepEqual(again.selects.map((s) => s.team), [5, 5]);

  // Another target's or account's state belongs to the next mount, not this view.
  const checks = kept.calls.length;
  again.publish({ ...again.state, accountEpoch: 4, viewGeneration: 99 });
  await tick();
  assert.equal(kept.calls.length, checks);
});

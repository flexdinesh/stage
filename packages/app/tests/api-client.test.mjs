import assert from "node:assert/strict";
import { test } from "node:test";
import { ApiError, createApi } from "../src/api/client.ts";
import { createSharedSession } from "../src/lib/sharedSession.ts";
import { fakeApi } from "./fake-transport.mjs";
import { refusedStop, staleImpact, stopFailureText, stopNotice } from "../src/lib/runs.ts";

test("JSON requests send Accept and Content-Type and return the parsed body", async () => {
  let seen;
  const { api } = fakeApi(async (path, init) => {
    seen = { path, init };
    return Response.json({ id: 4, title: "x" });
  });
  assert.deepEqual(await api.createProject({ title: "x", workspaceRoot: "/w" }), { id: 4, title: "x" });
  assert.equal(seen.path, "/projects");
  assert.equal(seen.init.method, "POST");
  assert.equal(seen.init.headers["Accept"], "application/json");
  assert.equal(seen.init.headers["Content-Type"], "application/json");
  assert.deepEqual(JSON.parse(seen.init.body), { title: "x", workspaceRoot: "/w" });
});

test("GET requests carry no body", async () => {
  let seen;
  const { api } = fakeApi(async (path, init) => {
    seen = init;
    return Response.json({ projects: [] });
  });
  await api.projects();
  assert.equal(seen.method, "GET");
  assert.equal(seen.body, undefined);
  assert.equal(seen.headers["Content-Type"], undefined);
});

test("uploads pass FormData through and leave the multipart boundary to the transport", async () => {
  let seen;
  const { api } = fakeApi(async (path, init) => {
    seen = { path, init };
    return Response.json({ id: 9, name: "a.png" });
  });
  const file = new File([new Uint8Array([1, 2, 3])], "a.png", { type: "image/png" });
  await api.uploadImage(file);
  assert.equal(seen.path, "/uploads");
  assert.ok(seen.init.body instanceof FormData);
  assert.equal(seen.init.body.get("file").name, "a.png");
  assert.equal(seen.init.headers["Content-Type"], undefined);
});

test("me reads the acting user from /me", async () => {
  let seen;
  const user = { id: 1, displayName: "Default user", createdAt: "2026-11-22T10:00:00Z" };
  const { api } = fakeApi(async (path, init) => {
    seen = { path, init };
    return Response.json(user);
  });
  assert.deepEqual(await api.me(), user);
  assert.equal(seen.path, "/me");
  assert.equal(seen.init.method, "GET");
});

test("204 endpoints resolve without reading a body", async () => {
  const { api } = fakeApi(async () => new Response(null, { status: 204 }));
  assert.equal(await api.deleteTask(3), undefined);
});

test("errors carry the server's status, message and code", async () => {
  const { api } = fakeApi(async () => Response.json({ error: "task is running", code: "conflict" }, { status: 409, statusText: "Conflict" }));
  await assert.rejects(api.deleteTask(3), (err) => {
    assert.ok(err instanceof ApiError);
    assert.equal(err.status, 409);
    assert.equal(err.message, "task is running");
    assert.equal(err.code, "conflict");
    return true;
  });
});

test("errors without a JSON body fall back to the status line", async () => {
  const { api } = fakeApi(async () => new Response("<html>bad gateway</html>", { status: 502, statusText: "Bad Gateway" }));
  await assert.rejects(api.task(1), (err) => err instanceof ApiError && err.status === 502 && err.message === "502 Bad Gateway" && err.code === null);
});

test("transport failures propagate unchanged", async () => {
  const boom = new TypeError("network down");
  const { api } = fakeApi(async () => {
    throw boom;
  });
  await assert.rejects(api.task(1), (err) => err === boom);
});

test("attachment URLs go through the transport", () => {
  const { api } = fakeApi();
  assert.equal(api.attachmentUrl(12), "asset:/attachments/12");
});

test("launch repair sends structured preview and revision-guarded attach requests", async () => {
 const seen = [];
 const { api } = fakeApi(async (path, init) => {
   seen.push({ path, body: JSON.parse(init.body) });
   return Response.json({});
 });
 const link = "t3code://threads/env/existing";
 await api.previewLaunchLink(4, link);
 await api.attachLaunchLink(4, link, { attempt: 2, revision: 9, environment: "env" });
 assert.deepEqual(seen, [
   { path: "/tasks/4/launch-link/preview", body: { link } },
   { path: "/tasks/4/launch-link", body: { link, attempt: 2, revision: 9, environment: "env" } },
 ]);
});

test("session actions list on the task and dispatch an encoded action with explicit confirmation", async () => {
  const seen = [];
  const actions = [{ id: "inspect/session", target: "session", label: "Inspect session" }];
  const result = { message: "Session inspected." };
  const { api } = fakeApi(async (path, init) => {
    seen.push({
      path,
      method: init.method,
      confirmed: init.headers["Stage-Action-Confirmed"],
      body: init.body === undefined ? undefined : JSON.parse(init.body),
    });
    return Response.json(init.method === "GET" ? actions : result);
  });
  assert.deepEqual(await api.taskActions(17), actions);
  assert.deepEqual(await api.runTaskAction(17, actions[0].id, { detailed: true }, false), result);
  assert.deepEqual(await api.runTaskAction(17, actions[0].id, { detailed: true }, true), result);
  assert.deepEqual(seen, [
    { path: "/tasks/17/actions", method: "GET", confirmed: undefined, body: undefined },
    { path: "/tasks/17/actions/inspect%2Fsession", method: "POST", confirmed: undefined, body: { detailed: true } },
    { path: "/tasks/17/actions/inspect%2Fsession", method: "POST", confirmed: "1", body: { detailed: true } },
  ]);
});

test("session delivery and activity use the task routes and preserve guarded follow-ups", async () => {
  const seen = [];
  const { api } = fakeApi(async (path, init) => {
    seen.push({ path, method: init.method, body: init.body === undefined ? undefined : JSON.parse(init.body) });
    return Response.json({});
  });
  await api.sendMessage(17, "Go ahead", undefined, 3);
  await api.sendMessage(17, "Next", "queue");
  await api.getActivity(17, { limit: 15 });
  assert.deepEqual(seen, [
    { path: "/tasks/17/messages", method: "POST", body: { text: "Go ahead", expectedStateRevision: 3 } },
    { path: "/tasks/17/messages", method: "POST", body: { text: "Next", delivery: "queue" } },
    { path: "/tasks/17/activity?limit=15", method: "GET", body: undefined },
  ]);
});

test("the native queue routes escape the message ID; only edit and move send a body", async () => {
  const seen = [];
  const messages = [{ id: "A/B +?", text: "Continue", delivery: "queue", createdAt: "2026-11-29T02:00:00Z", source: "stage" }];
  const { api } = fakeApi(async (path, init) => {
    seen.push({ path, method: init.method, body: init.body });
    return init.method === "GET" ? Response.json({ messages }) : new Response(null, { status: 204 });
  });
  assert.deepEqual(await api.taskQueue(17, new AbortController().signal), { messages });
  assert.equal(await api.cancelQueuedMessage(17, messages[0].id), undefined);
  assert.equal(await api.steerQueuedMessage(17, messages[0].id), undefined);
  assert.equal(await api.editQueuedMessage(17, messages[0].id, "Revised"), undefined);
  assert.equal(await api.moveQueuedMessage(17, messages[0].id, "C/D"), undefined);
  assert.equal(await api.moveQueuedMessage(17, messages[0].id, null), undefined);
  assert.deepEqual(seen, [
    { path: "/tasks/17/queue", method: "GET", body: undefined },
    { path: "/tasks/17/queue/A%2FB%20%2B%3F", method: "DELETE", body: undefined },
    { path: "/tasks/17/queue/A%2FB%20%2B%3F/steer", method: "POST", body: undefined },
    { path: "/tasks/17/queue/A%2FB%20%2B%3F", method: "PATCH", body: JSON.stringify({ text: "Revised" }) },
    { path: "/tasks/17/queue/A%2FB%20%2B%3F/move", method: "POST", body: JSON.stringify({ before: "C/D" }) },
    { path: "/tasks/17/queue/A%2FB%20%2B%3F/move", method: "POST", body: JSON.stringify({}) },
  ]);
});

test("setAutoComplete PUTs the flag to the connection and returns it", async () => {
  let seen;
  const connection = { id: 2, configured: true, harness: "opencode", autoComplete: true };
  const { api } = fakeApi(async (path, init) => {
    seen = { path, init };
    return Response.json({ connection });
  });
  assert.deepEqual(await api.setAutoComplete(2, true), { connection });
  assert.equal(seen.path, "/connections/2/auto-complete");
  assert.equal(seen.init.method, "PUT");
  assert.deepEqual(JSON.parse(seen.init.body), { autoComplete: true });
});

test("machine routes: list, rename, remove, pairing create/status/revoke", async () => {
  const seen = [];
  const { api } = fakeApi(async (path, init) => {
    seen.push({ path, method: init.method, body: init.body === undefined ? undefined : JSON.parse(init.body) });
    if (init.method === "DELETE") return new Response(null, { status: 204 });
    return Response.json(path === "/machines" ? { machines: [] } : {});
  });
  await api.machines();
  await api.renameMachine(2, "desk");
  await api.setMachineColor(2, "berry");
  await api.setMachineColor(2, "auto");
  await api.setMachineIcon(2, "arch");
  await api.setMachineIcon(2, "auto");
  await api.setMachineUpdatePolicy(2, "auto");
  await api.updateMachine(2);
  await api.updateMachine(2, "0.2.0", true);
  await api.removeMachine(2);
  await api.createPairing("");
  await api.createPairing("laptop");
  await api.removedMachines();
  await api.createPairing("", 3);
  await api.pairingStatus(7);
  await api.revokePairing(7);
  assert.deepEqual(seen, [
    { path: "/machines", method: "GET", body: undefined },
    { path: "/machines/2", method: "PATCH", body: { label: "desk" } },
    { path: "/machines/2", method: "PATCH", body: { color: "berry" } },
    { path: "/machines/2", method: "PATCH", body: { color: "auto" } },
    { path: "/machines/2", method: "PATCH", body: { icon: "arch" } },
    { path: "/machines/2", method: "PATCH", body: { icon: "auto" } },
    { path: "/machines/2", method: "PATCH", body: { updatePolicy: "auto" } },
    { path: "/machines/2/update", method: "POST", body: {} },
    { path: "/machines/2/update", method: "POST", body: { to: "0.2.0", check: true } },
    { path: "/machines/2", method: "DELETE", body: undefined },
    { path: "/machines/pairings", method: "POST", body: {} },
    { path: "/machines/pairings", method: "POST", body: { label: "laptop" } },
    { path: "/machines/removed", method: "GET", body: undefined },
    { path: "/machines/pairings", method: "POST", body: { machineId: 3 } },
    { path: "/machines/pairings/7", method: "GET", body: undefined },
    { path: "/machines/pairings/7", method: "DELETE", body: undefined },
  ]);
});

test("enrollment key routes: list, create, revoke", async () => {
  const seen = [];
  const { api } = fakeApi(async (path, init) => {
    seen.push({ path, method: init.method, body: init.body === undefined ? undefined : JSON.parse(init.body) });
    if (init.method === "DELETE") return new Response(null, { status: 204 });
    return Response.json({ keys: [] });
  });
  await api.enrollmentKeys();
  await api.createEnrollmentKey({});
  await api.createEnrollmentKey({ label: "fleet", maxUses: 3, updatePolicy: "off", expiresAt: "2027-01-01T00:00:00.000Z" });
  await api.revokeEnrollmentKey(4);
  assert.deepEqual(seen, [
    { path: "/machines/enrollment-keys", method: "GET", body: undefined },
    { path: "/machines/enrollment-keys", method: "POST", body: {} },
    { path: "/machines/enrollment-keys", method: "POST", body: { label: "fleet", maxUses: 3, updatePolicy: "off", expiresAt: "2027-01-01T00:00:00.000Z" } },
    { path: "/machines/enrollment-keys/4", method: "DELETE", body: undefined },
  ]);
});

test("createPairing surfaces 409 public_url_required with its code", async () => {
  const { api } = fakeApi(async () => Response.json({ error: "Set STAGE_PUBLIC_URL", code: "public_url_required" }, { status: 409 }));
  await assert.rejects(api.createPairing(""), (err) => err instanceof ApiError && err.status === 409 && err.code === "public_url_required");
});

test("harness setup calls: local routes stay, forMachine drives a remote machine's", async () => {
  const seen = [];
  const { api } = fakeApi(async (path, init) => {
    seen.push(`${init.method} ${path}`);
    return Response.json({ details: { state: "unpaired", t3Url: "u", local: { available: false } }, fields: [], actions: [] });
  });
  await api.harnesses();
  await api.harnessStatus("t3");
  const desk = api.forMachine(2);
  await desk.harnesses();
  await desk.harnessStatus("x");
  await desk.harnessStatus("x", { refresh: true });
  await desk.configureHarness("x", { a: 1 });
  await desk.runHarnessAction("x", "connect local");
  await desk.disconnectHarness("x");
  await desk.runHarnessAction("opencode", "connect-local");
  assert.deepEqual(seen, [
    "GET /harnesses",
    "GET /harnesses/t3/status",
    "GET /machines/2/harnesses",
    "GET /machines/2/harnesses/x/status",
    "GET /machines/2/harnesses/x/status?refresh=1",
    "PUT /machines/2/harnesses/x/settings",
    "POST /machines/2/harnesses/x/actions/connect%20local",
    "DELETE /machines/2/harnesses/x/connection",
    "POST /machines/2/harnesses/opencode/actions/connect-local",
  ]);
});

test("a remote machine that cannot answer surfaces 503 with its code", async () => {
  const { api } = fakeApi(async () => Response.json({ error: "This machine is offline", code: "machine_offline" }, { status: 503 }));
  await assert.rejects(api.forMachine(3).harnessStatus("t3"), (e) => e instanceof ApiError && e.status === 503 && e.code === "machine_offline");
});

test("Teams v1 administration calls name the team in the path and send only their own fields", async () => {
  const seen = [];
  const { api } = fakeApi(async (path, init) => {
    seen.push({ path, method: init.method, body: init.body === undefined ? undefined : JSON.parse(init.body) });
    return init.method === "DELETE" ? new Response(null, { status: 204 }) : Response.json({});
  });
  await api.teamMembers(2);
  await api.setMemberRole(2, 7, "admin");
  await api.removeMember(2, 7);
  await api.teamInvitations(2, 30, 41);
  await api.inviteTeamMember(2, "new@x.test", "member");
  await api.replaceTeamInvite(2, 41);
  await api.revokeTeamInvite(2, 41);
  await api.adminTeams(30);
  await api.createTeam("Blue");
  await api.firstAdminInvitations(9, 30);
  await api.inviteFirstAdmin(9, "lead@x.test");
  await api.replaceFirstAdminInvite(9, 3);
  await api.revokeFirstAdminInvite(9, 3);
  await api.acceptTeamInvite("secret");
  assert.deepEqual(seen, [
    { path: "/teams/2/members", method: "GET", body: undefined },
    { path: "/teams/2/members/7", method: "PATCH", body: { role: "admin" } },
    { path: "/teams/2/members/7", method: "DELETE", body: undefined },
    { path: "/teams/2/invitations?limit=30&beforeId=41", method: "GET", body: undefined },
    { path: "/teams/2/invitations", method: "POST", body: { email: "new@x.test", role: "member" } },
    { path: "/teams/2/invitations/41/replace", method: "POST", body: undefined },
    { path: "/teams/2/invitations/41", method: "DELETE", body: undefined },
    { path: "/admin/teams?limit=30", method: "GET", body: undefined },
    { path: "/admin/teams", method: "POST", body: { name: "Blue" } },
    { path: "/admin/teams/9/first-admin-invitations?limit=30", method: "GET", body: undefined },
    { path: "/admin/teams/9/first-admin-invitations", method: "POST", body: { email: "lead@x.test" } },
    { path: "/admin/teams/9/first-admin-invitations/3/replace", method: "POST", body: undefined },
    { path: "/admin/teams/9/first-admin-invitations/3", method: "DELETE", body: undefined },
    { path: "/auth/invite/accept", method: "POST", body: { token: "secret" } },
  ]);
});

test("the last Team Admin refusal reaches the caller with its code", async () => {
  const { api } = fakeApi(async () => Response.json({ error: "A team needs an active admin.", code: "last_team_admin" }, { status: 409 }));
  await assert.rejects(api.setMemberRole(2, 7, "member"), (err) => err instanceof ApiError && err.status === 409 && err.code === "last_team_admin");
});

function sessionWorld(respond = () => Response.json({})) {
  const requests = [];
  const platform = {
    transport: {
      request: async (path, init) => { requests.push({ path, init }); return respond(path, init); },
      assetUrl: (path) => `/api${path}`,
      subscribe: () => ({ close() {} }),
    },
    links: { stageLink: (path) => path },
    storage: { get: () => null, set() {} },
    attention: { setNeedsInput() {} },
  };
  return { platform, requests };
}

const teamHeader = (request) => new Headers(request.init.headers).get("Stage-Team-Id");

test("a team-bound session leaves the header off team administration and instance routes", async () => {
  const { platform, requests } = sessionWorld();
  const session = createSharedSession(platform, () => {}, () => {}, { id: 2, onDenied() {} });
  const api = createApi(session.platform.transport);
  await api.teamMembers(2);
  await api.inviteTeamMember(2, "x@x.test", "member");
  await api.adminTeams(30);
  await api.firstAdminInvitations(9, 30);
  await api.tasks({});
  assert.deepEqual(requests.map(teamHeader), [null, null, null, null, "2"]);
  session.close();
});

test("an account-only session reaches instance team routes but never a team's members or invitations", async () => {
  const { platform, requests } = sessionWorld();
  const session = createSharedSession(platform, () => {}, () => {}, "account");
  const api = createApi(session.platform.transport);
  await api.adminTeams(30);
  await api.createTeam("Blue");
  await api.firstAdminInvitations(9, 30);
  await api.inviteFirstAdmin(9, "lead@x.test");
  await api.accounts(30);
  await api.invitations(30);
  await assert.rejects(api.teamMembers(2), (err) => err instanceof ApiError && err.code === "team_required");
  await assert.rejects(api.teamInvitations(2, 30), (err) => err instanceof ApiError && err.code === "team_required");
  assert.deepEqual(requests.map((r) => r.path), [
    "/admin/teams?limit=30", "/admin/teams", "/admin/teams/9/first-admin-invitations?limit=30",
    "/admin/teams/9/first-admin-invitations", "/admin/accounts?limit=30", "/admin/invitations?limit=30",
  ]);
  session.close();
});

test("a refused team administration request neither ends the session nor rechecks the active team", async () => {
  let unauthorized = 0;
  let denied = 0;
  const { platform } = sessionWorld(() => Response.json({ error: "no", code: "team_forbidden" }, { status: 403 }));
  const session = createSharedSession(platform, () => unauthorized++, () => {}, { id: 2, onDenied: () => denied++ });
  const api = createApi(session.platform.transport);
  await assert.rejects(api.teamMembers(5));
  await assert.rejects(api.firstAdminInvitations(9, 30), "an activated team closes its first-admin routes");
  assert.equal(unauthorized, 0);
  assert.equal(denied, 0, "another team's refusal says nothing about the active team");
  session.close();
});

test("sharing calls: grants, recipients, share and revoke carry the team header and send only the subject", async () => {
  const { platform, requests } = sessionWorld((path, init) => {
    if (init.method === "PUT") return Response.json({ id: 9, subject: { kind: "team" } }, { status: path.startsWith("/machines") ? 201 : 200 });
    if (init.method === "DELETE") return Response.json({ accessLoss: { teamId: 2, machineId: 4, users: [7], connections: [], affectedRuns: 0, disposition: null } });
    return Response.json({ grants: [], recipients: [] });
  });
  const session = createSharedSession(platform, () => {}, () => {}, { id: 2, onDenied() {} });
  const api = createApi(session.platform.transport);
  await api.grants("machine", 4);
  await api.grantRecipients("connection", 11);
  const added = await api.putGrant("machine", 4, { kind: "team" });
  const existing = await api.putGrant("connection", 11, { kind: "member", userId: 7, displayName: "Bob" });
  const revoked = await api.revokeGrant("connection", 11, 9);
  assert.deepEqual(requests.map((r) => [r.init.method, r.path, teamHeader(r), r.init.body ?? null]), [
    ["GET", "/machines/4/grants", "2", null],
    ["GET", "/connections/11/grants/recipients", "2", null],
    ["PUT", "/machines/4/grants", "2", JSON.stringify({ subject: { kind: "team" } })],
    ["PUT", "/connections/11/grants", "2", JSON.stringify({ subject: { kind: "member", userId: 7 } })],
    ["DELETE", "/connections/11/grants/9", "2", null],
  ]);
  assert.equal(added.created, true);
  assert.equal(existing.created, false, "200 means an identical grant already existed");
  assert.deepEqual(revoked.accessLoss.users, [7]);
  assert.ok(requests.every((r) => !r.path.startsWith("/admin") && !r.path.includes("/accounts")), "never the instance account directory");
  session.close();
});

test("a revocation that needs a run choice keeps its affected run count on the error", async () => {
  const { api } = fakeApi(() => Response.json({ error: "Active runs would lose access.", code: "revocation_disposition_required", affectedRuns: 2 }, { status: 409 }));
  await assert.rejects(api.revokeGrant("machine", 4, 3), (err) =>
    err instanceof ApiError && err.status === 409 && err.code === "revocation_disposition_required" && err.details.affectedRuns === 2);
});

test("minimal machines and connections (grants only) read with their omitted fields empty", async () => {
  const access = { use: false, addConnections: false, share: false, sources: [], owner: { userId: 3, displayName: "Dana" } };
  const { api } = fakeApi((path) => path === "/machines"
    ? Response.json({ machines: [
      { id: 4, label: "studio", kind: "remote", online: false, status: "offline", connections: [{ id: 11, harness: "codex", label: "" }], access },
      { id: 1, label: "server", kind: "local", online: true, status: "online", lastSeenAt: null, version: "v1", os: "linux", cli: "stage", cliInferred: false,
        createdBy: 1, createdAt: "2026-01-01T00:00:00Z", connections: [], build: null, update: null },
    ] })
    : Response.json({ connections: [{ id: 11, machineId: 4, harness: "codex", label: "", active: true, configured: true, retiredAt: null,
      access: { use: true, configure: false, sources: ["connection_member"], owner: { userId: 3, displayName: "Dana" } } }] }));
  const { machines } = await api.machines();
  assert.deepEqual(
    { lastSeenAt: machines[0].lastSeenAt, version: machines[0].version, os: machines[0].os, update: machines[0].update, build: machines[0].build, access: machines[0].access },
    { lastSeenAt: null, version: null, os: null, update: null, build: null, access },
  );
  assert.equal(machines[1].version, "v1", "a full machine passes through unchanged");
  assert.equal(machines[1].access, undefined, "legacy and personal machines carry no access");
  const { connections } = await api.connections();
  assert.deepEqual([connections[0].tasks, connections[0].bindings, connections[0].newTaskConfig, connections[0].forgottenAt, connections[0].autoComplete], [0, 0, null, null, false]);
  assert.equal(connections[0].access.configure, false);
});

test("resume automation posts the reviewed revision; a changed revision rejects with its code and nothing else is sent", async () => {
  const seen = [];
  const { api } = fakeApi(async (path, init) => {
    seen.push({ path, method: init.method, body: JSON.parse(init.body) });
    if (path === "/schedules/3/resume-automation") {
      return Response.json({ error: "automation revision changed", code: "automation_revision_changed" }, { status: 409 });
    }
    return Response.json({ id: 9, automation: { state: "active", revision: 6, canResume: false } });
  });
  const task = await api.resumeTaskAutomation(9, 6);
  assert.equal(task.automation.state, "active");
  await assert.rejects(api.resumeScheduleAutomation(3, 5), (err) => err instanceof ApiError && err.status === 409 && err.code === "automation_revision_changed");
  assert.deepEqual(seen, [
    { path: "/tasks/9/resume-automation", method: "POST", body: { expectedRevision: 6 } },
    { path: "/schedules/3/resume-automation", method: "POST", body: { expectedRevision: 5 } },
  ]);
});

test("a Teams create carries visibility; a duplicate sends none (it copies its source's)", async () => {
  const seen = [];
  const { api } = fakeApi(async (path, init) => {
    seen.push({ path, body: init.body === undefined ? undefined : JSON.parse(init.body) });
    return Response.json({ id: 1 });
  });
  await api.createTree({ title: "T", tasks: [{ taskId: 14 }], visibility: "private" });
  await api.duplicateTask(14, { title: "T", prompt: "", connectionId: null, workspaceId: null });
  assert.equal(seen[0].body.visibility, "private");
  assert.equal("visibility" in seen[1].body, false);
});

test("a team session's push delivery and stream are bound to its team, and a retired view never writes the badge", async () => {
  const { platform, requests } = sessionWorld();
  const badge = [];
  const bound = [];
  const subscribed = [];
  platform.attention = { setNeedsInput: (count) => badge.push(count) };
  platform.transport.subscribe = (path) => { subscribed.push(path); return { close() {} }; };
  const account = { state: async () => "off" };
  platform.notifications = {
    ...account,
    forTeam(teamId, transport) {
      bound.push(teamId);
      return { state: async () => "on", team: teamId, transport };
    },
  };
  const red = createSharedSession(platform, () => {}, () => {}, { id: 2, onDenied() {} });
  assert.deepEqual(bound, [2]);
  assert.equal(red.platform.notifications.team, 2);
  await red.platform.notifications.transport.request("/push/subscriptions/check", { method: "POST" });
  assert.equal(teamHeader(requests.at(-1)), "2", "push binding requests carry the session's team");
  red.platform.transport.subscribe("/notifications/stream", { events: {} });
  assert.deepEqual(subscribed, ["/notifications/stream?teamId=2"]);
  red.platform.attention.setNeedsInput(4);
  const late = red.platform.attention;
  red.retire();
  late.setNeedsInput(9);
  assert.deepEqual(badge, [4, 0], "the retired Red view cannot overwrite the next view's badge");
  const legacy = createSharedSession(platform, () => {}, () => {});
  assert.equal(legacy.platform.notifications, platform.notifications, "pre-Teams views keep the account delivery");
  assert.deepEqual(bound, [2]);
  legacy.retire();
});

test("owner run control reads and stops runs by handle only; refused stops keep their state on the error (#900, #908)", async () => {
  const requests = [];
  const stop = { state: "pending", disposition: "stop", requestedAt: "2026-12-14T10:00:00Z", updatedAt: "2026-12-14T10:00:00Z" };
  const { api } = fakeApi(async (path, init) => {
    requests.push({ path, method: init.method ?? "GET", body: init.body });
    if (path === "/machines/4/runs") return Response.json({ runs: [{ handle: "run_a", connectionId: 7, state: "running", startedAt: null, stop: null }] });
    if (path === "/machines/4/runs/run_a/stop") return Response.json({ handle: "run_a", stop }, { status: 202 });
    if (path === "/machines/4/runs/run_b/stop") return Response.json({ error: "x", code: "stop_failed", stop: { ...stop, state: "failed", errorCode: "harness_error" } }, { status: 502 });
    return Response.json({}, { status: 404 });
  });
  const { runs } = await api.machineRuns(4);
  assert.equal(runs[0].task, undefined, "a hidden run carries no task");
  assert.deepEqual((await api.stopMachineRun(4, "run_a")).stop, stop, "202: pending until the machine confirms");
  await assert.rejects(api.stopMachineRun(4, "run_b"), (err) => {
    assert.equal(refusedStop(err)?.state, "failed");
    assert.equal(stopFailureText(err), "Stop failed: the harness refused it. Try again.");
    return true;
  });
  assert.deepEqual(requests.map((r) => `${r.method} ${r.path}`), ["GET /machines/4/runs", "POST /machines/4/runs/run_a/stop", "POST /machines/4/runs/run_b/stop"]);
  assert.ok(requests.every((r) => !r.path.startsWith("/tasks")), "never a task detail or session read");
});

test("a revocation reads its impact, sends the explicit choice with that impact revision, and a stale one returns the current impact", async () => {
  const sent = [];
  const fresh = { impactRevision: "r2", affectedRuns: 1, runs: [{ handle: "run_a", connectionId: 7 }], accessLoss: { teamId: 2, machineId: 4, users: [9], connections: [{ connectionId: 7, users: [9] }], affectedRuns: 1, disposition: null } };
  const { api } = fakeApi(async (path, init) => {
    sent.push({ path, method: init.method ?? "GET", body: init.body === undefined ? undefined : JSON.parse(init.body) });
    if (path === "/machines/4/grants/3/impact") return Response.json({ ...fresh, impactRevision: "r1", affectedRuns: 2 });
    if (init.body !== undefined && JSON.parse(init.body).impactRevision === "r1") return Response.json({ error: "changed", code: "revocation_impact_stale", ...fresh }, { status: 409 });
    return Response.json({ accessLoss: { ...fresh.accessLoss, disposition: "finish" } });
  });
  const impact = await api.grantImpact("machine", 4, 3);
  assert.equal(impact.affectedRuns, 2);
  let stale = null;
  await assert.rejects(api.revokeGrant("machine", 4, 3, { disposition: "stop", impactRevision: impact.impactRevision }), (err) => {
    stale = staleImpact(err);
    return err instanceof ApiError && err.code === "revocation_impact_stale";
  });
  assert.deepEqual(stale, fresh, "the confirm shows the current impact, not the one it opened with");
  const done = await api.revokeGrant("machine", 4, 3, { disposition: "finish", impactRevision: stale.impactRevision });
  assert.equal(done.accessLoss.disposition, "finish");
  assert.deepEqual(sent.map((r) => [r.method, r.path, r.body]), [
    ["GET", "/machines/4/grants/3/impact", undefined],
    ["DELETE", "/machines/4/grants/3", { disposition: "stop", impactRevision: "r1" }],
    ["DELETE", "/machines/4/grants/3", { disposition: "finish", impactRevision: "r2" }],
  ]);
  const plain = fakeApi(async (path, init) => { sent.push({ path, method: init.method, body: init.body }); return Response.json({ accessLoss: fresh.accessLoss }); });
  await plain.api.revokeGrant("connection", 7, 5);
  assert.equal(sent.at(-1).body, undefined, "no affected runs: no choice sent");
});

test("a pause now carries its persisted stop; pending reads as not confirmed", async () => {
  const sent = [];
  const { api } = fakeApi((path, init) => (sent.push([path, JSON.parse(init.body)]), Response.json({ id: 12, state: "running", stop: { state: "pending", requestedAt: null, updatedAt: null } }, { status: 202 })));
  const got = await api.pauseTask(12, "now");
  assert.deepEqual(sent, [["/tasks/12/pause", { when: "now" }]]);
  assert.equal(got.stop.state, "pending");
  assert.match(stopNotice(got.stop).text, /hasn't confirmed it yet and may be offline/);
});

test("a team switch drops a delayed private response and sends nothing more from the retired view", async () => {
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  const { platform, requests } = sessionWorld(async (path) => {
    if (path === "/tasks/12") {
      await gate;
      return Response.json({ id: 12, finalReply: { text: "SENTINEL-PRIVATE-REPLY-908" }, liveAccess: { read: true, interact: true } });
    }
    return Response.json({});
  });
  const red = createSharedSession(platform, () => {}, () => {}, { id: 2, onDenied() {} });
  const api = createApi(red.platform.transport);
  const late = api.task(12);
  red.retire();
  release();
  await assert.rejects(late, (err) => err.name === "AbortError", "the delayed response never reaches the next team's view");
  const before = requests.length;
  await assert.rejects(api.task(12));
  assert.equal(requests.length, before, "a retired view sends no further request");
  assert.equal(JSON.stringify(red.client.getQueryCache().getAll().map((q) => q.state.data)).includes("SENTINEL"), false, "no private text left in its cache");
});

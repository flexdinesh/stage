import assert from "node:assert/strict";
import { test } from "node:test";
import { ACCESS_BLOCK, CHECKING_ACCESS_BLOCK, NO_HARNESS_BLOCK, accessBlock, accessChanged, autoStartProblem, connectionBlock, launchBlock, launchNotice, launchProblem, lastErrorText, operationReason, readyBlocked, readyTreeStarts, startError, stopWaits } from "../src/lib/launch.ts";
import { ApiError } from "../src/api/client.ts";

const NOW = Date.parse("2026-11-24T04:10:00Z");
const launch = (over = {}) => ({ attempt: 1, revision: 4, phase: "unconfirmed", reason: "", retryAt: null, retryCount: 0, session: null, ...over });

test("launchNotice keeps the checking copy before any check failed", () => {
  const n = launchNotice({ launch: launch(), stateSince: "2026-11-24T04:07:00Z", lastError: null }, "T3", NOW);
  assert.equal(n.title, "Launch unconfirmed");
  assert.equal(n.session, null);
  assert.equal(n.reason, null);
  assert.equal(n.meta, null);
  assert.match(n.body, /checking the existing attempt/);
});

test("launchNotice shows the cause, failed checks and next retry", () => {
  const n = launchNotice({ launch: launch({ reason: "connection reset", retryCount: 3, retryAt: "2026-11-24T04:10:40Z" }), stateSince: "2026-11-24T04:07:00Z", lastError: null }, "T3", NOW);
  assert.equal(n.title, "Launch unconfirmed");
  assert.equal(n.reason, "connection reset");
  assert.equal(n.meta, "3 failed checks · next retry in 40s · started 3m ago");
});

test("launchNotice leads with the session a launch returned but Stage could not record", () => {
  const session = { connectionId: 4, externalSessionId: "thread-1", title: "delete viewed pages", state: "needs_input" };
  const n = launchNotice({ launch: launch({ reason: "constraint failed", retryCount: 1, retryAt: "2026-11-24T04:09:00Z", session }), stateSince: null, lastError: null }, "T3", NOW);
  assert.equal(n.title, "Launched in T3; Stage can't record it");
  assert.equal(n.session, "delete viewed pages · needs input");
  assert.equal(n.reason, "Recording failed: constraint failed");
  assert.equal(n.meta, "1 failed check · retrying now");
  assert.match(n.body, /until Stage records the session/);
});

test("launchNotice names an untitled session by its id", () => {
  const session = { connectionId: 4, externalSessionId: "thread-1", title: "", state: "running" };
  assert.equal(launchNotice({ launch: launch({ session }), stateSince: null, lastError: null }, "T3", NOW).session, "thread-1 · running");
});

test("launchNotice: a claimed launch waiting its turn asks nothing of anyone, one that could not be sent says why", () => {
  const prepared = { launch: launch({ phase: "prepared" }), stateSince: null };
  const waiting = launchNotice({ ...prepared, lastError: null }, "T3", NOW);
  assert.equal(waiting.title, "Launching");
  assert.equal(waiting.waiting, true);
  const failed = launchNotice({ ...prepared, lastError: "T3 is offline." }, "T3", NOW);
  assert.equal(failed.title, "Not sent yet");
  assert.equal(failed.reason, "T3 is offline.");
  assert.equal(failed.waiting, false);
});

const subject = { connectionId: 4, workspaceId: "ws_exact" };
const row = { ...subject, groupProjectId: 8, available: true };
const ctx = (over = {}) => ({
  connection: { active: true, configured: true },
  machine: { kind: "remote", status: "online", label: "desk" },
  live: { tone: "ok", label: "T3 connected" },
  destinations: [row],
  name: "T3 · desk",
  where: "on desk",
  settings: "/machines?connection=7",
  ...over,
});

test("launchBlock allows a saved workspace after its project membership changes", () => {
  assert.equal(launchBlock(subject, ctx()), null);
});

test("launchBlock checks the exact connection and workspace and requires an explicit selection", () => {
  assert.match(launchBlock(subject, ctx({ destinations: [{ ...row, connectionId: 9 }] }))?.reason, /unavailable/);
  assert.match(launchBlock(subject, ctx({ destinations: [{ ...row, workspaceId: "ws_other" }] }))?.reason, /unavailable/);
  assert.match(launchBlock(subject, ctx({ destinations: undefined }))?.reason, /Checking the saved workspace/);
  assert.match(launchBlock(subject, ctx({ destinations: undefined, destinationError: true }))?.reason, /could not check/);
  assert.match(launchBlock({ connectionId: subject.connectionId, bindingId: 42 }, ctx())?.reason, /Choose a workspace/);
});

test("launchBlock refuses a disconnected connection and links to Machines", () => {
  const b = launchBlock(subject, ctx({ connection: { active: true, configured: false } }));
  assert.equal(b?.kind, "disconnected");
  assert.equal(b?.reason, "T3 · desk is disconnected. Connect it to start this task.");
  assert.deepEqual(b?.fix, { label: "Connect in Machines", to: "/machines?connection=7" });
});

test("launchBlock refuses to start while the worker is offline, negotiating, or incompatible", () => {
  const off = launchBlock(subject, ctx({ machine: { kind: "remote", status: "offline", label: "desk" } }));
  assert.equal(off?.kind, "offline");
  assert.equal(off?.reason, "desk is offline. Start this task once it is back.");
  assert.equal(off?.fix, null);
  const negotiating = launchBlock(subject, ctx({ machine: { kind: "remote", status: "negotiating", label: "desk" } }));
  assert.equal(negotiating?.kind, "negotiating");
  assert.equal(negotiating?.fix, null);
  const update = launchBlock(subject, ctx({ machine: { kind: "remote", status: "needs_update", label: "desk", statusReason: "Update Stage on the main machine." } }));
  assert.equal(update?.kind, "needs_update");
  assert.equal(update?.reason, "Update Stage on the main machine.");
  // The local machine always answers.
  assert.equal(launchBlock(subject, ctx({ machine: { kind: "local", status: "offline", label: "here" } })), null);
});

test("launchBlock refuses a harness whose live status is a problem, never one still checking", () => {
  const b = launchBlock(subject, ctx({ live: { tone: "bad", label: "T3 unreachable" } }));
  assert.equal(b?.kind, "unreachable");
  assert.equal(b?.reason, "T3 unreachable on desk, so this task cannot start.");
  assert.equal(launchBlock(subject, ctx({ live: { tone: "need", label: "T3 pairing expired" }, where: "" }))?.reason, "T3 pairing expired, so this task cannot start.");
  assert.equal(launchBlock(subject, ctx({ live: { tone: "idle", label: "Checking T3" } })), null);
  assert.equal(launchBlock(subject, ctx({ live: undefined })), null);
});

test("launchBlock keeps the saved workspace unavailable when another workspace is available", () => {
  const destinations = [{ ...row, available: false, reason: "The saved checkout moved." }, { ...row, workspaceId: "ws_other" }];
  assert.deepEqual(launchBlock(subject, ctx({ destinations })), {
    kind: "unbound", reason: "The saved checkout moved.", fix: null,
  });
});

test("launchBlock checks in order: machine, disconnected, live status, workspace", () => {
  // An offline worker's connection can read not set up after a main server restart: it is offline, not disconnected.
  const all = { connection: { active: true, configured: false }, machine: { kind: "remote", status: "offline", label: "desk" }, live: { tone: "bad", label: "T3 unreachable" }, destinations: [] };
  assert.equal(launchBlock(subject, ctx(all))?.kind, "offline");
  assert.equal(launchBlock(subject, ctx({ ...all, machine: undefined }))?.kind, "disconnected");
  assert.equal(launchBlock(subject, ctx({ ...all, connection: { active: true, configured: true }, machine: undefined }))?.kind, "unreachable");
});

test("launchBlock leaves a replaced or unloaded connection to its own path", () => {
  assert.equal(launchBlock(subject, ctx({ connection: { active: false, configured: false } })), null);
  assert.equal(launchBlock(subject, ctx({ connection: undefined })), null);
});

test("Start, Stop and Send require their own available declaration", () => {
  const capabilities = {
    operations: { launch: { available: true }, stop: { available: false, reason: "Stop this run in its client." } },
  };
  assert.equal(operationReason("launch", capabilities), null);
  assert.equal(operationReason("stop", capabilities), "Stop this run in its client.");
  assert.match(operationReason("send", capabilities), /does not support sending messages/);
  assert.match(operationReason("launch", undefined), /Checking/);
  assert.equal(operationReason("launch", capabilities, new Error("Worker unavailable.")), "Worker unavailable.");
});

test("Stop and Send check connection readiness independently of the task workspace", () => {
  const unbound = ctx({ destinations: [] });
  assert.equal(launchBlock(subject, unbound)?.kind, "unbound");
  assert.equal(connectionBlock(unbound, "stop"), null);
  assert.equal(connectionBlock(unbound, "send"), null);
  const offline = ctx({ machine: { kind: "remote", status: "offline", label: "desk" } });
  assert.equal(connectionBlock(offline, "stop")?.reason, "desk is offline. Stop this task once it is back.");
  assert.equal(connectionBlock(offline, "send")?.reason, "desk is offline. Send messages once it is back.");
});

test("Stop waits for an offline machine instead of being blocked", () => {
  assert.equal(stopWaits({ kind: "remote", status: "offline" }), true);
  assert.equal(stopWaits({ kind: "remote", status: "online" }), false);
  assert.equal(stopWaits({ kind: "remote", status: "needs_update" }), false);
  assert.equal(stopWaits({ kind: "local", status: "offline" }), false);
  assert.equal(stopWaits(undefined), false);
});

const member = (id, fields = {}) => ({
  id, state: "backlog", treeStatus: "open", readiness: "ready", acceptanceId: null, closedAt: null, connectionActive: true, ...fields,
});

test("Start ready targets only launchable members of a mixed tree, in ID order", () => {
  const blocked = { kind: "operation", reason: "Read-only harness.", fix: null };
  const ready = readyTreeStarts([
    member(5), member(3), member(4), member(2, { prompt: " " }), member(1, { readiness: "blocked" }),
  ], (task) => task.id === 3 ? blocked : null);
  assert.deepEqual(ready.tasks.map((task) => task.id), [2, 4, 5], "a blank-prompt member starts with its title");
  assert.equal(ready.readyCount, 4);
  assert.equal(ready.firstBlock, blocked);
});

test("launchBlock: a task with no harness yet points to Edit for a harness and workspace", () => {
  const b = launchBlock({ connectionId: null }, ctx());
  assert.equal(b, NO_HARNESS_BLOCK);
  assert.equal(b?.reason, "Choose a harness and workspace in Edit before starting.");
  assert.equal(b?.fix, null);
});

test("readyBlocked: a blocked ready task reads backlog, but one with no harness yet stays ready for an agent to claim", () => {
  const block = { kind: "unreachable", reason: "T3 is offline.", fix: null };
  assert.equal(readyBlocked({ connectionId: 4 }, block), true);
  assert.equal(readyBlocked({ connectionId: 4 }, null), false);
  assert.equal(readyBlocked({ connectionId: null }, NO_HARNESS_BLOCK), false);
});

const harnessGate = (task) => task.connectionId === null ? NO_HARNESS_BLOCK : null;

test("readyTreeStarts leaves out a ready member with no harness yet and names why", () => {
  const none = member(2, { connectionId: null, harness: null, connectionActive: false });
  const ready = readyTreeStarts([member(1, { connectionId: 4, harness: "t3" }), none], harnessGate);
  assert.deepEqual(ready.tasks.map((task) => task.id), [1]);
  assert.equal(ready.readyCount, 2);
  assert.equal(ready.firstBlock?.reason, "Choose a harness and workspace in Edit before starting.");
});

// Teams v1 destination access (docs/api/shared-work.md#starts, #898).
const access = (over = {}) => ({ teams: true, usable: () => true, ...over });

test("accessBlock: the server's startEligibility decides on Teams; legacy servers are never blocked by access", () => {
  const denied = { connectionId: 4, workspaceId: "ws", startEligibility: { allowed: false, reason: "destination_unavailable" } };
  assert.equal(accessBlock(denied, access()), ACCESS_BLOCK, "a hint of no access blocks even when the connection looks usable");
  assert.equal(accessBlock(denied, { teams: false, usable: undefined }), null, "legacy and personal servers keep their own checks");
  assert.equal(accessBlock({ ...denied, startEligibility: { allowed: true } }, access({ usable: () => false })), null);
  // A missing destination is left to the connection and workspace checks, which say what to choose.
  assert.equal(accessBlock({ ...denied, startEligibility: { allowed: false, reason: "destination_required" } }, access()), null);
  assert.equal(accessBlock({ connectionId: null, startEligibility: { allowed: false, reason: "destination_required" } }, access()), null);
  assert.match(ACCESS_BLOCK.reason, /don't have access/);
  assert.doesNotMatch(ACCESS_BLOCK.reason, /machine|#\d/, "never names the destination it hides");
});

test("accessBlock: without a hint, a destination missing from the caller's connections is unavailable, unknown while they load", () => {
  const bare = { connectionId: 7, workspaceId: "ws" };
  assert.equal(accessBlock(bare, access({ usable: undefined })), CHECKING_ACCESS_BLOCK, "an uncertain launch stays disabled");
  assert.equal(accessBlock(bare, access({ usable: (id) => id !== 7 })), ACCESS_BLOCK);
  assert.equal(accessBlock(bare, access({ usable: (id) => id === 7 })), null, "connection-only access is enough to start");
});

test("an access block leaves ready work ready: an agent (or a member with access) can still take it", () => {
  assert.equal(readyBlocked({ connectionId: 4 }, ACCESS_BLOCK), false);
  assert.equal(readyBlocked({ connectionId: 4 }, CHECKING_ACCESS_BLOCK), false);
});

const onlyConnectionOne = (task) => accessBlock(task, access({ usable: (id) => id === 1 }));

test("Start ready of a mixed tree skips members the caller can't start, keeping order, and sends none of them", () => {
  const ready = readyTreeStarts([
    member(9, { connectionId: 2 }),
    member(4, { connectionId: 1, startEligibility: { allowed: true } }),
    member(6, { connectionId: 1, startEligibility: { allowed: false, reason: "destination_unavailable" } }),
    member(2, { connectionId: 1 }),
  ], onlyConnectionOne);
  assert.deepEqual(ready.tasks.map((t) => t.id), [2, 4], "only these are sent to start, in ID order");
  assert.equal(ready.readyCount, 4);
  assert.equal(ready.firstBlock, ACCESS_BLOCK);
});

test("a refused start is authoritative: destination_unavailable reads plainly and asks for an access refresh", () => {
  const refused = new ApiError(403, "destination unavailable", "destination_unavailable");
  const mapped = startError(refused);
  assert.ok(mapped instanceof Error);
  assert.match(mapped.message, /no longer have access/);
  assert.match(mapped.message, /Nothing started/);
  assert.equal(accessChanged(refused), true);
  const other = new ApiError(409, "launch in progress", "launch_in_progress");
  assert.equal(startError(other), other, "other errors pass through");
  assert.equal(accessChanged(other), false);
});

test("a Start that only waits for a check is no problem to report, and its task still reads ready", () => {
  const checking = launchBlock(subject, ctx({ destinations: undefined }));
  assert.notEqual(checking, null);
  assert.equal(launchProblem(checking), null);
  assert.equal(launchProblem(CHECKING_ACCESS_BLOCK), null);
  assert.equal(readyBlocked(subject, checking), false);
  const failed = launchBlock(subject, ctx({ destinations: undefined, destinationError: true }));
  assert.equal(launchProblem(failed), failed);
  assert.equal(readyBlocked(subject, failed), true);
});

test("autoStartProblem says why and when, unless the live gate already does", () => {
  const block = { code: "invalid_config", reason: "model x is unavailable", since: "2026-11-24T04:00:00Z", retryAt: "2026-11-24T04:12:00Z" };
  const task = { launchBlock: block, lastError: null };
  assert.equal(autoStartProblem(task, null, NOW), "Automatic start blocked: model x is unavailable. Stage tries again in 2m.");
  assert.equal(autoStartProblem(task, NO_HARNESS_BLOCK, NOW), null);
  assert.equal(autoStartProblem({ launchBlock: null }, null, NOW), null);
  const held = { launchBlock: { ...block, retryAt: null }, lastError: block.reason };
  assert.match(autoStartProblem(held, null, NOW), /won't retry/);
  assert.equal(lastErrorText(held), null, "a held run's last error is not printed twice");
  assert.equal(lastErrorText({ ...task, lastError: "launch rejected" }), "launch rejected");
});

test("autoStartProblem says an Auto task waits its turn, without a retry time", () => {
  const block = { code: "machines_busy", reason: "All machines are busy (studio: 5 of 5 runs).", retryAt: "2026-11-24T04:12:00Z" };
  assert.equal(autoStartProblem({ launchBlock: block }, null, NOW), "All machines are busy (studio: 5 of 5 runs). Stage starts it when a machine is free.");
});

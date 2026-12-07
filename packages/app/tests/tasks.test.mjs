import assert from "node:assert/strict";
import { test } from "node:test";
import { fakeApi } from "./fake-transport.mjs";
import { TASK_STATUSES } from "../src/api/types.ts";
import { canStart, canStop, heldForReview, isFullyEditable, isWaiting, notStarted, openStatus, sessionActivityMeta, statusChip, waitTarget } from "../src/lib/tasks.ts";

const task = (id, extra = {}) => ({
  acceptanceId: null, treeStatus: null, id, title: `t${id}`, state: "backlog", status: "backlog", sessionActivity: null, readiness: null, needs: [], ...extra,
});

test("only backlog work is fully editable", () => {
  assert.equal(isFullyEditable(task(1)), true);
  assert.equal(isFullyEditable(task(1, { state: "failed" })), false);
});

test("a task waits only while blocked on its needs", () => {
  assert.equal(isWaiting(task(1, { needs: [3], readiness: "blocked" })), true);
  // Ready (needs completed, manual) or outside a tree: not waiting.
  assert.equal(isWaiting(task(1, { needs: [3], readiness: "ready" })), false);
  assert.equal(isWaiting(task(1)), false);
  assert.equal(isWaiting(task(1, { state: "running", needs: [3] })), false);
});

test("wait target lists the needs", () => {
  assert.equal(waitTarget(task(1, { needs: [12] })), "#12");
  assert.equal(waitTarget(task(1, { needs: [3, 5] })), "#3, #5");
  assert.equal(waitTarget(task(1)), "");
});

test("start is offered for startable states, blocked excluded", () => {
  assert.equal(canStart(task(1)), true);
  assert.equal(canStart(task(1, { needs: [3], readiness: "blocked" })), false);
  assert.equal(canStart(task(1, { state: "failed" })), true);
  assert.equal(canStart(task(1, { state: "running" })), false);
});

test("a blank prompt does not block start: Stage sends the title", () => {
  assert.equal(canStart(task(1, { prompt: "" })), true);
  assert.equal(canStart(task(1, { prompt: "  \n" })), true);
});

test("HTTP contract: needs and trees calls", async () => {
  const calls = [];
  const { api } = fakeApi(async (path, options) => {
    calls.push({ path: new URL(path, "http://stage.test").pathname + new URL(path, "http://stage.test").search, method: options.method ?? "GET", body: options.body === undefined ? undefined : JSON.parse(options.body) });
    return Response.json({});
  });
  await api.setNeeds(7, [3, 5]);
  await api.trees({ status: "all", project: 2 });
  await api.createTree({ title: "T", tasks: [{ taskId: 3 }, { taskId: 7, needs: [3] }] });
  await api.updateTree(4, { runBy: "agent" });
  await api.addToTree(4, 9);
  await api.addToTree(4, 9, [7]);
  await api.startTree(4);
  await api.updateTree(4, { status: "done" });
  await api.deleteTree(4);
  await api.dissolveTree(5);
  await api.archiveTask(7);
  await api.unarchiveTask(7);
  await api.tasks({ project: 2, closed: "true" });
  await api.claimTask(7);
  await api.reportTask(7, { state: "done", summary: "Shipped", prUrl: "https://x/pr/1", complete: true, requestId: "r1" });
  await api.releaseTask(7);
  assert.deepEqual(calls, [
    { path: "/tasks/7/needs", method: "PUT", body: { needs: [3, 5] } },
    { path: "/trees?status=all&project=2", method: "GET", body: undefined },
    { path: "/trees", method: "POST", body: { title: "T", tasks: [{ taskId: 3 }, { taskId: 7, needs: [3] }] } },
    { path: "/trees/4", method: "PATCH", body: { runBy: "agent" } },
    { path: "/trees/4/tasks", method: "POST", body: { taskId: 9 } },
    { path: "/trees/4/tasks", method: "POST", body: { taskId: 9, needs: [7] } },
    { path: "/trees/4/start", method: "POST", body: undefined },
    { path: "/trees/4", method: "PATCH", body: { status: "done" } },
    { path: "/trees/4", method: "DELETE", body: undefined },
    { path: "/trees/5/dissolve", method: "POST", body: undefined },
    { path: "/tasks/7/archive", method: "POST", body: undefined },
    { path: "/tasks/7/unarchive", method: "POST", body: undefined },
    { path: "/tasks?project=2&closed=true", method: "GET", body: undefined },
    { path: "/tasks/7/claim", method: "POST", body: undefined },
    { path: "/tasks/7/report", method: "POST", body: { state: "done", summary: "Shipped", prUrl: "https://x/pr/1", complete: true, requestId: "r1" } },
    { path: "/tasks/7/release", method: "POST", body: undefined },
  ]);
});

test("a task shows exactly one chip: its server-derived status", () => {
  for (const status of TASK_STATUSES) assert.equal(statusChip(task(1, { status })), status, status);
});

test("a completed task whose session went on still shows only completed", () => {
  for (const sessionActivity of ["active", "needs_input"]) {
    assert.equal(statusChip(task(1, { state: "done", status: "completed", acceptanceId: 9, sessionActivity })), "completed", sessionActivity);
  }
});

test("stop is never offered for agent-run work: Stage follows no session of it", () => {
  const live = { connectionActive: true, externalSessionId: "s1", state: "running" };
  assert.equal(canStop(task(1, { ...live, agentRun: null })), true);
  assert.equal(canStop(task(1, { ...live, agentRun: { active: true, tookOver: true } })), false);
  // A run that ended (reported) no longer holds the session back.
  assert.equal(canStop(task(1, { ...live, agentRun: { active: false, tookOver: true } })), true);
});

test("a ready task its connection cannot launch reads backlog; other statuses stay", () => {
  assert.equal(statusChip(task(1, { status: "ready" }), { blocked: true }), "backlog");
  assert.equal(statusChip(task(1, { status: "ready" }), { blocked: false }), "ready");
  for (const status of TASK_STATUSES.filter((s) => s !== "ready")) assert.equal(statusChip(task(1, { status }), { blocked: true }), status, status);
});

test("openStatus derives an open task's status as the server does", () => {
  assert.equal(openStatus({ state: "done", readiness: null }), "to_review");
  assert.equal(openStatus({ state: "backlog", readiness: "ready" }), "ready");
  assert.equal(openStatus({ state: "backlog", readiness: "blocked" }), "blocked");
  assert.equal(openStatus({ state: "backlog", readiness: null }), "backlog");
  for (const state of ["launching", "running", "needs_input", "failed", "interrupted", "cancelled"]) assert.equal(openStatus({ state, readiness: null }), state);
});

test("a completed task's session activity is neutral row meta", () => {
  assert.equal(sessionActivityMeta({ sessionActivity: "active" }), "session active");
  assert.equal(sessionActivityMeta({ sessionActivity: "needs_input" }), "session needs input");
  assert.equal(sessionActivityMeta({ sessionActivity: null }), null);
});

test("a finished run is held for review only while uncompleted under a required policy", () => {
  const held = { state: "done", acceptanceId: null, effectiveReview: "required" };
  assert.equal(heldForReview(held), true);
  assert.equal(heldForReview({ ...held, effectiveReview: "optional" }), false);
  assert.equal(heldForReview({ ...held, acceptanceId: 4 }), false);
  for (const state of ["backlog", "running", "needs_input", "failed", "interrupted", "cancelled"]) {
    assert.equal(heldForReview({ ...held, state }), false, state);
  }
});

test("only work not started draws a hollow marker", () => {
  const hollow = TASK_STATUSES.filter(notStarted);
  assert.deepEqual(hollow.toSorted(), ["backlog", "blocked"]);
});

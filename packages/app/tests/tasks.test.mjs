import assert from "node:assert/strict";
import { test } from "node:test";
import { fakeApi } from "./fake-transport.mjs";
import { TASK_STATES, TASK_STATUSES } from "../src/api/types.ts";
import {
  canStart,
  canPause,
  canResume,
  canStop,
  closeBlock,
  heldForReview,
  isFullyEditable,
  isLive,
  isLiveState,
  isWaiting,
  notStarted,
  openStatus,
  outcomeAt,
  outcomeProvenance,
  sessionActivityMeta,
  statusChip,
  statusTag,
  waitTarget,
} from "../src/lib/tasks.ts";

const task = (id, extra = {}) => ({
  acceptanceId: null, closedAt: null, closedBy: null, closeReason: null, closedWithTree: false, completedBy: null, closedNeeds: [],
  treeStatus: null, id, title: `t${id}`, state: "backlog", status: "backlog", sessionActivity: null, readiness: null, needs: [], ...extra,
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
  assert.equal(canStart(task(1, { state: "failed", status: "closed", closedAt: "2026-12-09T10:00:00Z" })), false, "a closed task refuses Start");
  assert.equal(canStart(task(1, { treeStatus: "closed" })), false, "a finished tree starts nothing");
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
  await api.startTree(4, [3, 7]);
  await api.completeTree(4, { requestId: "c1", reason: "shipped" });
  await api.closeTree(4, { requestId: "c2" });
  await api.reopenTree(4);
  await api.archiveTree(4);
  await api.unarchiveTree(4);
  await api.closeTask(7, { requestId: "c3", reason: "superseded" });
  await api.reopenTask(7, { requestId: "c4" });
  await api.deleteTree(4);
  await api.dissolveTree(5);
  await api.archiveTask(7);
  await api.unarchiveTask(7);
  await api.tasks({ project: 2, finished: "true" });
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
    { path: "/trees/4/start", method: "POST", body: { taskIds: [3, 7] } },
    { path: "/trees/4/complete", method: "POST", body: { requestId: "c1", reason: "shipped" } },
    { path: "/trees/4/close", method: "POST", body: { requestId: "c2" } },
    { path: "/trees/4/reopen", method: "POST", body: {} },
    { path: "/trees/4/archive", method: "POST", body: {} },
    { path: "/trees/4/unarchive", method: "POST", body: {} },
    { path: "/tasks/7/close", method: "POST", body: { requestId: "c3", reason: "superseded" } },
    { path: "/tasks/7/reopen", method: "POST", body: { requestId: "c4" } },
    { path: "/trees/4", method: "DELETE", body: undefined },
    { path: "/trees/5/dissolve", method: "POST", body: undefined },
    { path: "/tasks/7/archive", method: "POST", body: undefined },
    { path: "/tasks/7/unarchive", method: "POST", body: undefined },
    { path: "/tasks?project=2&finished=true", method: "GET", body: undefined },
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

test("eight statuses: readiness and the execution state's detail are tags, not statuses", () => {
  assert.deepEqual([...TASK_STATUSES], ["backlog", "running", "needs_input", "to_review", "failed", "paused", "completed", "closed"]);
});

const paused = { when: "now", by: "user", requestedAt: "2026-12-09T10:00:00Z", pausedAt: "2026-12-09T10:00:00Z", withTree: false };
const pausing = { ...paused, pausedAt: null };

test("a paused task resumes or restarts; in a paused tree it waits for the tree", () => {
  const live = { connectionActive: true, externalSessionId: "s1", agentRun: null };
  for (const state of ["done", "interrupted"]) {
    const t = task(1, { ...live, state, status: "paused", pause: paused });
    assert.deepEqual([canResume(t), canStart(t), canPause(t)], [true, true, false], state);
    const held = { ...t, treePaused: true };
    assert.deepEqual([canResume(held), canStart(held)], [false, false], state);
  }
  assert.equal(canStart(task(1, { state: "done", status: "to_review" })), false, "a finished run is reviewed, not restarted");
  assert.equal(canStart(task(1, { treePaused: true })), false, "a paused tree starts nothing");
  assert.equal(canPause(task(1, { ...live, state: "running" })), true);
  assert.equal(canPause(task(1, { ...live, state: "running", acceptanceId: 4 })), false, "a completed task's follow-up turn is not its run");
});

test("the tag says when a pause takes effect and what a paused tree's resume does", () => {
  assert.equal(statusTag(task(1, { status: "running", state: "running", pause: { ...pausing, when: "turn" } })), "pauses after this turn");
  assert.equal(statusTag(task(1, { status: "running", state: "running", pause: pausing })), "interrupting");
  assert.equal(statusTag(task(1, { status: "paused", state: "done", pause: paused })), null);
  assert.equal(statusTag(task(1, { status: "paused", state: "done", treePaused: true, pause: { ...paused, withTree: true } })), "continues on resume");
  assert.equal(statusTag(task(1, { status: "paused", state: "done", treePaused: true, pause: paused })), null, "paused on its own: the tree's resume leaves it");
  const member = { treePaused: true, needs: [3], runBy: "stage", connectionId: 4 };
  assert.equal(statusTag(task(1, member)), "starts on resume");
  assert.equal(statusTag(task(1, { ...member, runBy: "agent", readiness: "ready" })), "ready on resume");
  assert.equal(statusTag(task(1, { ...member, readiness: "blocked" })), "blocked");
});

test("the tag beside a chip carries readiness, launching and how a failed run ended", () => {
  assert.equal(statusTag(task(1, { readiness: "ready" })), "ready");
  assert.equal(statusTag(task(1, { readiness: "blocked", needs: [3] })), "blocked");
  assert.equal(statusTag(task(1)), null);
  assert.equal(statusTag(task(1, { status: "running", state: "launching" })), "launching");
  assert.equal(statusTag(task(1, { status: "running", state: "running" })), null);
  assert.equal(statusTag(task(1, { status: "failed", state: "interrupted" })), "interrupted");
  assert.equal(statusTag(task(1, { status: "failed", state: "cancelled" })), "cancelled");
  assert.equal(statusTag(task(1, { status: "failed", state: "failed" })), null);
  for (const status of ["needs_input", "to_review", "completed", "closed"]) assert.equal(statusTag(task(1, { status, readiness: "ready" })), null, status);
});

test("a closed need keeps its dependent blocked and the tag names it", () => {
  assert.equal(statusTag(task(1, { readiness: "blocked", needs: [4], closedNeeds: [4] })), "blocked · need #4 closed");
  assert.equal(statusTag(task(1, { readiness: "blocked", needs: [3, 5], closedNeeds: [3, 5] })), "blocked · needs #3, #5 closed");
});

test("a ready task its connection cannot launch carries no ready tag", () => {
  assert.equal(statusTag(task(1, { readiness: "ready" }), { blocked: true }), null);
  assert.equal(statusTag(task(1, { readiness: "blocked" }), { blocked: true }), "blocked");
});

test("openStatus derives an open task's status from its execution state as the server does", () => {
  assert.equal(openStatus({ state: "done" }), "to_review");
  assert.equal(openStatus({ state: "backlog" }), "backlog");
  assert.equal(openStatus({ state: "needs_input" }), "needs_input");
  for (const state of ["launching", "running"]) assert.equal(openStatus({ state }), "running", state);
  for (const state of ["failed", "interrupted", "cancelled"]) assert.equal(openStatus({ state }), "failed", state);
});

test("close is refused while it runs or waits, and for completed work", () => {
  assert.equal(closeBlock(task(1)), null);
  assert.equal(closeBlock(task(1, { state: "failed" })), null);
  assert.equal(closeBlock(task(1, { state: "done" })), null);
  for (const state of ["launching", "running", "needs_input"]) assert.match(closeBlock(task(1, { state })) ?? "", /^Pause it first/, state);
  assert.match(closeBlock(task(1, { acceptanceId: 3 })) ?? "", /^Reopen it first/);
  assert.equal(closeBlock(task(1, { closedAt: "2026-12-09T10:00:00Z" })), "Already closed.");
});

test("the provenance line names who finished it, the reason, or that it closed with its tree", () => {
  assert.equal(outcomeProvenance(task(1)), null);
  assert.equal(outcomeProvenance(task(1, { status: "completed", completedBy: "agent" })), "completed by agent");
  assert.equal(outcomeProvenance(task(1, { status: "completed", completedBy: "system" })), "completed by Stage");
  assert.equal(outcomeProvenance(task(1, { status: "closed", closedBy: "user", closeReason: "superseded by #9" })), 'closed by you · "superseded by #9"');
  assert.equal(outcomeProvenance(task(1, { status: "closed", closedBy: "agent", closeReason: "  " })), "closed by agent");
  assert.equal(outcomeProvenance(task(1, { status: "closed", closedBy: "system", closedWithTree: true })), "closed with tree");
});

test("a task's outcome time is its acceptance, else its close", () => {
  assert.equal(outcomeAt(task(1)), null);
  assert.equal(outcomeAt(task(1, { completedAt: "2026-12-08T10:00:00Z" })), "2026-12-08T10:00:00Z");
  assert.equal(outcomeAt(task(1, { closedAt: "2026-12-09T10:00:00Z" })), "2026-12-09T10:00:00Z");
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
  assert.deepEqual(hollow, ["backlog"]);
});

test("only running work (launching included) is live", () => {
  assert.deepEqual(TASK_STATUSES.filter(isLive), ["running"]);
  // A launch not yet confirmed carries the running status, so it is live too.
  assert.equal(isLive(statusChip(task(1, { state: "launching", status: "running" }))), true);
  assert.equal(isLive(statusChip(task(1, { state: "done", status: "to_review" }))), false);
  assert.equal(isLive(statusChip(task(1, { state: "needs_input", status: "needs_input" }))), false);
  // A bare execution state (a notification, a session link) agrees with the status.
  assert.deepEqual(TASK_STATES.filter(isLiveState), ["launching", "running"]);
});

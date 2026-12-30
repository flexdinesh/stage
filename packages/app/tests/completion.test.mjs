import assert from "node:assert/strict";
import { test } from "node:test";
import { autoCompletedMeta, autoStarts, provenanceText, startsText, stateMoves, stateSummary } from "../src/lib/completion.ts";

const dep = (taskId, claimed, runBy) => ({ taskId, title: `t${taskId}`, claimed, runBy });
const preview = { dependents: [dep(12, false, "stage"), dep(13, false, "agent"), dep(14, true, "stage"), dep(15, false, "agent"), dep(16, false, "stage")] };

test("autoStarts lists unclaimed dependents run by Stage while the tree is open or absent", () => {
  assert.deepEqual(autoStarts(preview, { treeStatus: "open" }).map((d) => d.taskId), [12, 16]);
  assert.deepEqual(autoStarts(preview, { treeStatus: null }).map((d) => d.taskId), [12, 16]);
});

test("autoStarts is empty when the tree is completed or closed, or nothing is run by Stage", () => {
  assert.deepEqual(autoStarts(preview, { treeStatus: "completed" }), []);
  assert.deepEqual(autoStarts(preview, { treeStatus: "closed" }), []);
  assert.deepEqual(autoStarts({ dependents: [dep(13, false, "manual")] }, { treeStatus: "open" }), []);
});

test("startsText names each started task once", () => {
  assert.equal(startsText([]), "");
  assert.equal(startsText([{ taskId: 12 }]), "Starts #12");
  assert.equal(startsText([{ taskId: 12 }, { taskId: 13 }, { taskId: 12 }]), "Starts #12, #13");
});

// Closure copy comes from the task's harness descriptor (GET /harnesses), never from a harness list in the app.
const settles = { closures: [{ signal: "settled", provenance: "harness_settled", setting: "", completed: "Completed automatically: settled in Box.", via: "via Box settle" }] };
const archives = { closures: [{ signal: "archived", provenance: "harness_archived", setting: "", completed: "Completed automatically: archived in Crate.", via: "via Crate archive" }] };

test("provenanceText describes how the result was accepted", () => {
  assert.match(provenanceText("user"), /^Completed in Stage\./);
  assert.match(provenanceText("historical_settlement"), /^Migrated from historical T3 settlement\./);
  assert.equal(provenanceText("harness_settled", settles), "Completed automatically: settled in Box.");
  assert.equal(provenanceText("harness_archived", archives), "Completed automatically: archived in Crate.");
  // A descriptor that does not declare the closure (or none loaded yet) reads generically.
  assert.match(provenanceText("harness_archived", settles), /^Completed automatically when its harness closed the session\./);
  assert.match(provenanceText("harness_settled"), /^Completed automatically when its harness closed the session\./);
});

test("a new provenance uses its declared copy or the generic fallback", () => {
  const provenance = "harness_published";
  const descriptor = { closures: [{ provenance, signal: "published", setting: "", completed: "Completed when published.", via: "via publish" }] };
  assert.equal(provenanceText(provenance, descriptor), "Completed when published.");
  assert.equal(autoCompletedMeta(provenance, descriptor), "via publish");
  assert.equal(provenanceText(provenance, settles), "Completed automatically when its harness closed the session. This result stays unchanged when execution continues.");
  assert.equal(autoCompletedMeta(provenance, settles), "via harness");
});

test("autoCompletedMeta labels inferred completions only", () => {
  assert.equal(autoCompletedMeta("harness_settled", settles), "via Box settle");
  assert.equal(autoCompletedMeta("harness_archived", archives), "via Crate archive");
  assert.equal(autoCompletedMeta("harness_archived"), "via harness");
  assert.equal(autoCompletedMeta("user", settles), null);
  assert.equal(autoCompletedMeta("historical_settlement", settles), null);
  assert.equal(autoCompletedMeta(null), null);
});

const st = (extra = {}) => ({
  state: "backlog", readiness: null, acceptanceId: null, closedAt: null, closedNeeds: [], sessionActivity: null, needs: [], completedAt: null, finishedAt: null,
  completionProvenance: null, treeId: null, treeStatus: null, runBy: "stage", archivedAt: null, ...extra,
});
const NOW = Date.parse("2026-11-20T12:00:00Z");
const HOUR_AGO = "2026-11-20T11:00:00Z";

const REPORT = { kind: "report", to: "completed", detail: "finished elsewhere", disabled: false };
const CLOSE = { kind: "close", to: "closed", detail: "will not be done", disabled: false };
const CLOSE_STOP = { kind: "close", to: "closed", detail: "pause it first", disabled: true };
const CLOSE_RELEASE = { kind: "close", to: "closed", detail: "release it first", disabled: true };
const DISCARD = { kind: "discard", to: "backlog", detail: "discard this run", disabled: false };
const STOP_DISCARD = { kind: "discard", to: "backlog", detail: "stop and discard this run", disabled: false };
const claim = { active: true, actor: "agent", sessionTitle: null, claimedAt: HOUR_AGO, reportedAt: HOUR_AGO, staleAt: null, tookOver: false };

test("stateMoves offers Completed and Closed for open work, with what each means", () => {
  assert.deepEqual(stateMoves(st()), [{ kind: "complete", to: "completed", detail: "accept without a run", disabled: false }, CLOSE]);
  assert.equal(stateMoves(st({ readiness: "ready", needs: [3] }))[0].detail, "accept without a run");
  assert.deepEqual(stateMoves(st({ state: "done" })), [{ kind: "complete", to: "completed", detail: "review, then accept", disabled: false }, CLOSE, DISCARD]);
});

test("stateMoves offers accepting an ended run, reporting it finished elsewhere, or closing it", () => {
  for (const state of ["failed", "interrupted", "cancelled"]) {
    assert.deepEqual(stateMoves(st({ state })), [{ kind: "complete", to: "completed", detail: "accept as it ended", disabled: false }, REPORT, CLOSE, DISCARD], state);
  }
  assert.deepEqual(stateMoves(st({ state: "failed", treeId: 1, treeStatus: "closed" })).map((m) => m.kind), ["complete", "close", "discard"], "a finished tree refuses takeovers");
});

test("stateMoves completes running, waiting and agent-run work only by a report, and closes it only once paused", () => {
  for (const state of ["running", "needs_input"]) assert.deepEqual(stateMoves(st({ state })), [REPORT, CLOSE_STOP, STOP_DISCARD], state);
  assert.deepEqual(stateMoves(st({ state: "backlog", agentRun: claim })), [REPORT, CLOSE_RELEASE]);
  assert.deepEqual(stateMoves(st({ state: "running", agentRun: claim, treeId: 1, treeStatus: "closed" })), [REPORT, CLOSE_RELEASE], "a claim reports in any tree");
});

test("stateMoves disables Completed and Closed while execution is active and no report can take it over", () => {
  const disabled = [{ kind: "complete", to: "completed", detail: "pause it first", disabled: true }, CLOSE_STOP];
  assert.deepEqual(stateMoves(st({ state: "launching" })), disabled);
  assert.deepEqual(stateMoves(st({ state: "running", treeId: 1, treeStatus: "closed" })), [...disabled, STOP_DISCARD]);
});

const discards = (extra) => stateMoves(st(extra)).some((m) => m.kind === "discard");

test("stateMoves offers discarding a run only for work that ran, is not completed and no agent holds", () => {
  for (const state of ["done", "failed", "interrupted", "cancelled", "running", "needs_input"]) assert.ok(discards({ state }), state);
  assert.ok(!discards({}), "backlog has no run");
  assert.ok(!discards({ state: "launching" }), "an unconfirmed launch is linked or reconciled, not discarded");
  assert.ok(!discards({ state: "failed", agentRun: claim }), "a claimed task is released instead");
  assert.ok(discards({ state: "failed", agentRun: { ...claim, active: false } }), "a reported claim no longer holds it");
  assert.ok(!discards({ state: "done", acceptanceId: 7 }), "completed work changes state back first");
  assert.ok(!discards({ state: "failed", closedAt: HOUR_AGO }), "closed work is reopened first");
});

const back = (extra) => {
  const moves = stateMoves(st(extra));
  assert.equal(moves.length, 1);
  return moves[0];
};
const accepted = (extra) => stateSummary(st({ state: "done", acceptanceId: 7, completedAt: HOUR_AGO, ...extra }), NOW, settles);

test("stateMoves takes completed work back to the status its execution state shows; it never closes", () => {
  assert.deepEqual(back({ state: "done", acceptanceId: 7 }), { kind: "uncomplete", to: "to_review", detail: "clears acceptance", disabled: false });
  assert.equal(back({ acceptanceId: 7 }).to, "backlog");
  assert.equal(back({ acceptanceId: 7, state: "running", treeId: 1, treeStatus: "open" }).to, "running");
  assert.equal(back({ acceptanceId: 7, state: "cancelled" }).to, "failed");
});

test("stateMoves reopens closed work to the status its execution state shows", () => {
  assert.deepEqual(back({ state: "failed", closedAt: HOUR_AGO }), { kind: "reopen", to: "failed", detail: "clears the close", disabled: false });
  assert.equal(back({ closedAt: HOUR_AGO }).to, "backlog");
  assert.equal(back({ state: "done", closedAt: HOUR_AGO }).to, "to_review");
});

test("a paused run is accepted as it ended, and its summary says who paused it", () => {
  const pause = { when: "turn", by: "user", requestedAt: HOUR_AGO, pausedAt: HOUR_AGO, withTree: false };
  assert.equal(stateMoves(st({ state: "done", pause }))[0].detail, "accept as it ended");
  assert.equal(stateSummary(st({ state: "done", pause }), NOW), "Paused by you 1h ago.");
  assert.equal(stateSummary(st({ state: "running", pause: { ...pause, pausedAt: null } }), NOW), "Running. Pauses after this turn.");
  assert.equal(back({ state: "interrupted", pause, closedAt: HOUR_AGO }).to, "paused", "a closed one reopens paused");
});

test("stateSummary says what the current state means", () => {
  assert.equal(stateSummary(st(), NOW), "Not run yet.");
  assert.equal(stateSummary(st({ readiness: "ready", needs: [3] }), NOW), "Needs met. Not run yet.");
  assert.equal(stateSummary(st({ readiness: "ready" }), NOW), "Not run yet.");
  assert.equal(stateSummary(st({ readiness: "blocked", needs: [3, 5] }), NOW), "Waiting on #3, #5.");
  assert.equal(stateSummary(st({ state: "launching" }), NOW), "Launch not confirmed yet.");
  assert.equal(stateSummary(st({ state: "running" }), NOW), "Running. Completing it now stops Stage following the session.");
  assert.equal(stateSummary(st({ state: "needs_input" }), NOW), "Waiting for your input in the harness.");
  assert.equal(stateSummary(st({ state: "done", finishedAt: HOUR_AGO }), NOW), "Run finished 1h ago.");
  assert.equal(stateSummary(st({ state: "done" }), NOW), "Run finished.");
  assert.equal(stateSummary(st({ state: "interrupted" }), NOW), "Run interrupted.");
  assert.equal(stateSummary(st({ runDiscardedAt: HOUR_AGO, launchAttempt: 1 }), NOW), "Run discarded 1h ago. Held until you press Start, which runs attempt 2.");
});

test("stateSummary names a closed need that keeps the task blocked, and a closed task", () => {
  assert.equal(stateSummary(st({ readiness: "blocked", needs: [4], closedNeeds: [4] }), NOW), "Blocked: #4 is closed and never releases this task. Remove the need or close it.");
  assert.equal(stateSummary(st({ state: "failed", closedAt: HOUR_AGO }), NOW), "Closed 1h ago. It accepts no changes; its journal is kept. Reopen it to change course.");
});

test("stateSummary for completed work names when and how it was accepted", () => {
  assert.equal(accepted({ completionProvenance: "user" }), "Accepted 1h ago.");
  assert.equal(accepted({ completionProvenance: "harness_settled" }), "Accepted 1h ago via Box settle.");
  const continued = "Accepted 1h ago. The session continued after completion. This result stays until a new done report replaces it, or you reopen.";
  assert.equal(accepted({ sessionActivity: "active", completionProvenance: "user" }), continued);
  assert.equal(accepted({ sessionActivity: "needs_input", completionProvenance: "user" }), continued);
  assert.equal(accepted({ state: "running" }), continued, "legacy: an active state on completed work");
  assert.equal(accepted({ state: "interrupted", completionProvenance: "user" }), "Accepted 1h ago. Run ended interrupted.");
  assert.equal(accepted({ state: "failed", completionProvenance: "user" }), "Accepted 1h ago. Run ended failed.");
  assert.equal(accepted({ state: "cancelled", completionProvenance: "user" }), "Accepted 1h ago. Run ended cancelled.");
  assert.equal(accepted({ state: "backlog", completionProvenance: "user" }), "Accepted 1h ago.");
});

const run = (extra = {}) => ({ active: true, actor: "agent", tookOver: false, ...extra });

test("an agent-run task waits for a report: no stop, and completing goes through the report", () => {
  assert.equal(stateSummary(st({ state: "running", agentRun: run() }), NOW), "Agent-run. Stage watches no session; it waits for a report.");
  assert.deepEqual(stateMoves(st({ state: "running", agentRun: run() })), [REPORT, CLOSE_RELEASE]);
  // Once reported, the run is history: the task reads by its state again.
  assert.equal(stateSummary(st({ state: "failed", agentRun: run({ active: false }) }), NOW), "Run failed.");
});

test("a result accepted from a report names its reporter", () => {
  assert.match(provenanceText("user", undefined, "agent"), /^Completed from a report by agent\./);
  assert.match(provenanceText("user", settles, "you"), /^Completed from a report by you\./);
  assert.match(provenanceText("user", settles, undefined), /^Completed in Stage\./);
});

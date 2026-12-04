import assert from "node:assert/strict";
import { test } from "node:test";
import { autoCompletedMeta, autoStarts, provenanceText, startsText, stateMoves, stateSummary } from "../src/lib/completion.ts";

const dep = (taskId, claimed, runBy) => ({ taskId, title: `t${taskId}`, claimed, runBy });
const preview = { dependents: [dep(12, false, "stage"), dep(13, false, "agent"), dep(14, true, "stage"), dep(15, false, "agent"), dep(16, false, "stage")] };

test("autoStarts lists unclaimed dependents run by Stage while the tree is open or absent", () => {
  assert.deepEqual(autoStarts(preview, { treeStatus: "open" }).map((d) => d.taskId), [12, 16]);
  assert.deepEqual(autoStarts(preview, { treeStatus: null }).map((d) => d.taskId), [12, 16]);
});

test("autoStarts is empty when the tree is closed or nothing is run by Stage", () => {
  assert.deepEqual(autoStarts(preview, { treeStatus: "done" }), []);
  assert.deepEqual(autoStarts(preview, { treeStatus: "archived" }), []);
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
  state: "backlog", readiness: null, acceptanceId: null, sessionActivity: null, needs: [], completedAt: null, finishedAt: null, completionProvenance: null,
  treeId: null, treeStatus: null, runBy: "stage", archivedAt: null, ...extra,
});
const NONE = new Set();
const NOW = Date.parse("2026-11-20T12:00:00Z");
const HOUR_AGO = "2026-11-20T11:00:00Z";

const REPORT = { kind: "report", to: "completed", detail: "finished elsewhere", disabled: false };
const DISCARD = { kind: "discard", to: "backlog", detail: "discard this run", disabled: false };
const STOP_DISCARD = { kind: "discard", to: "backlog", detail: "stop and discard this run", disabled: false };
const claim = { active: true, actor: "agent", sessionTitle: null, claimedAt: HOUR_AGO, reportedAt: HOUR_AGO, staleAt: null, tookOver: false };

test("stateMoves offers Completed for open work, with what accepting means", () => {
  assert.deepEqual(stateMoves(st(), NONE), [{ kind: "complete", to: "completed", detail: "accept without a run", disabled: false }]);
  assert.equal(stateMoves(st({ readiness: "ready", needs: [3] }), NONE)[0].detail, "accept without a run");
  assert.deepEqual(stateMoves(st({ state: "done" }), NONE), [{ kind: "complete", to: "completed", detail: "review, then accept", disabled: false }, DISCARD]);
});

test("stateMoves offers accepting an ended run or reporting it finished elsewhere", () => {
  for (const state of ["failed", "interrupted", "cancelled"]) {
    assert.deepEqual(stateMoves(st({ state }), NONE), [{ kind: "complete", to: "completed", detail: "accept as it ended", disabled: false }, REPORT, DISCARD], state);
  }
  assert.deepEqual(stateMoves(st({ state: "failed", treeId: 1, treeStatus: "done" }), NONE).map((m) => m.kind), ["complete", "discard"], "a closed tree refuses takeovers");
});

test("stateMoves completes running, waiting and agent-run work only by a report", () => {
  for (const state of ["running", "needs_input"]) assert.deepEqual(stateMoves(st({ state }), NONE), [REPORT, STOP_DISCARD], state);
  assert.deepEqual(stateMoves(st({ state: "backlog", agentRun: claim }), NONE), [REPORT]);
  assert.deepEqual(stateMoves(st({ state: "running", agentRun: claim, treeId: 1, treeStatus: "done" }), NONE), [REPORT], "a claim reports in any tree");
});

test("stateMoves disables Completed while execution is active and no report can take it over", () => {
  const disabled = [{ kind: "complete", to: "completed", detail: "stop execution first", disabled: true }];
  assert.deepEqual(stateMoves(st({ state: "launching" }), NONE), disabled);
  assert.deepEqual(stateMoves(st({ state: "running", treeId: 1, treeStatus: "done" }), NONE), [...disabled, STOP_DISCARD]);
});

const discards = (extra) => stateMoves(st(extra), NONE).some((m) => m.kind === "discard");

test("stateMoves offers discarding a run only for work that ran, is not completed and no agent holds", () => {
  for (const state of ["done", "failed", "interrupted", "cancelled", "running", "needs_input"]) assert.ok(discards({ state }), state);
  assert.ok(!discards({}), "backlog has no run");
  assert.ok(!discards({ state: "launching" }), "an unconfirmed launch is linked or reconciled, not discarded");
  assert.ok(!discards({ state: "failed", agentRun: claim }), "a claimed task is released instead");
  assert.ok(discards({ state: "failed", agentRun: { ...claim, active: false } }), "a reported claim no longer holds it");
  assert.ok(!discards({ state: "done", acceptanceId: 7 }), "completed work changes state back first");
});

test("stateMoves derives a discarded (held) task's readiness as the server does: never ready", () => {
  const held = { runDiscardedAt: HOUR_AGO };
  assert.equal(back({ runBy: "agent", ...held }).to, "backlog");
  assert.equal(back({ treeId: 1, treeStatus: "open", runBy: "agent", needs: [3], ...held }, new Set([3])).to, "backlog");
  assert.equal(back({ treeId: 1, treeStatus: "open", needs: [3], ...held }).to, "blocked", "an unaccepted need still blocks it");
});

const back = (extra, accepted = NONE) => {
  const moves = stateMoves(st({ acceptanceId: 7, ...extra }), accepted);
  assert.equal(moves.length, 1);
  return moves[0];
};
const accepted = (extra) => stateSummary(st({ state: "done", acceptanceId: 7, completedAt: HOUR_AGO, ...extra }), NOW, settles);

test("stateMoves takes completed work back to the status it shows without acceptance", () => {
  assert.deepEqual(back({ state: "done" }), { kind: "uncomplete", to: "to_review", detail: "clears acceptance", disabled: false });
  assert.equal(back({}).to, "backlog");
  assert.equal(back({ state: "running", treeId: 1, treeStatus: "open" }).to, "running");
});

test("stateMoves derives a completed tree member's readiness the way the server does once acceptance clears", () => {
  const member = { treeId: 1, treeStatus: "open", runBy: "stage" };
  assert.equal(back({ ...member }).to, "ready", "a root reads ready");
  assert.equal(back({ ...member, needs: [3] }).to, "blocked", "a need not accepted blocks it");
  assert.equal(back({ ...member, needs: [3] }, new Set([3])).to, "backlog", "run by Stage with accepted needs launches; no readiness");
  assert.equal(back({ ...member, needs: [3], runBy: "agent" }, new Set([3])).to, "ready");
  assert.equal(back({ ...member, treeStatus: "done" }).to, "backlog", "a closed tree releases nothing");
});

test("stateMoves derives a standalone task's readiness: run by agent reads ready for agents to pull", () => {
  assert.equal(back({ runBy: "agent" }).to, "ready");
  assert.equal(back({ runBy: "stage" }).to, "backlog");
  assert.equal(back({ runBy: "agent", archivedAt: "2026-11-20T10:00:00Z" }).to, "backlog", "an archived task is not ready");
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
  assert.deepEqual(stateMoves(st({ state: "running", agentRun: run() }), NONE), [REPORT]);
  // Once reported, the run is history: the task reads by its state again.
  assert.equal(stateSummary(st({ state: "failed", agentRun: run({ active: false }) }), NOW), "Run failed.");
});

test("a result accepted from a report names its reporter", () => {
  assert.match(provenanceText("user", undefined, "agent"), /^Completed from a report by agent\./);
  assert.match(provenanceText("user", settles, "you"), /^Completed from a report by you\./);
  assert.match(provenanceText("user", settles, undefined), /^Completed in Stage\./);
});

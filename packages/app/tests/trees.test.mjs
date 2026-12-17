import assert from "node:assert/strict";
import { test } from "node:test";
import {
  bandState,
  byTreeGroup,
  clampGraphZoom,
  closeBlocker,
  closedWithTree,
  countMembers,
  edgeState,
  graphFitScale,
  graphLayout,
  graphZoomScroll,
  inState,
  joinSummary,
  launchList,
  layoutLevels,
  needCandidates,
  nextActionText,
  parseTreeGroup,
  pickedTask,
  rollupLabel,
  runByCaption,
  stageLaunches,
  stageSwitchLabel,
  stageSwitchLead,
  taskClosedLabel,
  treeClosed,
  treeGroup,
  treeOutcomeChip,
  treeProvenance,
  treeMeta,
  treeMetaParts,
  memberLeadText,
  memberProjectCount,
  treeProjectRefs,
  treeProjects,
  treeRowMetaParts,
  treeShortProject,
  treeRollup,
  treePosition,
  treeCompleted,
  treeTaskPath,
  whoRunsDiffer,
  wouldCycle,
} from "../src/lib/trees.ts";
import { memberJoinReason, newTreeReason, treeJoinReason } from "../src/lib/visibility.ts";

const node = (id, needs = [], extra = {}) => ({ id, needs, acceptanceId: null, ...extra });

// Diamond: A(1), B(2) -> C(3); A -> D(4); C, D -> E(5).
const diamond = [node(1), node(2), node(3, [1, 2]), node(4, [1]), node(5, [3, 4])];

test("levels follow the longest need path from a root", () => {
  // D (needs A at 0) sits before C (needs A and B, mean 0.5).
  assert.deepEqual(layoutLevels(diamond), [[1, 2], [4, 3], [5]]);
  // Skip level: 3 needs a root and a level-1 task, so it sits at level 2.
  assert.deepEqual(layoutLevels([node(1), node(2, [1]), node(3, [1, 2])]), [[1], [2], [3]]);
  assert.deepEqual(layoutLevels([]), []);
});

test("needs outside the node set and loops do not break layout", () => {
  assert.deepEqual(layoutLevels([node(1, [99]), node(2, [1])]), [[1], [2]]);
  const looped = layoutLevels([node(1, [2]), node(2, [1])]);
  assert.deepEqual(looped.flat().toSorted(), [1, 2]);
});

test("a band orders by the mean position of its needs, then id", () => {
  // Roots 1, 2, 3. 10 needs 3 (pos 2), 11 needs 1 (pos 0), 12 needs 1 and 3 (mean 1), 13 needs 2 (pos 1).
  const nodes = [node(1), node(2), node(3), node(10, [3]), node(11, [1]), node(12, [1, 3]), node(13, [2])];
  assert.deepEqual(layoutLevels(nodes), [[1, 2, 3], [11, 12, 13, 10]]);
});

test("wouldCycle catches self, direct and transitive loops", () => {
  assert.equal(wouldCycle(diamond, 3, 3), true);
  // 1 needing 3 loops: 3 needs 1.
  assert.equal(wouldCycle(diamond, 1, 3), true);
  // 1 needing 5 loops transitively through 3 / 4.
  assert.equal(wouldCycle(diamond, 1, 5), true);
  // 4 needing 2 is fine; 5 needing 2 is fine (already transitive, no loop).
  assert.equal(wouldCycle(diamond, 4, 2), false);
  assert.equal(wouldCycle(diamond, 5, 2), false);
});

test("need candidates exclude self, existing needs and loops", () => {
  assert.deepEqual(needCandidates(diamond, 4).map((n) => n.id), [2, 3]);
  // A root may need any task that does not depend on it.
  assert.deepEqual(needCandidates(diamond, 2).map((n) => n.id), [1, 4]);
  assert.deepEqual(needCandidates(diamond, 5).map((n) => n.id), [1, 2]);
  assert.deepEqual(needCandidates(diamond, 42), []);
});

const size = { nodeW: 100, nodeH: 40, gapX: 10, gapY: 30 };

test("graph layout stacks a chain in one column with vertical edges", () => {
  const chain = [node(1), node(2, [1]), node(3, [2])];
  const g = graphLayout(chain, size);
  assert.deepEqual(g.levels, [[1], [2], [3]]);
  assert.equal(g.width, 100);
  assert.equal(g.height, 3 * 40 + 2 * 30);
  assert.deepEqual(g.nodes, [
    { id: 1, level: 0, x: 0, y: 0 },
    { id: 2, level: 1, x: 0, y: 70 },
    { id: 3, level: 2, x: 0, y: 140 },
  ]);
  assert.deepEqual(g.edges.map((e) => [e.from, e.to]), [[1, 2], [2, 3]]);
  // Bottom centre of the need to just above the dependent's top centre.
  assert.match(g.edges[0].path, /^M50 40C50 \S+ 50 \S+ 50 68$/);
  assert.equal(g.edges[0].arrow, "M46 63L50 68L54 63");
});

test("graph layout centres rows and draws every edge of a fan-in", () => {
  const g = graphLayout(diamond, size);
  assert.deepEqual(g.levels, [[1, 2], [4, 3], [5]]);
  assert.equal(g.width, 210);
  const x = Object.fromEntries(g.nodes.map((n) => [n.id, n.x]));
  assert.deepEqual(x, { 1: 0, 2: 110, 4: 0, 3: 110, 5: 55 });
  assert.deepEqual(
    g.edges.map((e) => `${e.from}>${e.to}`).toSorted(),
    ["1>3", "1>4", "2>3", "3>5", "4>5"],
  );
});

test("graph layout spans skipped levels and ignores needs outside the tree", () => {
  const g = graphLayout([node(1), node(2, [1]), node(3, [1, 2, 99])], size);
  const skip = g.edges.find((e) => e.from === 1 && e.to === 3);
  assert.ok(skip);
  assert.match(skip.path, /^M50 40C/);
  assert.match(skip.path, / 50 138$/);
  assert.equal(g.edges.length, 3);
});

test("graph layout of an empty tree is empty", () => {
  assert.deepEqual(graphLayout([], size), { width: 0, height: 0, levels: [], nodes: [], edges: [] });
});

test("graph fit keeps wide and tall graphs within the viewport at the same scale on both axes", () => {
  assert.equal(graphFitScale(1000, 500, 500, 400), 0.5);
  assert.equal(graphFitScale(500, 1000, 400, 250), 0.25);
  assert.equal(graphFitScale(100, 100, 500, 500), 1);
  assert.equal(graphFitScale(100, 100, 0, 0), 1);
});

test("manual graph zoom can reach a small fit scale and stops at 200%", () => {
  assert.equal(clampGraphZoom(0.1, 0.6), 0.35);
  assert.equal(clampGraphZoom(0.1, 0.2), 0.2);
  assert.equal(clampGraphZoom(1.25, 0.2), 1.25);
  assert.equal(clampGraphZoom(3, 0.2), 2);
});

test("graph zoom keeps the same point under the pointer through centering and scrolling", () => {
  assert.equal(graphZoomScroll(0, 350, 0.5, 1.5, 800, 600, true), 400);
  assert.equal(graphZoomScroll(200, 100, 1, 1.5, 1000, 400), 350);
});

test("graph zoom clamps the anchor to the new scroll extent", () => {
  assert.equal(graphZoomScroll(400, 350, 1.5, 0.5, 800, 600, true), 0);
  assert.equal(graphZoomScroll(650, 150, 1, 0.6, 1000, 300), 300);
});

/** A member's status as the server derives it (ADR 0031). */
const statusOf = (state, acceptanceId, closedAt) =>
  closedAt !== null ? "closed" : acceptanceId !== null ? "completed" : ({ done: "to_review", launching: "running", interrupted: "failed", cancelled: "failed" })[state] ?? state;
const member = (state, readiness = null, acceptanceId = null, closedAt = null) => ({ state, readiness, acceptanceId, closedAt, status: statusOf(state, acceptanceId, closedAt) });
const acceptedMember = () => member("done", null, 1);
const closedMember = (state = "failed") => member(state, null, null, "2026-11-20T10:00:00Z");

test("band state: live or ready work is now, all completed is done, else waits", () => {
  assert.equal(bandState([acceptedMember(), member("running")]), "now");
  assert.equal(bandState([member("needs_input")]), "now");
  assert.equal(bandState([member("launching")]), "now");
  assert.equal(bandState([member("backlog", "ready")]), "now");
  assert.equal(bandState([acceptedMember(), acceptedMember()]), "done");
  assert.equal(bandState([acceptedMember(), closedMember()]), "done", "a closed member is finished too");
  assert.equal(bandState([acceptedMember(), member("done")]), "waits");
  assert.equal(bandState([member("backlog", "blocked")]), "waits");
  assert.equal(bandState([member("failed")]), "waits");
  assert.equal(bandState([]), "waits");
});

test("edge state follows the need: completed met, failed or closed failed (a closed need never releases), else waiting", () => {
  assert.equal(edgeState({ status: "completed" }), "met");
  for (const status of ["failed", "closed"]) assert.equal(edgeState({ status }), "failed", status);
  for (const status of ["backlog", "running", "needs_input", "to_review"]) assert.equal(edgeState({ status }), "waiting", status);
});

test("counts split backlog into blocked and ready", () => {
  const c = countMembers([
    member("backlog", "ready"),
    member("backlog", "blocked"),
    member("backlog", "blocked"),
    member("needs_input"),
    acceptedMember(),
    member("done"),
    member("launching"),
    member("cancelled"),
    closedMember("backlog"),
  ]);
  assert.equal(c.total, 9);
  assert.equal(c.backlog, 3);
  assert.equal(c.blocked, 2);
  assert.equal(c.ready, 1);
  assert.equal(c.needsInput, 1);
  assert.equal(c.completed, 1);
  assert.equal(c.toReview, 1);
  assert.equal(c.running, 1, "launching counts as running");
  assert.equal(c.failed, 1, "cancelled counts as failed");
  assert.equal(c.closed, 1, "a closed member leaves backlog");
});

const counts = (members) => countMembers(members);

test("next action priority: answer > start > retry > complete > running > waiting > done", () => {
  const all = [
    member("needs_input"),
    member("backlog", "ready"),
    member("failed"),
    member("done"),
    member("running"),
    member("backlog", "blocked"),
  ];
  const kinds = [];
  for (let i = 0; i < all.length; i++) kinds.push(treeRollup(counts(all.slice(i))).next.kind);
  assert.deepEqual(kinds, ["answer", "start", "retry", "complete", "running", "waiting"]);
  assert.equal(treeRollup(counts([acceptedMember(), acceptedMember()])).next.kind, "done");
  assert.deepEqual(treeRollup(counts([acceptedMember(), closedMember()])).next, { kind: "done", count: 2 });
  assert.equal(treeRollup(counts([member("interrupted")])).next.kind, "retry");
  assert.equal(treeRollup(counts([member("cancelled")])).next.kind, "retry");
});

test("segments order finished work first and drop empty states", () => {
  const r = treeRollup(
    counts([member("backlog", "blocked"), member("running"), acceptedMember(), acceptedMember(), member("backlog", "ready"), closedMember()]),
  );
  assert.deepEqual(
    r.segments.map((s) => [s.key, s.count, s.hollow]),
    [
      ["completed", 2, false],
      ["closed", 1, false],
      ["running", 1, false],
      ["ready", 1, false],
      ["waiting", 1, true],
    ],
  );
  assert.equal(rollupLabel(r), "6 tasks: 2 completed, 1 closed, 1 running, 1 ready, 1 blocked");
});

test("a mixed tree distinguishes review from running even when input takes priority", () => {
  const r = treeRollup(counts([member("running"), member("done"), member("done"), member("needs_input")]));
  assert.equal(r.next.kind, "answer");
  assert.deepEqual(
    r.segments.map((s) => [s.key, s.tone]),
    [["to_review", "review"], ["running", "run"], ["needs_input", "need"]],
  );
  assert.equal(rollupLabel(r), "4 tasks: 2 to review, 1 running, 1 needs input");
});

test("next action text", () => {
  assert.equal(nextActionText({ kind: "answer", count: 1 }), "1 needs input");
  assert.equal(nextActionText({ kind: "answer", count: 2 }), "2 need input");
  assert.equal(nextActionText({ kind: "complete", count: 2 }), "2 to review");
  assert.equal(nextActionText({ kind: "done", count: 3 }), "all completed");
});

test("tree meta omits level counts for both summaries and details", () => {
  const summary = { runBy: "stage", counts: { total: 7 }, levels: 3, projects: ["api", "web"] };
  assert.equal(treeMeta(summary, true), "7 tasks · 2 projects · run by Stage");
  const detail = {
    runBy: "agent",
    tasks: [{ projectId: 1 }],
    levels: [[1]],
  };
  assert.equal(treeMeta(detail, true), "1 task · 1 project · run by agent");
});

test("tree meta says review required only when it is", () => {
  const summary = { runBy: "stage", review: "optional", counts: { total: 2 }, levels: 1, projects: ["api"] };
  assert.equal(treeMeta(summary, true), "2 tasks · 1 project · run by Stage");
  assert.equal(treeMeta({ ...summary, review: "required" }, true), "2 tasks · 1 project · run by Stage · review required");
  assert.deepEqual(treeMetaParts({ ...summary, review: "required" }, true).at(-1), "review required");
});

test("tree meta parts lead with the task count a list row folds its members with", () => {
  const summary = { runBy: "stage", counts: { total: 16 }, levels: 5, projects: ["stage"] };
  assert.deepEqual(treeMetaParts(summary, true), ["16 tasks", "1 project", "run by Stage"]);
  assert.equal(treeMetaParts(summary, true).join(" · "), treeMeta(summary, true));
});

test("tree list rows drop the project count, since the row names its projects", () => {
  const summary = { runBy: "stage", review: "required", counts: { total: 7 }, levels: 3, projects: ["api", "web"] };
  assert.deepEqual(treeRowMetaParts(summary), ["7 tasks", "run by Stage", "review required"]);
  assert.deepEqual(treeRowMetaParts({ runBy: "agent", tasks: [{ projectId: 1 }], levels: [[1]] }), ["1 task", "run by agent"]);
  // The palette and Add to tree hints name no projects, so they keep the count.
  assert.equal(treeMeta(summary, true), "7 tasks · 2 projects · run by Stage · review required");
  // The row marks private itself (with its tooltip, on phones too), so its meta parts never carry it.
  assert.deepEqual(treeRowMetaParts({ ...summary, visibility: "private" }), ["7 tasks", "run by Stage", "review required"]);
});

test("tree project refs agree for a summary and its current members", () => {
  const summary = { projects: ["beta", "alpha"], projectRefs: [{ id: 2, title: "beta" }, { id: 1, title: "alpha" }] };
  const detail = { tasks: [{ projectId: 1, projectTitle: "alpha" }, { projectId: 2, projectTitle: "beta" }] };
  assert.deepEqual(treeProjects(summary), ["alpha", "beta"]);
  assert.deepEqual(treeProjects(detail), treeProjects(summary));
  assert.deepEqual(treeProjectRefs(summary), [{ id: 1, title: "alpha" }, { id: 2, title: "beta" }]);
  assert.deepEqual(treeProjectRefs(detail), treeProjectRefs(summary));
});

test("an older server's summary names its projects without ids, so rows show them unlinked", () => {
  assert.deepEqual(treeProjectRefs({ projects: ["beta", "alpha"] }), [{ id: null, title: "alpha" }, { id: null, title: "beta" }]);
});

test("same-named projects stay separate refs, ordered by id", () => {
  const tasks = [{ projectId: 9, projectTitle: "stage" }, { projectId: 3, projectTitle: "stage" }];
  assert.deepEqual(treeProjectRefs({ tasks }), [{ id: 3, title: "stage" }, { id: 9, title: "stage" }]);
});

test("multi-project trees use default string order without reordering their source", () => {
  const projects = ["beta", "alpha", "Zeta"];
  const tasks = projects.map((projectTitle, i) => ({ projectId: i + 1, projectTitle }));
  for (const tree of [{ projects }, { tasks }]) {
    assert.deepEqual(treeProjects(tree), ["Zeta", "alpha", "beta"]);
    assert.deepEqual(treeProjectRefs(tree).map((ref) => ref.title), ["Zeta", "alpha", "beta"]);
  }
  assert.deepEqual(projects, ["beta", "alpha", "Zeta"]);
  assert.deepEqual(tasks.map((task) => task.projectTitle), ["beta", "alpha", "Zeta"]);
});

test("repeated members from one project produce one project", () => {
  for (const tree of [
    { projects: ["stage", "stage"] },
    { tasks: [{ id: 1, projectId: 4, projectTitle: "stage" }, { id: 2, projectId: 4, projectTitle: "stage" }] },
  ]) {
    assert.deepEqual(treeProjects(tree), ["stage"]);
    assert.deepEqual(treeProjectRefs(tree).map((ref) => ref.title), ["stage"]);
  }
});

test("empty trees have no member projects", () => {
  for (const tree of [{ projects: [], projectRefs: [] }, { tasks: [] }]) {
    assert.deepEqual(treeProjects(tree), []);
    assert.deepEqual(treeProjectRefs(tree), []);
  }
});

test("a tree reads completed once every member is completed or closed, at least one completed", () => {
  assert.equal(treeCompleted([acceptedMember(), acceptedMember()]), true);
  assert.equal(treeCompleted([acceptedMember(), closedMember()]), true);
  assert.equal(treeCompleted([closedMember()]), false, "all closed is no completion");
  assert.equal(treeCompleted([acceptedMember(), member("done")]), false);
  assert.equal(treeCompleted([]), false);
});

const nov = (d, h, m = 0) => new Date(2026, 10, d, h, m).toISOString();

test("time in state reads per state from when it was entered", () => {
  const now = new Date(2026, 10, 16, 15, 0).getTime();
  const base = { readiness: null, stateSince: null, readyAt: null, createdAt: nov(14, 9, 12), launchedAt: null, finishedAt: null, closedAt: null };
  const t = (extra) => inState({ ...base, ...extra }, now);
  assert.deepEqual(t({ state: "running", stateSince: nov(16, 14, 42) }), { text: "running 18m", at: nov(16, 14, 42) });
  // No running event yet: falls back to the launch.
  assert.equal(t({ state: "running", launchedAt: nov(16, 14, 30) }).text, "running 30m");
  assert.equal(t({ state: "needs_input", stateSince: nov(16, 14, 54) }).text, "waiting 6m");
  assert.equal(t({ state: "done", finishedAt: nov(15, 17, 0), stateSince: nov(15, 17, 5) }).text, "done 22h ago");
  assert.equal(t({ state: "done", acceptanceId: 1, finishedAt: nov(15, 17, 0) }).text, "done 22h ago");
  assert.equal(t({ state: "failed", stateSince: nov(16, 12, 0) }).text, "failed 3h ago");
  assert.equal(t({ state: "backlog", readiness: "ready", readyAt: nov(16, 12, 0) }).text, "ready 3h");
  // Blocked or plain backlog counts from creation when there is no later backlog event.
  assert.deepEqual(t({ state: "backlog", readiness: "blocked", acceptanceId: null }), { text: "queued 2d", at: nov(14, 9, 12) });
  // A ready task its connection cannot launch is queued, not ready.
  assert.equal(inState({ ...base, state: "backlog", readiness: "ready", readyAt: nov(16, 12, 0) }, now, { blocked: true }).text, "queued 2d");
  // A closed member reads its close, whatever its execution state.
  assert.deepEqual(t({ state: "failed", stateSince: nov(16, 12, 0), closedAt: nov(15, 15, 0) }), { text: "closed 1d ago", at: nov(15, 15, 0) });
});

test("finished trees: outcome chip, provenance, blocker, members closed with it and task label", () => {
  assert.equal(treeOutcomeChip({ status: "open" }), null);
  assert.deepEqual(treeOutcomeChip({ status: "open" }, true), { label: "completed", tone: "ok" }, "every member finished reads completed");
  assert.deepEqual(treeOutcomeChip({ status: "completed" }), { label: "completed", tone: "ok" });
  assert.deepEqual(treeOutcomeChip({ status: "closed" }), { label: "closed", tone: "idle" });
  assert.equal(treeClosed({ status: "open" }), false);
  assert.equal(treeClosed({ status: "completed" }), true);
  assert.equal(treeClosed({ status: "closed" }), true);

  assert.equal(treeProvenance({ status: "open", finishedBy: null, finishReason: null }), null);
  assert.equal(treeProvenance({ status: "closed", finishedBy: "user", finishReason: "approach abandoned" }), 'closed by you · "approach abandoned"');
  assert.equal(treeProvenance({ status: "completed", finishedBy: "agent", finishReason: null }), "completed by agent");

  assert.equal(closeBlocker([{ id: 2, state: "cancelled", closedAt: null }, { id: 1, state: "backlog", closedAt: null }]), null);
  assert.equal(closeBlocker([{ id: 5, state: "needs_input", closedAt: null }, { id: 4, state: "running", closedAt: null }]), "#4 is running");
  assert.equal(closeBlocker([{ id: 5, state: "needs_input", closedAt: null }]), "#5 needs input");

  const members = [{ id: 1, ...acceptedMember() }, { id: 2, ...closedMember() }, { id: 3, ...member("failed") }, { id: 4, ...member("backlog", "blocked") }];
  assert.deepEqual(closedWithTree(members).map((t) => t.id), [3, 4]);

  assert.equal(taskClosedLabel({ archivedAt: null, treeStatus: null }), null);
  assert.equal(taskClosedLabel({ archivedAt: null, treeStatus: "open" }), null);
  assert.equal(taskClosedLabel({ archivedAt: "2026-11-16T10:00:00Z", treeStatus: null }), "archived");
  assert.equal(taskClosedLabel({ archivedAt: null, treeStatus: "completed" }), "tree completed");
  assert.equal(taskClosedLabel({ archivedAt: null, treeStatus: "closed" }), "tree closed");
});

test("a member's position follows level order, not id order", () => {
  // diamond levels: [1, 2], [4, 3], [5]
  assert.deepEqual(treePosition(diamond, 1), { index: 1, total: 5 });
  assert.deepEqual(treePosition(diamond, 4), { index: 3, total: 5 });
  assert.deepEqual(treePosition(diamond, 3), { index: 4, total: 5 });
  assert.deepEqual(treePosition(diamond, 5), { index: 5, total: 5 });
  assert.equal(treePosition(diamond, 99), null);
});

test("back to tree selects the task", () => {
  assert.equal(treeTaskPath(194, 293), "/trees/194?task=293");
});

test("?task= selects only a current member", () => {
  assert.equal(pickedTask("3", diamond), 3);
  assert.equal(pickedTask(null, diamond), null);
  assert.equal(pickedTask("99", diamond), null);
  for (const bad of ["", "abc", "3x", "-3", "0", "03", "3.0", " 3"]) assert.equal(pickedTask(bad, diamond), null, bad);
});

test("runByCaption: a root never starts on its own, whoever runs the tree", () => {
  assert.equal(runByCaption({ needs: [], runBy: "stage" }), "A root never starts on its own: start it, or give it a need.");
  assert.equal(runByCaption({ needs: [], runBy: "agent" }), "A root reads ready for an agent to claim, or for you to start.");
  assert.equal(runByCaption({ needs: [3], runBy: "stage" }), "Starts on its own once every need is completed.");
  assert.equal(runByCaption({ needs: [3], runBy: "agent" }), "Reads ready when its needs are completed; an agent claims it, or you start it.");
});

test("joinSummary: parallel root without needs, runs after them with needs", () => {
  const open = { id: 2, acceptanceId: null };
  const done = { id: 3, acceptanceId: 7 };
  assert.equal(joinSummary(9, [], "stage", "OAuth"), "#9 joins OAuth as a parallel root");
  assert.equal(joinSummary(9, [], "stage"), "#9 joins the tree as a parallel root");
  assert.equal(joinSummary(9, [open], "stage"), "#9 runs after #2");
  assert.equal(joinSummary(9, [open, done], "stage"), "#9 runs after #2 #3");
  // Every need completed in a tree run by Stage: the release runner launches it at once.
  assert.equal(joinSummary(9, [done], "stage"), "#9 runs after #3: starts right away");
  assert.equal(joinSummary(9, [done], "agent"), "#9 runs after #3");
});

const m = (state, extra = {}) => {
  const t = { state, readiness: null, acceptanceId: null, closedAt: null, ...extra };
  return { ...t, status: statusOf(t.state, t.acceptanceId, t.closedAt) };
};
const summary = (id, members, completedAt = null) => ({ id, counts: countMembers(members), completedAt });

test("treeGroup: a tree lists by its most pressing next step; completed trees are completed, empty ones wait", () => {
  const accepted = m("done", { acceptanceId: 1 });
  assert.equal(treeGroup(summary(1, [m("needs_input"), m("backlog", { readiness: "ready" })])), "needs");
  assert.equal(treeGroup(summary(2, [m("done"), m("running")])), "done");
  assert.equal(treeGroup(summary(3, [m("backlog", { readiness: "ready" }), m("failed")])), "ready");
  assert.equal(treeGroup(summary(4, [m("interrupted"), m("running")])), "failed");
  assert.equal(treeGroup(summary(5, [accepted, m("launching")])), "running");
  assert.equal(treeGroup(summary(6, [accepted, m("backlog", { readiness: "blocked" })])), "waiting");
  assert.equal(treeGroup(summary(7, [accepted], "2026-11-20T10:00:00Z")), "completed");
  assert.equal(treeGroup(summary(8, [])), "waiting");
  assert.equal(treeGroup(summary(9, [m("cancelled"), m("running")])), "failed", "a cancelled member is failed");
  assert.equal(treeGroup(summary(10, [accepted, m("failed", { closedAt: "2026-11-20T10:00:00Z" })], "2026-11-20T10:00:00Z")), "completed");
});

const at = (s, t) => ({ ...s, createdAt: t, lastActivityAt: "2026-11-29T12:00:00Z" });

test("byTreeGroup: most pressing first, oldest created first within a group, then id; input order and activity ignored", () => {
  const trees = [
    at(summary(4, [m("running")]), "2026-11-02T00:00:00Z"),
    at(summary(2, [m("backlog", { readiness: "blocked" })]), "2026-11-01T00:00:00Z"),
    at(summary(3, [m("needs_input")]), "2026-11-01T00:00:00Z"),
    at(summary(1, [m("running")]), "2026-11-03T00:00:00Z"),
    at(summary(6, [m("running")]), "2026-11-02T00:00:00Z"),
    at(summary(5, [m("failed")]), "2026-11-01T00:00:00Z"),
  ];
  assert.deepEqual(byTreeGroup(trees).map((t) => t.id), [3, 5, 4, 6, 1, 2]);
  assert.deepEqual(byTreeGroup(trees.toReversed()).map((t) => t.id), [3, 5, 4, 6, 1, 2], "input order does not matter");
  assert.equal(parseTreeGroup("waiting"), "waiting");
  assert.equal(parseTreeGroup("backlog"), null);
  assert.equal(parseTreeGroup(null), null);
});

const differ = (scope, review) => Object.fromEntries(whoRunsDiffer(scope, review).map((row) => [row.label, row]));

test("how they differ: a tree adds where it runs, its next tasks and handoff; a task does not", () => {
  assert.deepEqual(whoRunsDiffer("tree", "optional").map((r) => r.label), ["Starts work", "Runs in", "Status", "Completes", "Next tasks", "Stalls", "Questions", "Context"]);
  assert.deepEqual(whoRunsDiffer("task", "optional").map((r) => r.label), ["Starts work", "Status", "Completes", "Stalls", "Questions"]);
  for (const scope of ["tree", "task"]) {
    const q = differ(scope, "optional").Questions;
    assert.equal(q.kind, "same", "questions are answered in Stage or the harness either way");
    assert.match(q.both, /Stage/);
    assert.match(q.both, /harness/);
    assert.match(differ(scope, "optional").Stalls.agent, /2h by default/, "the stale time is server config: only its default is known");
  }
});

test("how they differ: Completes follows the review policy", () => {
  for (const scope of ["tree", "task"]) {
    const optional = differ(scope, "optional").Completes;
    const required = differ(scope, "required").Completes;
    assert.equal(optional.note, "Agent may complete");
    assert.equal(required.note, "Review required");
    assert.equal(optional.agent, "The agent's done report completes it.");
    assert.match(required.agent, /waits for you/);
    assert.match(required.stage, /Waits for you/);
    assert.doesNotMatch(required.stage, /on its own/i);
  }
});

const launchMember = (id, extra = {}) => ({ id, state: "backlog", needs: [1], readiness: "ready", connectionId: 3, acceptanceId: null, agentRun: null, ...extra });

test("switching back to Stage launches non-root backlog members whose needs are completed, with a harness and no open claim", () => {
  const tasks = [
    launchMember(1, { needs: [] }), // a root waits for a start whoever runs the tree
    launchMember(2),
    launchMember(3, { readiness: "blocked" }),
    launchMember(4, { connectionId: null }), // no harness: Stage cannot launch it
    launchMember(5, { agentRun: { active: true } }), // an open claim stays
    launchMember(6, { agentRun: { active: false } }), // a released claim launches
    launchMember(7, { state: "failed" }),
    launchMember(8, { acceptanceId: 2 }),
  ];
  assert.deepEqual(stageLaunches(tasks).map((t) => t.id), [2, 6]);
  assert.deepEqual(stageLaunches([]), []);
});

const ids = (...n) => n.map((id) => ({ id }));

test("the switch back to Stage names what it launches by id, up to three, then by count", () => {
  assert.equal(stageSwitchLabel(ids(69)), "Switch, launch #69");
  assert.equal(stageSwitchLead(ids(69)), "launches #69 now");
  assert.equal(stageSwitchLabel(ids(2, 6, 7)), "Switch, launch #2 #6 #7");
  assert.equal(stageSwitchLabel(ids(2, 6, 7, 9)), "Switch, launch 4 tasks");
  assert.equal(stageSwitchLead(ids(2, 6, 7, 9)), "launches 4 tasks now");
  assert.equal(launchList(ids(2, 6, 7, 9)), "#2, #6, #7, #9");
});

test("phone tree rows name the one project, else count them", () => {
  assert.equal(treeShortProject({ projects: ["octo"] }), "octo");
  assert.equal(treeShortProject({ projects: ["stage", "octo"] }), "2 projects");
  assert.equal(treeShortProject({ projects: [] }), "No member projects");
  // A detail counts its members' projects, each once.
  assert.equal(treeShortProject({ tasks: [{ projectTitle: "octo" }, { projectTitle: "octo" }] }), "octo");
});

test("member rows name the project only when the tree spans several", () => {
  assert.equal(memberProjectCount([{ projectId: 1 }, { projectId: 1 }]), 1);
  assert.equal(memberProjectCount([{ projectId: 1 }, { projectId: 2 }, { projectId: 1 }]), 2);
  assert.equal(memberProjectCount([]), 0);
});

test("a narrow member row leads with its time in state, or the status where that says more", () => {
  assert.equal(memberLeadText("backlog", "ready", "ready 3h"), "ready 3h");
  assert.equal(memberLeadText("needs_input", null, "waiting 6m"), "waiting 6m");
  assert.equal(memberLeadText("running", "launching", "launching 2m"), "launching 2m");
  assert.equal(memberLeadText("backlog", "blocked", "queued 1h"), "blocked");
  assert.equal(memberLeadText("backlog", "blocked · need #4 closed", "queued 1h"), "blocked · need #4 closed");
  assert.equal(memberLeadText("to_review", null, "done 2h ago"), "to review");
  assert.equal(memberLeadText("completed", null, "done 1d ago"), "completed");
  assert.equal(memberLeadText("closed", null, "closed 1d ago"), "closed");
});

test("tree meta ends with private for a private tree inside a team, never for Team or legacy trees", () => {
  const small = { runBy: "stage", counts: { total: 2 }, levels: 1, projects: ["api"] };
  assert.equal(treeMeta({ ...small, visibility: "private", ownerId: 3 }, true), "2 tasks · 1 project · run by Stage · private");
  assert.equal(treeMeta({ ...small, visibility: "team" }, true), "2 tasks · 1 project · run by Stage");
  assert.equal(treeMeta(small, true), "2 tasks · 1 project · run by Stage");
});

test("personal mode shows no tree visibility: no private word and no join refusals, though rows carry visibility", () => {
  const small = { runBy: "stage", counts: { total: 2 }, levels: 1, projects: ["api"] };
  assert.equal(treeMeta({ ...small, visibility: "private", ownerId: 3 }, false), "2 tasks · 1 project · run by Stage");
  assert.equal(treeJoinReason({ id: 12, visibility: "team" }, { visibility: "private" }, false), null);
  assert.equal(memberJoinReason({ id: 14, visibility: "private" }, { visibility: "team" }, false), null);
  assert.equal(newTreeReason({ id: 14, visibility: "private" }, "team", false), null);
});

test("a tree and its members share one visibility: moves that would change it are refused with why", () => {
  const teamTask = { id: 12, visibility: "team" };
  const privateTask = { id: 14, visibility: "private" };
  assert.equal(treeJoinReason(teamTask, { visibility: "private" }, true), "Private tree: #12 is Team work and stays Team.");
  assert.equal(treeJoinReason(privateTask, { visibility: "team" }, true), "Team tree: #14 is private and stays private.");
  assert.equal(treeJoinReason(privateTask, { visibility: "private" }, true), null, "private work joins a private tree");
  assert.equal(treeJoinReason({ id: 1 }, { visibility: "private" }, true), null, "legacy rows carry no scope: nothing to refuse");
  assert.equal(memberJoinReason(privateTask, { visibility: "team" }, true), "Private: can't join a Team tree");
  assert.equal(memberJoinReason(teamTask, { visibility: "private" }, true), "Team work: can't join a private tree");
  assert.equal(memberJoinReason(teamTask, { visibility: "team" }, true), null);
});

test("a new tree takes its root's visibility: the other choice is disabled with why", () => {
  assert.equal(newTreeReason({ id: 14, visibility: "private" }, "private", true), null);
  assert.equal(newTreeReason({ id: 14, visibility: "private" }, "team", true), "A new tree takes its root's visibility: #14 is private.");
  assert.equal(newTreeReason({ id: 12, visibility: "team" }, "private", true), "A new tree takes its root's visibility: #12 is Team work.");
  assert.equal(newTreeReason({ id: 1 }, "private", true), null);
});

test("Add to tree shows the New tree visibility control only inside a team; personal mode shows none", async () => {
  const { readFileSync } = await import("node:fs");
  const drawer = readFileSync(new URL("../src/components/trees/AddToTreeDrawer.tsx", import.meta.url), "utf8");
  assert.match(drawer, /const shownVisibility = teams \? rootVisibility : undefined;/);
  assert.match(drawer, /\{shownVisibility === undefined \? null : \(\s*<FieldGroup start label="Visibility"/);
  assert.match(drawer, /treeMeta\(t, teams\), treeJoinReason\(task, t, teams\)/);
});

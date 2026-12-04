import assert from "node:assert/strict";
import { test } from "node:test";
import {
  actorLabel,
  agentNotePreview,
  agentRunMeta,
  agentRunParts,
  agentRunSummary,
  agentRunView,
  canFinishElsewhere,
  canHandToAgent,
  claimSessionRows,
  handOff,
  finishedElsewhereRequest,
  httpUrl,
  isAgentRun,
  isStaleClaim,
  releaseTitle,
  reporterText,
  sessionUnfollowed,
  taskPickupText,
  treePickupText,
} from "../src/lib/agentRun.ts";

const link = (path) => `http://localhost:7380${path}`;
const NOW = Date.parse("2026-11-20T12:00:00Z");
const run = (extra = {}) => ({
  active: true, actor: "agent", claimedAt: "2026-11-20T11:00:00Z", reportedAt: "2026-11-20T11:48:00Z", endedAt: null, endReason: null,
  session: null, sessionTitle: null, viaTree: false, tookOver: false, exclusive: true, staleAt: "2026-11-20T13:48:00Z", stale: false, lastNote: null,
  reporter: null, sessions: [], ...extra,
});
const task = (extra = {}) => ({ agentRun: null, acceptanceId: null, state: "backlog", treeStatus: null, ...extra });

test("Hand to agent's pickup text names the task or tree, its link, and the claim, work, report loop", () => {
  assert.equal(taskPickupText(link, 12), "Pick up Stage task #12 (http://localhost:7380/tasks/12): claim it, do the work, then report done with a summary.");
  // The tree is run by agent before its text is offered.
  assert.equal(
    treePickupText(link, 4),
    "Pick up Stage tree #4 (http://localhost:7380/trees/4): claim its ready tasks in dependency order and report each one when done.",
  );
  // Links come from the host (a desktop deep link, a served origin).
  assert.match(taskPickupText((p) => `stage:/${p}`, 3), /\(stage:\/\/tasks\/3\)/);
});

test("an agent run is active only while its claim is open", () => {
  assert.equal(isAgentRun(task()), false);
  assert.equal(isAgentRun(task({ agentRun: run() })), true);
  assert.equal(isAgentRun(task({ agentRun: run({ active: false, endReason: "reported" }) })), false);
});

test("the meta line reads who, which session and when it last reported; the user reads you", () => {
  assert.equal(agentRunMeta(run(), NOW), "agent · no session · reported 12m ago");
  assert.equal(agentRunMeta(run({ actor: "user", sessionTitle: "Fix login" }), NOW), "you · Fix login · reported 12m ago");
  assert.equal(actorLabel("agent"), "agent");
  assert.equal(actorLabel("user"), "you");
});

test("a claim quiet past its stale time reads stale, live against now, and never once ended", () => {
  const quiet = run({ reportedAt: "2026-11-20T09:00:00Z", staleAt: "2026-11-20T11:00:00Z" });
  assert.equal(isStaleClaim(run(), NOW), false);
  assert.equal(isStaleClaim(quiet, NOW), true);
  // The boundary is stale: the server marks stale once staleAt has passed or is now.
  assert.equal(isStaleClaim(run({ staleAt: "2026-11-20T12:00:00Z" }), NOW), true);
  // Turns stale between refetches: staleAt, not the server's stale flag, decides.
  assert.equal(isStaleClaim(run({ staleAt: "2026-11-20T12:30:00Z", stale: false }), Date.parse("2026-11-20T12:31:00Z")), true);
  assert.equal(isStaleClaim(run({ active: false, endReason: "reported", staleAt: null }), NOW), false);
  assert.equal(isStaleClaim(null, NOW), false);
  assert.equal(agentRunMeta(quiet, NOW), "agent · no session · stale · reported 3h ago");
  assert.match(releaseTitle(task({ agentRun: quiet }), NOW), /never releases a claim on its own/);
  assert.equal(releaseTitle(task({ agentRun: run() }), NOW), "Hand it back: ends the claim and returns it to backlog");
});

test("finished elsewhere is offered for open work that is agent-run, stuck or ended", () => {
  for (const state of ["running", "needs_input", "failed", "interrupted", "cancelled"]) assert.equal(canFinishElsewhere(task({ state })), true, state);
  for (const state of ["backlog", "launching", "done"]) assert.equal(canFinishElsewhere(task({ state })), false, state);
  assert.equal(canFinishElsewhere(task({ state: "running", agentRun: run() })), true);
  // Accepted work is finished; closed trees cannot be taken over.
  assert.equal(canFinishElsewhere(task({ state: "failed", acceptanceId: 3 })), false);
  assert.equal(canFinishElsewhere(task({ state: "running", agentRun: run(), acceptanceId: 3 })), false);
  assert.equal(canFinishElsewhere(task({ state: "failed", treeStatus: "done" })), false);
  assert.equal(canFinishElsewhere(task({ state: "failed", treeStatus: "open" })), true);
});

test("a session an open agent run took over has no door; other sessions keep theirs", () => {
  assert.equal(sessionUnfollowed(task()), false);
  assert.equal(sessionUnfollowed(task({ agentRun: run() })), false);
  assert.equal(sessionUnfollowed(task({ agentRun: run({ tookOver: true }) })), true);
  assert.equal(sessionUnfollowed(task({ agentRun: run({ tookOver: true, active: false }) })), false);
});

test("the report body completes, trims, omits a blank PR link and keeps its id across retries of the same content", () => {
  const first = finishedElsewhereRequest(9, { summary: "  Shipped it \n", prUrl: " ", commit: "" }, null, NOW);
  assert.equal(first.state, "done");
  assert.equal(first.summary, "Shipped it");
  assert.equal("prUrl" in first, false);
  assert.equal("commit" in first, false);
  assert.equal(first.complete, true);
  assert.match(first.requestId, /^finished-9-[0-9a-z]+-[0-9a-f]{8}$/);
  assert.equal(finishedElsewhereRequest(9, { summary: "Shipped it", prUrl: "", commit: " " }, first, NOW + 5000), first, "same content replays");
  const changed = finishedElsewhereRequest(9, { summary: "Shipped it", prUrl: "https://x/pr/1", commit: "" }, first, NOW);
  assert.notEqual(changed.requestId, first.requestId);
  assert.equal(changed.prUrl, "https://x/pr/1");
  assert.equal(changed.complete, true);
  const withCommit = finishedElsewhereRequest(9, { summary: "Shipped it", prUrl: "https://x/pr/1", commit: " abc1234 " }, changed, NOW);
  assert.notEqual(withCommit.requestId, changed.requestId, "a new commit is new content");
  assert.equal(withCommit.commit, "abc1234");
  assert.equal(finishedElsewhereRequest(9, { summary: "Shipped it", prUrl: "https://x/pr/1", commit: "abc1234" }, withCommit, NOW), withCommit);
});

test("the claim line names the reporter's harness and label, links only an http(s) session, and counts other sessions", () => {
  const desktop = { label: "Fix login", harness: "Claude Desktop", url: "https://claude.ai/chat/1" };
  assert.equal(agentRunMeta(run({ reporter: desktop }), NOW), "agent · Claude Desktop · Fix login · reported 12m ago");
  assert.deepEqual(agentRunParts(run({ reporter: desktop })), { actor: "agent", harness: "Claude Desktop", name: "Fix login", href: "https://claude.ai/chat/1", more: null });
  // The label wins over the session title; a session title stands in for a missing label.
  assert.equal(agentRunParts(run({ reporter: { harness: "Zed" }, sessionTitle: "Login fix" })).name, "Login fix");
  // A URL alone links as "session"; a non-http(s) one is text, never a link.
  assert.deepEqual(agentRunParts(run({ reporter: { url: "https://x/s/1" } })), { actor: "agent", harness: null, name: "session", href: "https://x/s/1", more: null });
  assert.deepEqual(agentRunParts(run({ reporter: { url: "javascript:alert(1)" } })), { actor: "agent", harness: null, name: "javascript:alert(1)", href: null, more: null });
  // A harness alone needs no stand-in name; "no session" only when nothing names the claimant.
  assert.equal(agentRunMeta(run({ reporter: { harness: "Cursor" } }), NOW), "agent · Cursor · reported 12m ago");
  assert.equal(agentRunMeta(run({ session: { connectionId: 1, externalSessionId: "s-1" } }), NOW), "agent · session · reported 12m ago");
  const attached = { session: null, sessionTitle: null, reporter: { label: "tests" }, actor: "agent", attachedAt: "2026-11-20T11:30:00Z" };
  assert.equal(agentRunMeta(run({ reporter: desktop, sessions: [attached] }), NOW), "agent · Claude Desktop · Fix login · +1 session · reported 12m ago");
  assert.equal(agentRunParts(run({ sessions: [attached, attached] })).more, "+2 sessions");
});

test("the Sessions list shows the claimant then attached sessions, only once another session is listed", () => {
  assert.deepEqual(claimSessionRows(run({ reporter: { label: "lead" } })), []);
  const rows = claimSessionRows(
    run({
      reporter: { label: "Fix login", harness: "Claude Desktop", url: "https://claude.ai/chat/1" },
      sessions: [
        { session: { connectionId: 1, externalSessionId: "sub-1" }, sessionTitle: null, reporter: null, actor: "user", attachedAt: "2026-11-20T11:30:00Z" },
        { session: null, sessionTitle: null, reporter: { harness: "Cursor", url: "ssh://box" }, actor: "agent", attachedAt: "2026-11-20T11:40:00Z" },
      ],
    }),
  );
  assert.deepEqual(rows, [
    { key: "claimant", verb: "claimed", at: "2026-11-20T11:00:00Z", actor: "agent", harness: "Claude Desktop", name: "Fix login", href: "https://claude.ai/chat/1" },
    { key: "attached-0", verb: "attached", at: "2026-11-20T11:30:00Z", actor: "you", harness: null, name: "sub-1", href: null },
    { key: "attached-1", verb: "attached", at: "2026-11-20T11:40:00Z", actor: "agent", harness: "Cursor", name: "ssh://box", href: null },
  ]);
});

test("a reporter in evidence reads label (harness), linked only when its url is http(s)", () => {
  assert.deepEqual(reporterText({ label: "Fix login", harness: "Claude Desktop", url: "https://claude.ai/chat/1" }), { text: "Fix login (Claude Desktop)", href: "https://claude.ai/chat/1" });
  assert.deepEqual(reporterText({ harness: "Cursor" }), { text: "Cursor", href: null });
  assert.deepEqual(reporterText({ url: "file:///tmp/x" }), { text: "file:///tmp/x", href: null });
});

test("only http(s) PR links become links", () => {
  assert.equal(httpUrl("https://github.com/o/r/pull/1"), "https://github.com/o/r/pull/1");
  assert.equal(httpUrl("HTTP://x"), "HTTP://x");
  assert.equal(httpUrl("javascript:alert(1)"), null);
  assert.equal(httpUrl("#42"), null);
  assert.equal(httpUrl(undefined), null);
});

const open = (extra = {}) => task({ archivedAt: null, ...extra });

test("Hand to agent is offered on open work an agent could take, never on agent-run, completed, archived or closed work", () => {
  for (const state of ["backlog", "failed", "interrupted", "cancelled"]) assert.equal(canHandToAgent(open({ state })), true, state);
  for (const state of ["launching", "running", "needs_input", "done"]) assert.equal(canHandToAgent(open({ state })), false, state);
  assert.equal(canHandToAgent(open({ state: "failed", agentRun: run() })), false, "already agent-run");
  assert.equal(canHandToAgent(open({ state: "failed", agentRun: run({ active: false, endReason: "reported" }) })), true, "a reported run that failed can go again");
  assert.equal(canHandToAgent(open({ acceptanceId: 3 })), false);
  assert.equal(canHandToAgent(open({ archivedAt: "2026-11-20T00:00:00Z" })), false);
  assert.equal(canHandToAgent(open({ treeStatus: "done" })), false);
  assert.equal(canHandToAgent(open({ treeStatus: "open" })), true);
});

const handTask = (extra = {}) => ({ state: "backlog", runBy: "stage", treeId: null, treeTitle: null, ...extra });

test("handing off switches a backlog standalone task, asks to switch a member's tree, and claims work that ran as is", () => {
  assert.deepEqual(handOff(handTask()), { kind: "task" });
  assert.deepEqual(handOff(handTask({ treeId: 4, treeTitle: "Ship auth" })), { kind: "tree", treeId: 4, treeTitle: "Ship auth" });
  assert.deepEqual(handOff(handTask({ treeId: 4 })), { kind: "tree", treeId: 4, treeTitle: "tree 4" });
  assert.deepEqual(handOff(handTask({ runBy: "agent" })), { kind: "none" });
  assert.deepEqual(handOff(handTask({ runBy: "agent", treeId: 4 })), { kind: "none" });
  assert.deepEqual(handOff(handTask({ state: "failed", treeId: 4 })), { kind: "none" }, "a takeover needs no switch");
});

test("an agent-run row previews its latest note; the Agent view opens for open and reported claims", () => {
  assert.equal(agentNotePreview(task()), null);
  assert.equal(agentNotePreview(task({ agentRun: run() })), null);
  assert.equal(agentNotePreview(task({ agentRun: run({ lastNote: { preview: "Tests pass; opening the PR", at: "2026-11-20T11:48:00Z" } }) })), "Tests pass; opening the PR");
  assert.equal(agentRunView(task()), false);
  assert.equal(agentRunView(task({ agentRun: run() })), true);
  assert.equal(agentRunView(task({ agentRun: run({ active: false, endReason: "reported" }) })), true);
});

test("the Agent view says why there is no session, and how a reported run ended", () => {
  assert.equal(agentRunSummary(task(), NOW), null);
  assert.match(agentRunSummary(task({ state: "running", agentRun: run() }), NOW) ?? "", /^Stage launches and watches no session for this task/);
  const ended = run({ active: false, endReason: "reported", endedAt: "2026-11-20T09:00:00Z", staleAt: null });
  assert.equal(agentRunSummary(task({ state: "done", agentRun: ended }), NOW), "Reported done by agent 3h ago. Stage followed no session for this run.");
  assert.equal(agentRunSummary(task({ state: "failed", agentRun: { ...ended, actor: "user" } }), NOW), "Reported failed by you 3h ago. Stage followed no session for this run.");
});

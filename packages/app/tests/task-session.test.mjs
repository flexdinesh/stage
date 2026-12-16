import assert from "node:assert/strict";
import { test } from "node:test";
import { readFileSync } from "node:fs";
import {
  canInteractLive, canReadAttempt, canReadLive, PRIVATE_SESSION_HINT, PRIVATE_SESSION_TEXT, reportPrefill, rowPreview, sessionRefPath, treeSessionPath, WAITING_ELSEWHERE,
} from "../src/lib/liveAccess.ts";
import { NO_RESULT, plainSummary, prLabel, resultFields, resultPanel } from "../src/lib/result.ts";
import { matchRoutes } from "react-router";
import { parseAttempt, requestsPath, taskPath, taskSessionPath } from "../src/lib/taskSession.ts";

test("Task, current Session and historical reference paths share the task layout", () => {
  const routes = [{
    path: "/tasks/:id",
    children: [{ index: true, id: "task" }, { path: "session/:attempt?", id: "session" }],
  }];
  for (const [path, tab, attempt] of [
    [taskPath(533), "task", undefined],
    [taskSessionPath(533), "session", undefined],
    [taskSessionPath(533, 0), "session", 0],
    [taskSessionPath(533, 2), "session", 2],
    [requestsPath(533), "session", undefined],
  ]) {
    const match = matchRoutes(routes, path)?.at(-1);
    assert.equal(match?.route.id, tab);
    assert.equal(match?.params.id, "533");
    assert.equal(parseAttempt(match?.params.attempt), attempt);
  }
});

test("attempt parsing rejects non-decimal and unsafe indices", () => {
  for (const invalid of ["", "-1", "2.5", "1e2", "0x2", "9007199254740992"]) {
    assert.equal(parseAttempt(invalid), null);
  }
});

// Teams v1 live session privacy and published results (#900, #901, #908).

const SECRET = "SENTINEL-PRIVATE-REPLY-908";
const bob = { liveAccess: { read: true, interact: true } };
const bobAgent = { liveAccess: { read: true, interact: false } };
const alice = { liveAccess: { read: false, interact: false } };

test("off Teams every session view and read stays as before; on Teams only the initiator, and a missing flag is denied", () => {
  for (const task of [{}, alice, bob]) {
    assert.equal(canReadLive(task, false), true);
    assert.equal(canInteractLive(task, false), true);
  }
  assert.equal(canReadAttempt({}, false), true);
  assert.equal(canReadLive(bob, true), true, "Bob initiated: reads");
  assert.equal(canInteractLive(bob, true), true, "and answers in person");
  assert.equal(canReadLive(bobAgent, true), true);
  assert.equal(canInteractLive(bobAgent, true), false, "his agent reads only");
  assert.equal(canReadLive(alice, true), false, "Alice owns the machine, not the run");
  assert.equal(canReadLive({}, true), false, "no initiator evidence: denied");
  assert.equal(canInteractLive({}, true), false);
  assert.equal(canReadAttempt({ readable: true }, true), true);
  assert.equal(canReadAttempt({ readable: false }, true), false, "past attempts are decided one by one");
  assert.equal(canReadAttempt({}, true), false);
  assert.equal(canReadAttempt(undefined, true), false);
});

test("the selected tree task links only to a readable harness session", () => {
  const task = { id: 12, session: { connectionId: 4, externalSessionId: "thread" }, agentRun: null };
  assert.equal(treeSessionPath(task, false), "/tasks/12/session");
  assert.equal(treeSessionPath({ ...task, ...bob }, true), "/tasks/12/session");
  assert.equal(treeSessionPath({ ...task, ...alice }, true), null);
  assert.equal(treeSessionPath(task, true), null);
  assert.equal(treeSessionPath({ ...task, session: null }, false), null);
  assert.equal(treeSessionPath({ ...task, agentRun: { active: true, tookOver: true } }, false), null);
});

test("the private session words name nobody and no session", () => {
  for (const text of [PRIVATE_SESSION_TEXT, PRIVATE_SESSION_HINT, WAITING_ELSEWHERE]) {
    assert.doesNotMatch(text, /\d|session id|thread|Bob|Alice|\//i);
  }
});

test("session references open the session for its reader, else the task (Teams); elsewhere the session as before", () => {
  assert.equal(sessionRefPath({ taskId: 12, attempt: 2, readable: true }, true), "/tasks/12/session/2");
  assert.equal(sessionRefPath({ taskId: 12, attempt: 2, readable: false }, true), "/tasks/12");
  assert.equal(sessionRefPath({ taskId: 12 }, true), "/tasks/12", "a missing flag on Teams opens the task");
  assert.equal(sessionRefPath({ taskId: 12, attempt: 2 }, false), "/tasks/12/session/2");
});

const done = (extra) => ({ state: "done", lastWordPreview: null, ...extra });

test("row previews: a raw reply only for its reader; everyone else on Teams reads the published summary or nothing", () => {
  assert.equal(rowPreview(done({ ...bob, lastWordPreview: SECRET }), true), SECRET, "Bob's own reply");
  assert.equal(rowPreview(done({ ...alice, result: { summary: "Shipped", source: "report", publishedAt: "" } }), true), "Shipped");
  assert.equal(rowPreview(done({ ...alice, lastWordPreview: SECRET, result: { summary: "Shipped", source: "report", publishedAt: "" } }), true), "Shipped",
    "a reply that reached a denied row anyway is never shown");
  assert.equal(rowPreview(done({ ...alice, lastWordPreview: SECRET }), true), null);
  assert.equal(rowPreview(done({ lastWordPreview: SECRET }), true), null, "no flag: no reply");
  assert.equal(rowPreview(done({ lastWordPreview: "legacy" }), false), "legacy");
  assert.equal(rowPreview(done({ result: { summary: "Shipped", source: "report", publishedAt: "" } }), false), "Shipped",
    "personal mode previews the published summary when there is no reply, as on Teams");
});

test("a report's summary prefill reads the reply only for its reader; others start from the published summary", () => {
  const task = { state: "done", lastWordPreview: SECRET, result: { summary: "Shipped", source: "report", publishedAt: "" } };
  assert.equal(reportPrefill({ ...task, ...bob }, "full reply", true), "full reply");
  assert.equal(reportPrefill({ ...task, ...bob }, undefined, true), SECRET);
  assert.equal(reportPrefill({ ...task, ...alice }, SECRET, true), "Shipped");
  assert.equal(reportPrefill({ ...task, ...alice, result: undefined }, SECRET, true), undefined);
  assert.equal(reportPrefill({ ...task }, undefined, false), SECRET, "legacy unchanged");
});

test("the Result panel shows a published result and says none only once the run finished, in personal mode as in a team", () => {
  const result = { summary: "Shipped", source: "report", publishedAt: "2026-12-14T10:00:00Z" };
  assert.equal(resultPanel({ status: "running", acceptanceId: null }), null, "nothing to publish yet");
  assert.equal(resultPanel({ status: "running", acceptanceId: null, result }), "result", "published while held for review");
  assert.equal(resultPanel({ status: "to_review", acceptanceId: null }), "none");
  assert.equal(resultPanel({ status: "completed", acceptanceId: 4 }), "none");
  assert.equal(resultPanel({ status: "failed", acceptanceId: null }), null, "a failed run publishes nothing and claims nothing");
  // Results are not team UX: nothing about the active team decides the panel.
  assert.match(src("pages/TaskDetailPage.tsx"), /resultPanel\(task\)/);
  assert.match(src("components/trees/TreeNodePanel.tsx"), /resultPanel\(task\)/);
  assert.equal(NO_RESULT, "No result published.");
});

test("result fields render only what was returned; incomplete results omit the rest", () => {
  assert.deepEqual(resultFields({ source: "snapshot", publishedAt: "" }), { summary: null, pr: null, commit: null, links: [] });
  const full = resultFields({
    summary: "  Shipped the API.  ",
    prUrl: "https://github.com/o/r/pull/9",
    commit: "abc1234def5678",
    links: [{ label: "CI", url: "https://ci.example/run/1" }, { label: "", url: "https://docs.example/x" }, { label: "local", url: "file:///home/x" }],
    source: "report",
    publishedAt: "",
  });
  assert.equal(full.summary, "Shipped the API.");
  assert.deepEqual(full.pr, { href: "https://github.com/o/r/pull/9", label: "o/r#9" });
  assert.deepEqual(full.commit, { full: "abc1234def5678", short: "abc1234" });
  assert.deepEqual(full.links, [{ label: "CI", href: "https://ci.example/run/1" }, { label: "docs.example/x", href: "https://docs.example/x" }],
    "a non-http link is dropped");
  assert.equal(prLabel("https://gitlab.example/g/p/-/merge_requests/3"), "g/p#3");
  assert.equal(prLabel("https://review.example/c/77"), "review.example/c/77");
});

const src = (path) => readFileSync(new URL(`../src/${path}`, import.meta.url), "utf8");

test("a denied viewer's Session view mounts no session read or control", () => {
  const view = src("components/session/SessionView.tsx");
  const gate = view.match(/export function SessionView[\s\S]*?\n}\n/)?.[0] ?? "";
  assert.match(gate, /canReadLive\(task, teams\)/);
  assert.match(gate, /canReadAttempt\(/);
  assert.match(gate, /readable \? <HarnessSessionView[^>]*\/> : <PrivateSessionView/);
  const denied = view.match(/function PrivateSessionView[\s\S]*?\n}\n/)?.[0] ?? "";
  assert.notEqual(denied, "");
  for (const read of ["useSessionRequests", "useTaskActivity", "useTaskSession", "useTaskActions", "useSessionPushRefresh", "useStopTask", "SessionComposer",
    "SessionQueue", "RequestsPanel", "LastWordPanel", "SessionActionButton", "sessionId=", "useConnectionCapabilities"]) {
    assert.ok(!denied.includes(read), `PrivateSessionView must not use ${read}`);
  }
});

test("rows, tree actions, the palette, notifications and chips gate session reads and doors on live access", () => {
  const row = src("components/TaskList.tsx");
  assert.match(row, /useSessionRequests\(\{ taskId: agentRun \|\| canInteractLive\(task, teams\) \? task\.id : null/);
  assert.match(row, /sessionUnfollowed\(task\) \|\| !live \? null : destination/);
  assert.match(row, /rowPreview\(task, teams\)/);
  assert.match(src("components/trees/TreeNode.tsx"), /sessionUnfollowed\(task\) \|\| !live \? null : destination/);
  assert.match(src("components/CommandPalette.tsx"), /sessionUrl: canReadLive\(t, teams\) \? destination\(t\) : null/);
  assert.match(src("components/Notifications.tsx"), /taskId: notificationRequestsTask\(n, teams\)/);
  assert.match(src("components/StateControl.tsx"), /reportPrefill\(task, reply, teams\)/);
  assert.match(src("pages/SessionRefPage.tsx"), /sessionRefPath\(/);
});

test("the compact result reads a Markdown summary as plain words", () => {
  assert.equal(plainSummary("Shipped the **team inbox** API.\n\n- Scoped entries by `team`\n- See [notes](https://x.example)"), "Shipped the team inbox API. Scoped entries by team See notes");
  assert.equal(plainSummary("# Done\n```\ncode\n```"), "Done code");
});

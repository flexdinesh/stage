import assert from "node:assert/strict";
import { test } from "node:test";
import { blockedStartModes, planningMode, reviewChoice, scheduleBody, scheduleUpdateBody, taskCreateBody, taskUpdateBody, taskWorkspaceLocation, availableTaskWorkspaces, blockedTaskWorkspaces, suggestedTaskWorkspace, editedProject, workspaceLine, matchingTaskWorkspace, workspaceIdentity, parseLastDestination, projectConnections, projectRecency, startingConnection, noMatchingWorkspace, fallbackHint, autoHome, machineHarness, rememberDestination } from "../src/lib/taskForm.ts";
import { createVisibility, visibilityHint, visibilityLine } from "../src/lib/visibility.ts";

test("going offline parks immediate work and leaves schedules intact", () => {
  assert.equal(planningMode("now", true), "backlog");
  assert.equal(planningMode("repeat", true), "repeat");
  assert.equal(planningMode("now", false), "now");
  assert.equal(planningMode("backlog", false), "backlog");
});
import { setOption } from "../src/lib/options.ts";

const config = { model: "m", options: [], permission: "", mode: "" };
const template = { projectId: 1, title: "T", prompt: "P", connectionId: 3, workspaceId: "ws_saved", executionConfig: config };
const task = {
  ...template,
  id: 7,
  bindingId: null,
  attachments: [],
  runBy: "stage",
  review: null,
  treeId: null,
};
const update = (patch) => ({
  before: task,
  full: true,
  template,
  attachmentIds: [],
  runBy: null,
  review: null,
  ...patch,
});

test("taskCreateBody: start now, or join a tree with needs; runBy only for a standalone agent-run task", () => {
  const base = { notes: "n", attachmentIds: [], startNow: true, tree: undefined, runBy: "stage", review: "inherit" };
  assert.deepEqual(taskCreateBody(template, base), { ...template, initialNote: "n", start: true });
  assert.deepEqual(taskCreateBody(template, { ...base, attachmentIds: [4] }), { ...template, initialNote: "n", attachmentIds: [4], start: true });
  assert.deepEqual(taskCreateBody(template, { ...base, startNow: false, tree: { treeId: 9, needs: [5] }, runBy: "agent" }), {
    ...template,
    initialNote: "n",
    start: false,
    treeId: 9,
    needs: [5],
  });
  assert.deepEqual(taskCreateBody(template, { ...base, runBy: "agent" }), { ...template, initialNote: "n", start: true, runBy: "agent" });
});

test("scheduleBody carries the template, notes, images and repeat", () => {
  assert.deepEqual(scheduleBody(template, { notes: "n", attachmentIds: [1], cron: "0 9 * * *", tz: "UTC", runBy: "stage" }), {
    ...template,
    notes: "n",
    attachmentIds: [1],
    cron: "0 9 * * *",
    tz: "UTC",
    runBy: "stage",
  });
});

test("a schedule run by agent needs no harness: it saves live, and an edit sends a run by switch", () => {
  const none = { projectId: 1, title: "T", prompt: "", connectionId: null };
  const timing = { notes: "", attachmentIds: [], cron: "0 9 * * *", tz: "UTC" };
  const agent = scheduleBody(none, { ...timing, runBy: "agent" });
  assert.equal(agent.runBy, "agent");
  assert.equal("paused" in agent, false);
  const before = { ...agent, bindingId: null, attachments: [], paused: false };
  assert.deepEqual(scheduleUpdateBody(before, scheduleBody(none, { ...timing, runBy: "agent" })), {});
  // Back to Stage with no harness: it pauses in the same request.
  assert.deepEqual(scheduleUpdateBody(before, scheduleBody(none, { ...timing, runBy: "stage" })), { runBy: "stage", paused: true });
});

test("taskUpdateBody sends only edited fields; a task past backlog sends its title", () => {
  assert.deepEqual(taskUpdateBody(update({ template: { ...template, title: "New" } })), { title: "New" });
  assert.deepEqual(taskUpdateBody(update({})), {});
  assert.deepEqual(taskUpdateBody(update({ full: false, template: { ...template, title: "X" } })), { title: "X" });
});

test("a connection change sends reset options without altering unrelated task fields", () => {
  const executionConfig = { model: "", options: [], permission: "", mode: "" };
  const next = { ...template, connectionId: 4, executionConfig };
  assert.deepEqual(taskUpdateBody(update({ template: next })), { connectionId: 4, executionConfig });
});

test("task and schedule payloads pin the exact workspace and backlog can explicitly clear it", () => {
  const taskState = { notes: "", attachmentIds: [], startNow: false, tree: undefined, runBy: "stage", review: "inherit" };
  const scheduleState = { notes: "", attachmentIds: [], cron: "0 9 * * *", tz: "UTC", runBy: "stage" };
  const pin = { ...template, workspaceId: "ws_unbound" };
  assert.equal(taskCreateBody(pin, taskState).workspaceId, pin.workspaceId);
  assert.equal(scheduleBody(pin, scheduleState).workspaceId, pin.workspaceId);
  assert.equal(taskCreateBody({ ...template, workspaceId: null }, taskState).workspaceId, null);
  assert.deepEqual(taskUpdateBody(update({ template: { ...template, workspaceId: null } })), {
    workspaceId: null,
    executionConfig: config,
  });
});

test("an exact task edit sends the pin and scoped config only when choosing a replacement", () => {
  const before = { ...task, bindingId: 42, workspaceId: "ws_saved" };
  const next = { projectId: before.projectId, title: "Renamed", prompt: before.prompt, connectionId: before.connectionId, workspaceId: before.workspaceId, executionConfig: config };
  assert.deepEqual(taskUpdateBody(update({ before, template: next })), { title: "Renamed" });
  assert.deepEqual(taskUpdateBody(update({ before, template: { ...next, title: before.title, workspaceId: "ws_unbound" } })), {
    workspaceId: "ws_unbound",
    executionConfig: config,
  });
});

test("a schedule edit preserves the saved workspace and repeat until changed", () => {
  const timing = { notes: "n", attachmentIds: [], cron: "0 9 * * 0", tz: "UTC", runBy: "stage" };
  const next = { projectId: 1, title: "New", prompt: "P", connectionId: 3, workspaceId: "ws_saved", executionConfig: config };
  const before = { ...scheduleBody(next, timing), title: "T", cron: "00 09 * * 7", bindingId: 42, attachments: [] };
  assert.deepEqual(scheduleUpdateBody(before, scheduleBody(next, timing)), { title: "New" });
  const replacement = { ...next, title: before.title, connectionId: 4, workspaceId: "ws_unbound" };
  assert.deepEqual(scheduleUpdateBody(before, scheduleBody(replacement, timing)), {
    connectionId: 4,
    workspaceId: "ws_unbound",
    executionConfig: config,
  });
});

test("workspace choices use only ready, eligible rows on the selected connection", () => {
  const linked = { workspaceId: "ws_linked", connectionId: 3, projectId: 5, groupProjectId: 5, title: "Linked", workspace: "/linked", available: true };
  const unbound = { ...linked, groupProjectId: null, workspaceId: "ws_unbound", title: "Alone" };
  const foreign = { ...linked, connectionId: 4 };
  const archived = { ...linked, workspaceId: "ws_archived", harnessArchived: true };
  const missing = { ...linked, workspaceId: "ws_missing", available: false };
  const inventory = { workspaces: [unbound, foreign, linked, archived, missing], inventory: { state: "ready" } };

  const choices = availableTaskWorkspaces(inventory, 3, 5);
  assert.deepEqual(choices, [linked, unbound]);
  assert.equal(suggestedTaskWorkspace(choices, 5), linked);
  assert.equal(suggestedTaskWorkspace(choices, 6), undefined);
  assert.equal(suggestedTaskWorkspace(choices, undefined), undefined);
  assert.equal(suggestedTaskWorkspace([unbound], undefined), unbound);
  assert.equal(suggestedTaskWorkspace([unbound], 5), undefined);
  const regrouped = { ...linked, groupProjectId: 6 };
  assert.equal(suggestedTaskWorkspace([regrouped], 5), undefined);
  assert.equal(suggestedTaskWorkspace([regrouped], 6), regrouped);
  assert.deepEqual(availableTaskWorkspaces(inventory, 4, undefined), [foreign]);
  for (const state of ["pending", "refreshing", "stale", "unavailable", "retired"]) {
    assert.deepEqual(availableTaskWorkspaces({ ...inventory, inventory: { state } }, 3, 5), []);
  }
  // Offline: the last complete refresh stays choosable (rows the server marked unavailable stay out).
  assert.deepEqual(availableTaskWorkspaces({ ...inventory, inventory: { state: "offline" } }, 3, 5), [linked, unbound]);
});

test("changing connection finds the same workspace on the other machine", () => {
  const remote = "github.com/acme/stage";
  const here = { workspaceId: "ws_a", connectionId: 4, title: "stage", workspace: "/home/user/stage", remote, identityKey: `remote:${remote}#.`, groupProjectId: 7 };
  const there = { ...here, workspaceId: "ws_b", connectionId: 5, workspace: "/Users/user/workspace/stage" };
  const other = { ...there, workspaceId: "ws_c", title: "web", remote: "github.com/acme/web", identityKey: "remote:github.com/acme/web#.", groupProjectId: 8 };
  const like = workspaceIdentity(here);
  assert.equal(matchingTaskWorkspace([other, there], like), there);
  // Two checkouts of one repository: the title decides, and a tie matches nothing.
  const fork = { ...there, workspaceId: "ws_d", title: "stage-old", workspace: "/old" };
  assert.equal(matchingTaskWorkspace([fork, there], like), there);
  assert.equal(matchingTaskWorkspace([there, { ...there, workspaceId: "ws_e" }], like), undefined);
  // Without shared identity evidence: the same title in the same repository or project.
  const plain = { ...there, identityKey: "directory:9:/Users/user/workspace/stage" };
  assert.equal(matchingTaskWorkspace([plain, other], like), plain);
  const unattested = { ...plain, remote: "" };
  assert.equal(matchingTaskWorkspace([unattested], like), unattested);
  assert.equal(matchingTaskWorkspace([{ ...plain, remote: "", groupProjectId: null }], like), undefined);
  assert.equal(matchingTaskWorkspace([{ ...plain, title: "Stage app" }], like), undefined);
  assert.equal(matchingTaskWorkspace([], like), undefined);
});

test("connections with the project are those listing an available workspace in it, in picker order", () => {
  const destinations = [
    { connectionId: 6, workspaceId: "a", groupProjectId: 7, available: true },
    { connectionId: 4, workspaceId: "b", groupProjectId: 7, available: true },
    { connectionId: 5, workspaceId: "c", groupProjectId: 7, available: false, reason: "Not trusted" },
    { connectionId: 5, workspaceId: "d", groupProjectId: 8, available: true },
    { connectionId: 9, workspaceId: "e", groupProjectId: 7, available: true },
  ];
  assert.deepEqual(projectConnections([4, 5, 6], destinations, 7), [4, 6]);
  assert.deepEqual(projectConnections([4, 5, 6], destinations, 8), [5]);
  assert.deepEqual(projectConnections([4, 5, 6], destinations, 1), []);
});

test("project recency is the connection's newest task in the project", () => {
  const row = { connectionId: 4, groupProjectId: 7, lastTaskAt: "2026-12-01T00:00:00Z" };
  const inventory = { workspaces: [
    row,
    { ...row, lastTaskAt: "2026-12-10T00:00:00Z" },
    { ...row, groupProjectId: 8, lastTaskAt: "2026-12-12T00:00:00Z" },
    { ...row, connectionId: 5, lastTaskAt: "2026-12-13T00:00:00Z" },
    { ...row, lastTaskAt: null },
  ] };
  assert.equal(projectRecency(inventory, 4, 7), Date.parse("2026-12-10T00:00:00Z"));
  assert.equal(projectRecency(inventory, 4, 9), -Infinity);
  assert.equal(projectRecency(undefined, 4, 7), -Infinity);
});

const startFrom = (s) => startingConnection({ start: 5, defaultId: null, projectId: 7, candidates: [], recency: undefined, ...s });

test("a new form opens on its start unless the project lives only on other connections", () => {
  // Kept: no project, no harness yet, the start has the project, or nothing has it.
  assert.deepEqual(startFrom({ projectId: undefined, candidates: [4] }), { connectionId: 5, fellBackFrom: null });
  assert.deepEqual(startFrom({ start: null, candidates: [4] }), { connectionId: null, fellBackFrom: null });
  assert.deepEqual(startFrom({ candidates: [4, 5] }), { connectionId: 5, fellBackFrom: null });
  assert.deepEqual(startFrom({ candidates: [] }), { connectionId: 5, fellBackFrom: null });
  // Fallback: the default, else the only one, else the newest task, else picker order.
  assert.deepEqual(startFrom({ candidates: [4, 6], defaultId: 6 }), { connectionId: 6, fellBackFrom: 5 });
  assert.deepEqual(startFrom({ candidates: [4], defaultId: 5 }), { connectionId: 4, fellBackFrom: 5 });
  assert.equal(startFrom({ candidates: [4, 6] }), undefined);
  const at = { 4: 1, 6: 2, 8: 2 };
  assert.deepEqual(startFrom({ candidates: [4, 6, 8], recency: (id, project) => (project === 7 ? at[id] : 0) }), { connectionId: 6, fellBackFrom: 5 });
  assert.deepEqual(startFrom({ candidates: [4, 6], recency: () => -Infinity }), { connectionId: 4, fellBackFrom: 5 });
});

test("misses and fallbacks say where", () => {
  assert.equal(noMatchingWorkspace("devbox"), "No matching workspace on devbox. Choose one.");
  assert.equal(fallbackHint("stage", "T3 · travelbook", "T3 · devbox"), "No stage workspace on T3 · travelbook. Using T3 · devbox.");
  assert.equal(fallbackHint(undefined, "T3 · travelbook", "T3 · devbox"), "No project workspace on T3 · travelbook. Using T3 · devbox.");
});

test("the last destination reads back from preference storage, or not at all", () => {
  const workspace = { identityKey: "remote:r#.", title: "stage", remote: "r", groupProjectId: 7 };
  const last = { connectionId: 5, auto: true, workspace, harnesses: { 2: "codex" } };
  assert.deepEqual(parseLastDestination(JSON.stringify(last)), last);
  // Saved before Auto and each machine's harness were kept.
  assert.deepEqual(parseLastDestination(JSON.stringify({ connectionId: 5, workspace })), { connectionId: 5, auto: false, workspace, harnesses: {} });
  assert.deepEqual(parseLastDestination(JSON.stringify({ connectionId: 5, workspace: { title: 3 }, harnesses: { 2: 3, 4: "t3" } })),
    { connectionId: 5, auto: false, workspace: null, harnesses: { 4: "t3" } });
  // "No harness yet" was once remembered: it names no machine to open on.
  assert.equal(parseLastDestination(JSON.stringify({ connectionId: null, workspace })), null);
  for (const raw of [null, "", "{", "5", "null", "{}", JSON.stringify({ connectionId: "5" }), JSON.stringify({ connectionId: 1.5 })]) {
    assert.equal(parseLastDestination(raw), null);
  }
});

test("creating work remembers its destination and the harness on that machine; Auto names no machine", () => {
  const studio = { id: 5, machineId: 1, harness: "codex" };
  const first = rememberDestination(null, { connection: studio, auto: false, workspace: null });
  assert.deepEqual(first, { connectionId: 5, auto: false, workspace: null, harnesses: { 1: "codex" } });
  const second = rememberDestination(first, { connection: { id: 8, machineId: 2, harness: "t3" }, auto: false, workspace: null });
  assert.deepEqual(second.harnesses, { 1: "codex", 2: "t3" });
  assert.deepEqual(rememberDestination(second, { connection: { ...studio, id: 4, harness: "t3" }, auto: true, workspace: null }),
    { connectionId: 4, auto: true, workspace: null, harnesses: { 1: "codex", 2: "t3" } });
});

test("picking a machine keeps the harness, else takes the one last used there, else the first", () => {
  assert.equal(machineHarness(["t3", "codex"], "codex", "t3"), "codex");
  assert.equal(machineHarness(["t3", "codex"], "opencode", "codex"), "codex");
  assert.equal(machineHarness(["t3", "codex"], "opencode", "claude"), "t3");
  assert.equal(machineHarness(["t3", "codex"], null, undefined), "t3");
  assert.equal(machineHarness([], "t3", undefined), undefined);
});

test("Auto reads its workspace on a machine that runs now and has the project, the current one first", () => {
  const choices = [{ id: 1, machineId: 1, harness: "t3" }, { id: 2, machineId: 2, harness: "t3" }, { id: 3, machineId: 3, harness: "t3" }, { id: 4, machineId: 1, harness: "codex" }];
  const home = (s) => autoHome({ harness: "t3", choices, runnable: () => true, candidates: [], current: null, ...s });
  assert.equal(home({ current: 2 }), 2);
  assert.equal(home({ current: 4 }), 1);
  assert.equal(home({ current: 1, candidates: [2, 3] }), 2);
  assert.equal(home({ current: 3, candidates: [2, 3] }), 3);
  assert.equal(home({ current: 1, runnable: (c) => c.id !== 1 }), 2);
  assert.equal(home({ current: 2, runnable: () => false }), 2);
  assert.equal(home({ harness: "opencode" }), null);
});

test("workspaces the harness won't start in are listed apart, never chosen or suggested", () => {
  const reason = "Not trusted in Claude Code. Run claude in this folder once and accept the trust prompt, then refresh.";
  const open = { workspaceId: "ws_open", connectionId: 3, groupProjectId: 5, title: "Open", workspace: "/open", available: true, blockedReason: "" };
  const lab = { ...open, workspaceId: "ws_lab", title: "Lab", workspace: "/lab", blockedReason: reason };
  const archivedLab = { ...lab, workspaceId: "ws_old", harnessArchived: true };
  const inventory = { workspaces: [lab, open, archivedLab], inventory: { state: "ready" } };
  assert.deepEqual(availableTaskWorkspaces(inventory, 3, 5), [open]);
  assert.deepEqual(blockedTaskWorkspaces(inventory, 3, 5), [lab]);
  assert.equal(suggestedTaskWorkspace(availableTaskWorkspaces({ ...inventory, workspaces: [lab] }, 3, 5), 5), undefined);
  assert.deepEqual(blockedTaskWorkspaces({ ...inventory, inventory: { state: "stale" } }, 3, 5), []);
});

const row = (id, title, groupProjectId, lastTaskAt, blockedReason = "") => ({
  workspaceId: id, connectionId: 3, groupProjectId, title, workspace: `/w/${id}`, available: true, blockedReason, lastTaskAt,
});

test("workspaces list the project's first, then by their newest Stage task, then never-used A-Z", () => {
  const quiet = row("quiet", "Alpha", 5, null);
  const recent = row("recent", "Zeta", 5, "2026-12-09T10:00:00.5Z");
  const older = row("older", "Beta", 5, "2026-12-09T10:00:00.25Z");
  const otherRecent = row("other-recent", "Yak", 6, "2026-12-09T11:00:00Z");
  const otherQuiet = row("other-quiet", "Bravo", 6, null);
  const untrusted = row("untrusted", "Aardvark", 6, "2026-12-09T12:00:00Z", "Not trusted.");
  const inventory = { workspaces: [quiet, otherQuiet, older, untrusted, otherRecent, recent], inventory: { state: "ready" } };

  // Times compare as instants, not strings: ".5Z" is later than ".25Z" though it sorts first as text.
  assert.deepEqual(availableTaskWorkspaces(inventory, 3, 5), [recent, older, quiet, otherRecent, otherQuiet]);
  assert.deepEqual(availableTaskWorkspaces(inventory, 3, undefined), [otherRecent, recent, older, quiet, otherQuiet]);
  assert.deepEqual(blockedTaskWorkspaces(inventory, 3, 5), [untrusted]);
  // Recency never prefills: only a sole candidate does.
  assert.equal(suggestedTaskWorkspace(availableTaskWorkspaces(inventory, 3, 5), 5), undefined);
});

test("task workspace display keeps the recorded path or pathless external identity", () => {
  const workspace = { bindingId: 42, path: "/original", externalId: "checkout-2", source: "pinned" };
  assert.equal(taskWorkspaceLocation(workspace), "/original");
  assert.equal(taskWorkspaceLocation({ ...workspace, path: "" }), "checkout-2");
  assert.equal(taskWorkspaceLocation({ bindingId: 42, path: "", source: "pinned" }), "Binding #42");
});

test("no harness yet: a task and a schedule send connectionId null, never 0, and no workspace or config", () => {
  const none = { projectId: 1, title: "T", prompt: "", connectionId: null };
  const taskState = { notes: "", attachmentIds: [], timed: null, startNow: false, tree: undefined, treeStart: "inherit", review: "inherit" };
  const created = taskCreateBody(none, taskState);
  assert.equal(created.connectionId, null);
  assert.equal("workspaceId" in created, false);
  assert.equal("executionConfig" in created, false);
  assert.equal(created.prompt, "");
  const schedule = scheduleBody(none, { notes: "", attachmentIds: [], cron: "0 9 * * *", tz: "UTC", runBy: "stage" });
  assert.equal(schedule.connectionId, null);
  assert.equal(schedule.paused, true);
  assert.equal("workspaceId" in schedule, false);
  assert.equal("executionConfig" in schedule, false);
});

test("switching a backlog task to no harness sends connectionId and workspaceId null and no config", () => {
  const none = { projectId: 1, title: "T", prompt: "P", connectionId: null, workspaceId: null };
  assert.deepEqual(taskUpdateBody(update({ template: none })), { connectionId: null, workspaceId: null });
});

test("clearing a running schedule's harness also clears its workspace and pauses it", () => {
  const timing = { notes: "n", attachmentIds: [], cron: "0 9 * * *", tz: "UTC", runBy: "stage" };
  const before = { ...scheduleBody(template, timing), bindingId: 42, attachments: [], paused: false };
  const none = { projectId: 1, title: "T", prompt: "P", connectionId: null };
  assert.deepEqual(scheduleUpdateBody(before, scheduleBody(none, timing)), { connectionId: null, workspaceId: null, paused: true });
  // Already paused without a destination: an untouched edit sends nothing.
  const parked = { ...scheduleBody(none, timing), connectionId: null, bindingId: null, attachments: [], paused: true };
  assert.deepEqual(scheduleUpdateBody(parked, scheduleBody(none, timing)), {});
});

test("the workspace line with no harness yet says what it means for a task or a schedule", () => {
  const none = { status: null, loading: false, path: null, checkingLaunch: false, backlogNeedsWorkspace: true, hasConnection: false };
  assert.deepEqual(workspaceLine(none), { text: "Any agent can claim it. Choose a machine to let Stage run it.", isPath: false });
  assert.deepEqual(workspaceLine({ ...none, repeat: "stage" }), { text: "Saves paused. Choose a machine to resume.", isPath: false });
  assert.deepEqual(workspaceLine({ ...none, repeat: "agent" }), { text: "Each run waits for an agent to claim it. A machine is optional.", isPath: false });
});

test("the workspace line reads status, then what is still being read, then the path, then what is missing", () => {
  const none = { status: null, loading: false, path: null, checkingLaunch: false, backlogNeedsWorkspace: false, hasConnection: false };
  assert.deepEqual(workspaceLine({ ...none, hasConnection: true }), { text: "No workspace selected", isPath: false });
  assert.deepEqual(workspaceLine({ ...none, hasConnection: true, backlogNeedsWorkspace: true }),
    { text: "Choose a workspace before starting this backlog task.", isPath: false });
  const chosen = { ...none, hasConnection: true, path: "/home/user/stage" };
  assert.deepEqual(workspaceLine(chosen), { text: "/home/user/stage", isPath: true });
  assert.deepEqual(workspaceLine({ ...chosen, note: "devbox is offline." }), { text: "devbox is offline.", isPath: false });
  assert.deepEqual(workspaceLine({ ...chosen, checkingLaunch: true }), { text: "Checking launch support", isPath: false, pending: true });
  assert.deepEqual(workspaceLine({ ...chosen, loading: true }), { text: "Loading workspaces", isPath: false, pending: true });
  assert.deepEqual(workspaceLine({ ...chosen, checkingLaunch: true, loading: true, status: "Discovering workspaces…" }),
    { text: "Discovering workspaces…", isPath: false });
  assert.deepEqual(workspaceLine({ ...none, status: "Connection unavailable.", backlogNeedsWorkspace: true }),
    { text: "Connection unavailable.", isPath: false });
});

test("task creation sends explicit Off and omits the option after choosing Harness default", () => {
  const boolean = { id: "fast", kind: "boolean", values: [true, false], default: false };
  const state = { notes: "", attachmentIds: [], startNow: false, tree: undefined, runBy: "stage", review: "inherit" };
  const off = setOption([], [boolean], "fast", false);
  const defaults = setOption(off, [boolean], "fast", undefined);
  const payload = (options) => JSON.parse(JSON.stringify(taskCreateBody({
    ...template, executionConfig: { ...config, options },
  }, state))).executionConfig.options;
  assert.deepEqual(payload(off), [{ id: "fast", value: false }]);
  assert.deepEqual(payload(defaults), []);
});

test("taskUpdateBody: runBy only when editable and changed", () => {
  assert.deepEqual(taskUpdateBody(update({ runBy: "stage" })), {});
  assert.deepEqual(taskUpdateBody(update({ runBy: "agent" })), { runBy: "agent" });
});

test("taskCreateBody: review only when not inherited, in or outside a tree (a member may override, unlike runBy)", () => {
  const base = { notes: "", attachmentIds: [], startNow: false, tree: undefined, runBy: "stage", review: "inherit" };
  assert.equal("review" in taskCreateBody(template, base), false);
  assert.equal(taskCreateBody(template, { ...base, review: "required" }).review, "required");
  const tree = { treeId: 9, needs: [] };
  assert.equal("review" in taskCreateBody(template, { ...base, tree }), false);
  assert.equal(taskCreateBody(template, { ...base, tree, review: "optional" }).review, "optional");
  assert.equal("runBy" in taskCreateBody(template, { ...base, tree, runBy: "agent", review: "required" }), false);
});

test("reviewChoice: the task's own policy, else inherit; outside a tree optional is the inherited default", () => {
  assert.equal(reviewChoice(null, true), "inherit");
  assert.equal(reviewChoice(null, false), "inherit");
  assert.equal(reviewChoice("optional", true), "optional");
  assert.equal(reviewChoice("optional", false), "inherit");
  assert.equal(reviewChoice("required", false), "required");
  assert.equal(reviewChoice("required", true), "required");
});

test("taskUpdateBody: review only when edited and changed, in any state; inherit sends null", () => {
  assert.deepEqual(taskUpdateBody(update({ review: "inherit" })), {});
  assert.deepEqual(taskUpdateBody(update({ review: "required" })), { review: "required" });
  // Past backlog only the title and review change.
  assert.deepEqual(taskUpdateBody(update({ full: false, review: "required" })), { title: "T", review: "required" });
  assert.deepEqual(taskUpdateBody(update({ full: false, review: null })), { title: "T" });
  const required = { ...task, review: "required" };
  assert.deepEqual(taskUpdateBody(update({ before: required, review: "required" })), {});
  assert.deepEqual(taskUpdateBody(update({ before: required, review: "inherit" })), { review: null });
  // A standalone task saved as explicit optional opens as inherit (its default): an untouched save sends nothing.
  assert.deepEqual(taskUpdateBody(update({ before: { ...task, review: "optional" }, review: "inherit" })), {});
  // A member saved as explicit optional keeps it until inherit is picked.
  const member = { ...task, treeId: 2, review: "optional" };
  assert.deepEqual(taskUpdateBody(update({ before: member, review: "optional" })), {});
  assert.deepEqual(taskUpdateBody(update({ before: member, review: "inherit" })), { review: null });
});

test("a harness that cannot launch leaves a new task Backlog only", () => {
  const modes = ["now", "backlog", "repeat"];
  assert.deepEqual(blockedStartModes(modes, true, null), ["now", "repeat"]);
  assert.deepEqual(blockedStartModes(modes, false, null), []);
});

test("the selected start option never reads disabled while its harness cannot launch", () => {
  assert.deepEqual(blockedStartModes(["now", "backlog", "repeat"], true, "now"), ["repeat"]);
  assert.deepEqual(blockedStartModes(["now", "backlog"], true, "backlog"), ["now"]);
  assert.deepEqual(blockedStartModes([], true, "backlog"), []);
});

// Teams v1 visibility (docs/api/shared-work.md#visibility, #896).
test("createVisibility: Teams standalone work and schedules send their choice; legacy servers and tree members send none", () => {
  assert.deepEqual(createVisibility(true, "team", false), { visibility: "team" }, "Team is the default and is sent explicitly");
  assert.deepEqual(createVisibility(true, "private", false), { visibility: "private" });
  assert.deepEqual(createVisibility(false, "private", false), {}, "legacy servers reject the field");
  assert.deepEqual(createVisibility(true, "private", true), {}, "a tree member takes its tree's scope");
});

test("taskCreateBody carries a standalone task's visibility, never a tree member's", () => {
  const base = { notes: "", attachmentIds: [], startNow: false, tree: undefined, runBy: "stage", review: "inherit" };
  assert.equal(taskCreateBody(template, { ...base, visibility: "private" }).visibility, "private");
  assert.equal("visibility" in taskCreateBody(template, base), false);
  const member = taskCreateBody(template, { ...base, tree: { treeId: 9, needs: [5] }, visibility: "team" });
  assert.equal("visibility" in member, false, "inherited from the tree: sending one could only conflict");
});

test("a schedule edit never sends visibility (set at creation only)", () => {
  const timing = { notes: "", attachmentIds: [], cron: "0 9 * * *", tz: "UTC", runBy: "stage" };
  const before = { ...scheduleBody(template, timing), bindingId: null, attachments: [], paused: false, visibility: "private" };
  const next = { ...scheduleBody({ ...template, title: "Renamed" }, timing), visibility: "team" };
  assert.deepEqual(scheduleUpdateBody(before, next), { title: "Renamed" });
});

test("shared edit without Start: an untouched destination the editor can't use is never sent", () => {
  // The form keeps the saved connection and workspace (not in the editor's list); only the edited fields go.
  const foreign = { ...task, connectionId: 12, workspaceId: "ws_theirs", startEligibility: { allowed: false, reason: "destination_unavailable" } };
  const kept = { projectId: 1, title: "T", prompt: "Sharper prompt", connectionId: 12, workspaceId: "ws_theirs", executionConfig: config };
  assert.deepEqual(taskUpdateBody(update({ before: foreign, template: kept })), { prompt: "Sharper prompt" });
  assert.deepEqual(taskUpdateBody(update({ before: foreign, template: { ...kept, prompt: foreign.prompt, title: "Renamed" } })), { title: "Renamed" });
});

test("visibilityLine: edit, duplicate and tree member forms show the scope they can't choose", () => {
  assert.equal(visibilityLine({ visibility: "private" }, { kind: "own" }, "Blue"), "Private · only you and your agents");
  assert.equal(visibilityLine({ visibility: "team" }, { kind: "own" }, "Blue"), "Team · everyone in Blue");
  assert.equal(visibilityLine({ visibility: "private" }, { kind: "copy", sourceId: 12 }, "Blue"), "Private · only you and your agents · copies #12");
  assert.equal(visibilityLine({ visibility: "private" }, { kind: "tree", title: "Ship auth" }, "Blue"), "Private · only you and your agents · from tree Ship auth");
  assert.equal(visibilityLine({}, { kind: "own" }, "Blue"), null, "legacy rows carry none: nothing shown");
  assert.equal(visibilityLine({ visibility: "team" }, { kind: "own" }, null), null, "personal mode (no team) shows no visibility line");
  assert.equal(visibilityLine({ visibility: "team" }, { kind: "tree", title: "Ship auth" }, null), null);
  assert.equal(visibilityHint("private", "Blue"), "Only you and your agents.");
  assert.equal(visibilityHint("team", "Blue"), "Everyone in Blue can see and edit it.");
});

const all = () => true;

test("an edit moved to another workspace previews the project the server moves it to", () => {
  const grouped = { projectId: 4, groupProjectId: 9 };
  assert.equal(editedProject(1, true, grouped, all), 9);
  assert.equal(editedProject(1, true, { projectId: 4, groupProjectId: null }, all), 4);
  assert.equal(editedProject(1, true, { projectId: null, groupProjectId: null }, all), 1);
  assert.equal(editedProject(1, true, undefined, all), 1);
  // A workspace that belongs to the current project (group or binding) keeps the work there.
  assert.equal(editedProject(4, true, grouped, all), 4);
  assert.equal(editedProject(9, true, grouped, all), 9);
  // Another team's project (not visible) is never a home: the bound one, else the current one.
  assert.equal(editedProject(1, true, grouped, (id) => id === 4), 4);
  assert.equal(editedProject(1, true, grouped, () => false), 1);
  // The saved workspace, even one since grouped elsewhere, never moves recorded work.
  assert.equal(editedProject(1, false, grouped, all), 1);
});

import assert from "node:assert/strict";
import { test } from "node:test";
import { blockedStartModes, planningMode, reviewChoice, scheduleBody, scheduleUpdateBody, taskCreateBody, taskUpdateBody, taskWorkspaceLocation, availableTaskWorkspaces, blockedTaskWorkspaces, suggestedTaskWorkspace, workspaceLine } from "../src/lib/taskForm.ts";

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
  const none = { status: null, path: null, checkingLaunch: false, backlogNeedsWorkspace: true, hasConnection: false };
  assert.deepEqual(workspaceLine(none), { text: "Any agent can claim it. Choose a harness and workspace to let Stage run it.", isPath: false });
  assert.deepEqual(workspaceLine({ ...none, repeat: "stage" }), { text: "Saves paused. Choose a harness and workspace to resume.", isPath: false });
  assert.deepEqual(workspaceLine({ ...none, repeat: "agent" }), { text: "Each run waits for an agent to claim it. A harness and workspace are optional.", isPath: false });
});

test("the workspace line reads status, then the launch check, then the path, then what is missing", () => {
  const none = { status: null, path: null, checkingLaunch: false, backlogNeedsWorkspace: false, hasConnection: false };
  assert.deepEqual(workspaceLine({ ...none, hasConnection: true }), { text: "No workspace selected", isPath: false });
  assert.deepEqual(workspaceLine({ ...none, hasConnection: true, backlogNeedsWorkspace: true }),
    { text: "Choose a workspace before starting this backlog task.", isPath: false });
  const chosen = { ...none, hasConnection: true, path: "/home/dee/stage" };
  assert.deepEqual(workspaceLine(chosen), { text: "/home/dee/stage", isPath: true });
  assert.deepEqual(workspaceLine({ ...chosen, checkingLaunch: true }), { text: "Checking launch support…", isPath: false });
  assert.deepEqual(workspaceLine({ ...chosen, checkingLaunch: true, status: "Discovering workspaces…" }),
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

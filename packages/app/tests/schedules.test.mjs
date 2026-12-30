import assert from "node:assert/strict";
import { test } from "node:test";
import {
  scheduleDestinationBlock,
  scheduleRunAccess,
  DEFAULT_REPEAT,
  buildCron,
  cronSummary,
  lastRun,
  parseCron,
  parsePreviewKey,
  previewKey,
  repeatSummary,
  wallTime,
} from "../src/lib/schedules.ts";
import { automationPause, resumeFailure, resumeQuestion } from "../src/lib/automation.ts";
import { ApiError } from "../src/api/client.ts";

const spec = (patch) => ({ ...DEFAULT_REPEAT, ...patch });

test("presets build standard cron", () => {
  assert.equal(buildCron(spec({ preset: "hourly", minute: 15 })), "15 * * * *");
  assert.equal(buildCron(spec({ preset: "daily", minute: 0, hour: 2 })), "0 2 * * *");
  assert.equal(buildCron(spec({ preset: "weekdays", minute: 30, hour: 9 })), "30 9 * * 1-5");
  assert.equal(buildCron(spec({ preset: "weekly", minute: 0, hour: 2, weekday: 1 })), "0 2 * * 1");
  assert.equal(buildCron(spec({ preset: "cron", cron: "  0  */6 * * * " })), "0 */6 * * *");
});

test("parseCron round-trips every preset", () => {
  for (const s of [
    spec({ preset: "hourly", minute: 15 }),
    spec({ preset: "daily", minute: 5, hour: 23 }),
    spec({ preset: "weekdays", minute: 30, hour: 9 }),
    spec({ preset: "weekly", minute: 0, hour: 2, weekday: 6 }),
  ]) {
    const expr = buildCron(s);
    const back = parseCron(expr);
    assert.equal(back.preset, s.preset, expr);
    assert.equal(buildCron(back), expr);
  }
});

test("parseCron falls back to raw cron for anything else", () => {
  for (const expr of ["0 */6 * * *", "0 2 1 * *", "0 2 * 1 *", "0 2 * * 1,3", "@daily", "61 2 * * *", "0 24 * * *", "0 2 * *"]) {
    const s = parseCron(expr);
    assert.equal(s.preset, "cron", expr);
    assert.equal(s.cron, expr);
  }
  assert.equal(parseCron("0 2 * * 7").weekday, 0, "7 is Sunday");
});

test("summaries read as plain language", () => {
  assert.equal(repeatSummary(spec({ preset: "daily", minute: 0, hour: 2 })), "every day at 02:00");
  assert.equal(repeatSummary(spec({ preset: "weekdays", minute: 30, hour: 9 })), "weekdays at 09:30");
  assert.equal(repeatSummary(spec({ preset: "hourly", minute: 15 })), "every hour at :15");
  assert.equal(repeatSummary(spec({ preset: "weekly", minute: 0, hour: 2, weekday: 1 })), "Mondays at 02:00");
  assert.equal(cronSummary("0 */6 * * *"), "cron 0 */6 * * *");
});

test("wallTime shortens to the clock on the same day", () => {
  const now = Date.parse("2026-11-12T00:00:00Z");
  assert.equal(wallTime("2026-11-12T02:00:00Z", "UTC", { short: true, now }), "02:00");
  assert.equal(wallTime("2026-11-13T02:00:00Z", "UTC", { short: true, now }), "Nov 13 02:00");
  assert.equal(wallTime("2026-11-13T02:00:00Z", "UTC", { now }), "Nov 13 02:00");
});

test("lastRun flags only failed or fire-blocking runs", () => {
  assert.deepEqual(lastRun(131, "done", "stage"), { kind: "quiet", word: "finished" });
  assert.deepEqual(lastRun(7, "cancelled", "stage"), { kind: "quiet", word: "cancelled" });
  assert.deepEqual(lastRun(7, "backlog", "stage"), { kind: "quiet", word: "pending" });
  assert.deepEqual(lastRun(208, "running", "stage"), { kind: "flag", skip: "skips while #208 runs" });
  assert.deepEqual(lastRun(208, "launching", "stage"), { kind: "flag", skip: "skips while #208 runs" });
  assert.deepEqual(lastRun(214, "needs_input", "stage"), { kind: "flag", skip: "skips until #214 is answered" });
  assert.deepEqual(lastRun(190, "failed", "stage"), { kind: "flag", skip: null });
  assert.deepEqual(lastRun(190, "interrupted", "stage"), { kind: "flag", skip: null });
  // Run by agent, a backlog task waits for an agent and keeps the next fire from spawning.
  assert.deepEqual(lastRun(7, "backlog", "agent"), { kind: "flag", skip: "skips until #7 is picked up" });
  assert.deepEqual(lastRun(208, "running", "agent"), { kind: "flag", skip: "skips while #208 runs" });
});

test("a preview key is stable by value and round-trips its input", () => {
  // The debounced preview input compares by value; an object made each render would never settle.
  assert.equal(previewKey("0 9 * * *", "Europe/Paris"), previewKey("0 9 * * *", "Europe/Paris"));
  assert.deepEqual(parsePreviewKey(previewKey("*/5 * * * *", "UTC")), { cron: "*/5 * * * *", tz: "UTC" });
  assert.equal(parsePreviewKey(null), null);
});

test("scheduleDestinationBlock: a schedule with no harness yet cannot resume or run", () => {
  assert.equal(scheduleDestinationBlock({ connectionId: null, runBy: "stage" }, "resume"), "Choose a harness and workspace in Edit before resuming.");
  assert.equal(scheduleDestinationBlock({ connectionId: null, runBy: "stage" }, "run"), "Choose a harness and workspace in Edit before running.");
  assert.equal(scheduleDestinationBlock({ connectionId: 3, runBy: "stage" }, "run"), null);
  // Run by agent, it needs no harness.
  assert.equal(scheduleDestinationBlock({ connectionId: null, runBy: "agent" }, "run"), null);
  assert.equal(scheduleDestinationBlock({ connectionId: null, runBy: "agent" }, "resume"), null);
});

// Teams v1 automation (docs/api/shared-work.md#automation, #899).
const paused = (reason, over = {}) => ({ state: "paused", reason, revision: 5, approvedRevision: 4, authorizerId: 2, canResume: true, ...over });

test("automationPause shows only a pause the server reports, with its reason in words", () => {
  assert.equal(automationPause(undefined, "schedule"), null, "legacy and personal servers report none");
  assert.equal(automationPause({ state: "active", revision: 5, canResume: false }, "schedule"), null);
  const edited = automationPause(paused("confirmation_required"), "schedule");
  assert.match(edited.reason, /^Scheduled runs are paused: its instructions were changed by someone who can't start work at this destination\.$/);
  assert.equal(edited.short, "needs confirmation");
  assert.equal(edited.revision, 5, "a resume confirms the revision on screen");
  const lost = automationPause(paused("access_lost"), "task");
  assert.match(lost.reason, /^Its automatic start is paused: the person who authorized it lost access/);
  assert.equal(lost.short, "access lost");
  assert.equal(automationPause(paused("authorization_required"), "schedule").short, "needs authorization");
});

test("only a person with Start is offered resume; others are told who can", () => {
  const can = automationPause(paused("access_lost"), "schedule");
  assert.equal(can.canResume, true);
  assert.match(can.next, /Review the current instructions/);
  const cannot = automationPause(paused("access_lost", { canResume: false }), "schedule");
  assert.equal(cannot.canResume, false);
  assert.match(cannot.next, /Someone who can use this destination/);
  assert.match(resumeQuestion("schedule"), /Future runs start on your access/);
  assert.match(resumeQuestion("task"), /starts it on your access/);
});

test("a refused resume leaves automation paused and says why", () => {
  const changed = resumeFailure(new ApiError(409, "automation revision changed", "automation_revision_changed"));
  assert.match(changed, /changed meanwhile\. Still paused/);
  const denied = resumeFailure(new ApiError(403, "destination unavailable", "destination_unavailable"));
  assert.match(denied, /Still paused/);
  assert.equal(resumeFailure(new ApiError(409, "task is running", "conflict")), null, "unknown refusals show as sent");
  assert.equal(resumeFailure(new Error("network")), null);
});

test("Run now of a Stage schedule needs access to its destination on Teams; agent schedules and legacy servers don't", () => {
  const stage = { connectionId: 4, runBy: "stage" };
  const none = { teams: true, usable: () => false };
  assert.match(scheduleRunAccess(stage, none), /don't have access to this schedule's destination/);
  assert.equal(scheduleRunAccess(stage, { teams: true, usable: (id) => id === 4 }), null, "connection-only access runs it");
  assert.match(scheduleRunAccess(stage, { teams: true, usable: undefined }), /Checking access/, "uncertain: disabled until known");
  assert.equal(scheduleRunAccess({ connectionId: 4, runBy: "agent" }, none), null, "run by agent spawns without launching");
  assert.equal(scheduleRunAccess({ connectionId: null, runBy: "agent" }, none), null, "agent schedules need no connection");
  assert.equal(scheduleRunAccess(stage, { teams: false, usable: undefined }), null);
});

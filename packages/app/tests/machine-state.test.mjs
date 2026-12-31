import assert from "node:assert/strict";
import { test } from "node:test";
import { machineAttention, machineChip, machineProblem, machineUpdateNote, machineUpdating } from "../src/lib/machineState.ts";

const NOW = Date.parse("2026-12-28T12:00:00Z");
const last = { target: "b", channel: "dev", state: "succeeded", startedAt: "2026-12-28T11:00:00Z", exit: 0 };
const worker = { label: "studio", kind: "remote", lastSeenAt: "2026-12-28T12:00:00Z", os: "linux", status: "online", load: { level: "ok", activeRuns: 0 }, update: { policy: "auto", status: "behind", target: "b", last: null } };
const over = { ...worker, load: { level: "overloaded", activeRuns: 1 } };
const failed = { ...worker, update: { ...worker.update, last: { ...last, state: "rolled_back" } } };

test("a machine names every problem its chip does not", () => {
  assert.equal(machineProblem(worker, []), null);
  assert.deepEqual(machineProblem(worker, [{ name: "T3", state: "expired" }]), "T3 expired");
  assert.deepEqual(machineProblem({ ...failed, load: over.load }, [{ name: "T3", state: "expired" }]), "T3 expired · last update failed");
});

test("a failed update to an older target is not a problem", () => {
  assert.equal(machineProblem({ ...failed, update: { ...failed.update, target: "c" } }, []), null);
});

test("a machine whose chip carries the state repeats nothing", () => {
  assert.equal(machineProblem({ ...failed, status: "offline" }, [{ name: "T3", state: "unavailable" }]), null);
  assert.equal(machineProblem({ ...worker, status: "needs_update" }, [{ name: "T3", state: "needs update" }]), null);
});

test("Auto that cannot run is a problem; under Notify or while it updates it is not", () => {
  const stuck = { ...failed, build: { updatable: false, reason: "needs mise" } };
  assert.equal(machineProblem(stuck, []), "can't update itself");
  assert.equal(machineProblem({ ...stuck, update: { ...worker.update, policy: "notify" } }, []), null);
  const running = { ...stuck, update: { ...worker.update, last: { ...last, state: "running", startedAt: "2026-12-28T11:57:00Z" } } };
  assert.equal(machineProblem(running, []), null);
  assert.equal(machineUpdating(running, NOW), "updating to b · 3m");
  assert.equal(machineUpdating(failed, NOW), null);
});

test("a named problem needs the user; while Stage retries, the row only notes it", () => {
  const problem = { summary: "not enough disk space", message: "Full." };
  const blocked = { ...failed, update: { ...failed.update, problem } };
  assert.equal(machineProblem(blocked, []), "update needs you: not enough disk space");
  assert.equal(machineAttention(blocked, [], NOW), "need");
  const retrying = { ...blocked, update: { ...blocked.update, retry: { at: "2026-12-28T12:04:00Z", attempt: 2, attempts: 6 } } };
  assert.equal(machineProblem(retrying, []), null);
  assert.equal(machineAttention(retrying, [], NOW), null);
  assert.equal(machineUpdateNote(retrying, NOW), "retrying update in 4m");
  assert.deepEqual([machineUpdateNote(worker, NOW), machineUpdateNote({ ...worker, update: null }, NOW)], ["behind", null]);
});

test("overloaded, broken and long gone machines need the user; busy and just away ones do not", () => {
  const busy = { ...worker, load: { level: "busy" } };
  const away = { ...worker, status: "offline", lastSeenAt: "2026-12-28T09:00:00Z" };
  const gone = { ...away, lastSeenAt: "2026-12-20T09:00:00Z" };
  assert.deepEqual([worker, busy, away, over, gone].map((m) => machineAttention(m, [], NOW)), [null, null, null, "bad", "need"]);
  assert.equal(machineAttention(busy, [{ name: "T3", state: "expired" }], NOW), "need");
  assert.deepEqual([busy, over, away].map((m) => machineChip(m, NOW).text), ["busy", "overloaded", "offline · 3h"]);
});

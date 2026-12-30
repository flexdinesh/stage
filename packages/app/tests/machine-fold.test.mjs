import assert from "node:assert/strict";
import { test } from "node:test";
import { machineContents, machineProblem, machineSettingsLine, machineUpdating } from "../src/lib/machineFold.ts";

const NOW = Date.parse("2026-12-28T12:00:00Z");
const last = { target: "b", channel: "dev", state: "succeeded", startedAt: "2026-12-28T11:00:00Z", exit: 0 };
const worker = { label: "studio", os: "linux", status: "online", load: { level: "ok", activeRuns: 0 }, update: { policy: "auto", status: "behind", target: "b", last: null } };
const over = { ...worker, load: { level: "overloaded", activeRuns: 1 } };
const failed = { ...worker, update: { ...worker.update, last: { ...last, state: "rolled_back" } } };

test("a folded machine names every problem inside it, an overload first", () => {
  assert.equal(machineProblem(worker, []), null);
  assert.deepEqual(machineProblem(worker, [{ name: "T3", state: "expired" }]), { tone: "need", text: "T3 expired" });
  assert.deepEqual(machineProblem({ ...failed, load: over.load }, [{ name: "T3", state: "expired" }]), { tone: "bad", text: "overloaded · T3 expired · last update failed" });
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
  assert.deepEqual(machineProblem(stuck, []), { tone: "need", text: "can't update itself" });
  assert.equal(machineProblem({ ...stuck, update: { ...worker.update, policy: "notify" } }, []), null);
  const running = { ...stuck, update: { ...worker.update, last: { ...last, state: "running", startedAt: "2026-12-28T11:57:00Z" } } };
  assert.equal(machineProblem(running, []), null);
  assert.equal(machineUpdating(running, NOW), "updating to b · 3m");
  assert.equal(machineUpdating(failed, NOW), null);
});

test("rows say what is in a machine and how its settings stand", () => {
  assert.equal(machineContents(0, worker), "no connections");
  assert.equal(machineContents(2, over), "2 connections · 1 run");
  assert.equal(machineSettingsLine(worker, NOW), "load ok · behind · updates auto");
  assert.equal(machineSettingsLine(over, NOW), "overloaded · behind · updates auto");
  assert.equal(machineSettingsLine({ ...worker, status: "offline" }, NOW), "updates auto");
  assert.equal(machineSettingsLine({ ...worker, update: null }, NOW), "load ok");
});

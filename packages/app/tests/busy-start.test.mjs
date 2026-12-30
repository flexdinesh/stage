import assert from "node:assert/strict";
import { test } from "node:test";
import { busyQuestion, busyStart } from "../src/lib/busyStart.ts";

const machine = (id, label, runs, over = {}) => ({ id, label, status: "online", load: { level: "ok", activeRuns: runs }, runLimit: null, busy: null, ...over });
const connection = (id, machineId, harness = "codex") => ({ id, machineId, harness, active: true, configured: true });
const task = (over = {}) => ({ state: "backlog", connectionId: 1, harness: "codex", projectId: 7, launchBlock: null, ...over });
const autos = (n) => Array.from({ length: n }, () => task({ autoMachine: true }));
const world = (machines, over = {}) => ({ machines, connections: [connection(1, 1), connection(2, 2)], hasProject: () => true, ...over });

test("a pinned task asks only when its own machine is busy", () => {
  const machines = [machine(1, "studio", 5, { runLimit: 5, busy: "5 of 5 runs" }), machine(2, "desk", 0)];
  const b = busyStart([task()], world(machines));
  assert.equal(busyQuestion(b).text, "studio is busy. Start anyway?");
  assert.deepEqual(b.machines.map((m) => [m.machine.id, m.why]), [[1, "5 of 5 runs"]]);
  assert.equal(busyStart([task({ connectionId: 2 })], world(machines)), null);
});

test("an Auto task asks only when every machine that has its project is busy, and names the one with the fewest runs", () => {
  const busy = machine(1, "studio", 5, { busy: "5 of 5 runs" });
  const auto = task({ autoMachine: true });
  assert.equal(busyStart([auto], world([busy, machine(2, "desk", 9)])), null);
  // The free machine does not have the project, or is offline: it can't take the task.
  assert.equal(busyStart([auto], world([busy, machine(2, "desk", 0)], { hasProject: (id) => id === 1 }))?.target.id, 1);
  assert.equal(busyStart([auto], world([busy, machine(2, "desk", 0, { status: "offline" })]))?.target.id, 1);
  const both = busyStart([auto], world([busy, machine(2, "desk", 3, { busy: "memory low, 1.2 GB free" })]));
  assert.equal(busyQuestion(both).text, "All machines are busy. Start anyway?");
  assert.equal(both.target.id, 2);
  assert.equal(both.waits, false);
  assert.equal(busyStart([{ ...auto, launchBlock: { code: "machines_busy" } }], world([busy])).waits, true);
});

test("a started Auto task stays on its machine, so only that one counts", () => {
  const machines = [machine(1, "studio", 5, { busy: "5 of 5 runs" }), machine(2, "desk", 0)];
  assert.equal(busyStart([task({ autoMachine: true, state: "failed" })], world(machines))?.target.id, 1);
});

test("Start ready counts its own tasks against the limits and asks once", () => {
  const machines = [machine(1, "studio", 1, { runLimit: 2 }), machine(2, "desk", 1, { runLimit: 2 })];
  assert.equal(busyStart(autos(2), world(machines)), null);
  const b = busyStart(autos(3), world(machines));
  assert.equal(b.over, 1);
  assert.equal(busyQuestion(b).text, "1 of 3 tasks would start on a busy machine. Start all anyway?");
});

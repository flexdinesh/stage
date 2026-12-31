import assert from "node:assert/strict";
import { test } from "node:test";
import { loadChip, machineReadings, noReadings, overloadText } from "../src/lib/machineLoad.ts";

const NOW = Date.parse("2026-12-27T10:00:00Z");
const GIB = 1024 ** 3;
const ago = (ms) => new Date(NOW - ms).toISOString();
const reading = {
  sampledAt: ago(0),
  cpu: { usedPercent: 60.6, cores: 14 },
  memory: { totalBytes: 38 * GIB, availableBytes: 1.2 * GIB },
  disk: { totalBytes: 931 * GIB, freeBytes: 146 * GIB },
  activeRuns: 4,
};
const overloaded = {
  id: 2, label: "studio", status: "online", os: "linux",
  load: { level: "overloaded", reasons: [{ resource: "memory", level: "overloaded", message: "memory low, 1.2 GB free", since: ago(6 * 60_000) }], ...reading },
};
const ok = { ...overloaded, load: { level: "ok", reasons: [], ...reading } };

test("a machine's figures: what is used, out of what, and how long one has been short", () => {
  assert.deepEqual(machineReadings(ok, NOW).map((r) => [r.key, r.value, r.detail]), [
    ["cpu", "61%", "of 14 cores"], ["memory", "97%", "37 GB of 38 GB"], ["disk", "146 GB free", "of 931 GB"],
  ]);
  assert.equal(machineReadings(overloaded, NOW).find((r) => r.key === "memory").detail, "overloaded for 6m");
  assert.equal(Math.round(machineReadings(ok, NOW).find((r) => r.key === "disk").percent), 84);
});

test("a machine nobody can read shows no figures and says why", () => {
  const unknown = (unknownReason, os = "linux") => ({ ...ok, os, load: { level: "unknown", unknownReason, reasons: [], activeRuns: 2 } });
  assert.deepEqual(machineReadings(unknown("collecting"), NOW), []);
  assert.equal(noReadings(unknown("collecting")), "Collecting stats");
  assert.equal(noReadings(unknown("unsupported")), "Update this worker to see its stats");
  assert.equal(noReadings(unknown("unsupported", "other")), "No stats on this system");
  // Away, its last reading is not how it is now; an older server sends no load.
  assert.deepEqual(machineReadings({ ...overloaded, status: "offline" }, NOW), []);
  assert.equal(noReadings({ ...overloaded, status: "offline" }), null);
  assert.deepEqual(machineReadings({ ...ok, load: undefined }, NOW), []);
});

test("pickers mark busy and overloaded machines only", () => {
  assert.deepEqual(loadChip(overloaded), { chip: "overloaded", chipTone: "bad" });
  assert.deepEqual(loadChip({ ...ok, load: { level: "busy", reasons: [{ resource: "cpu", level: "busy", message: "", since: ago(0) }] } }), { chip: "busy", chipTone: "need" });
  // Reached through a connection grant: the level alone.
  assert.deepEqual(loadChip({ ...ok, load: { level: "busy" } }), { chip: "busy", chipTone: "need" });
  assert.equal(loadChip(ok), null);
  assert.equal(loadChip({ ...overloaded, status: "offline" }), null);
  assert.equal(loadChip(undefined), null);
});

test("only an overloaded machine warns", () => {
  assert.equal(overloadText(overloaded), "studio is overloaded: memory low, 1.2 GB free, 4 runs");
  assert.equal(overloadText({ ...overloaded, load: { level: "overloaded" } }), "studio is overloaded");
  assert.equal(overloadText(ok), null);
  assert.equal(overloadText({ ...overloaded, load: { ...overloaded.load, level: "busy" } }), null);
});

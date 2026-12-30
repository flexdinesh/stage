import assert from "node:assert/strict";
import { test } from "node:test";
import { loadChip, loadView, overloadText } from "../src/lib/machineLoad.ts";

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

test("the load line: the verdict, why and for how long, with the resource behind it marked", () => {
  const view = loadView(overloaded, NOW);
  assert.equal(view.word, "overloaded");
  assert.equal(view.tone, "bad");
  assert.equal(view.text, "memory low, 1.2 GB free, for 6m");
  assert.deepEqual(view.figures.map((f) => `${f.before}${f.value}${f.after}`), ["cpu 61%", "mem 97%", "disk 146 GB free", "4 runs"]);
  assert.deepEqual(view.figures.filter((f) => f.tone !== null).map((f) => f.key), ["memory"]);
  assert.deepEqual({ ...loadView(ok, NOW), figures: [] }, { tone: "ok", word: "ok", text: null, figures: [] });
});

test("a machine nobody can read never reads ok", () => {
  const unknown = (unknownReason, os = "linux") => loadView({ ...ok, os, load: { level: "unknown", unknownReason, reasons: [] } }, NOW);
  assert.equal(unknown("collecting").text, "Collecting stats");
  assert.equal(unknown("collecting").word, null);
  assert.deepEqual(loadView({ ...ok, load: { level: "unknown", unknownReason: "unsupported", reasons: [], activeRuns: 2 } }, NOW).figures, []);
  assert.equal(unknown("unsupported").text, "Update this worker to see its stats");
  assert.equal(unknown("unsupported", "other").text, "No stats on this system");
  // The header says it is away; an older server sends no load.
  assert.equal(loadView({ ...overloaded, status: "offline" }, NOW), null);
  assert.equal(loadView({ ...ok, load: undefined }, NOW), null);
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

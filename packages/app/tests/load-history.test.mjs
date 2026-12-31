import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { cpuTotals, daySummary, loadHeat, loadSlots, loadTicks, loadWindow, weekSummary } from "../src/lib/loadHistory.ts";

const MINUTE = 60_000;
const zone = process.env.TZ;
afterEach(() => {
  if (zone === undefined) delete process.env.TZ;
  else process.env.TZ = zone;
});

/** A day of slots in Melbourne at 20:38, cpu by the hour of day. */
function day(cpu) {
  process.env.TZ = "Australia/Melbourne";
  const w = loadWindow("24h", Date.parse("2026-12-29T20:38:00+11:00"));
  const buckets = Array.from({ length: w.count }, (_, i) => {
    const at = new Date(w.from + i * w.step * MINUTE);
    const v = cpu(at.getHours(), i);
    return { at: at.toISOString().replace(".000Z", "Z"), cpuPercent: v, cpuPeak: v === null ? null : v + 5, memoryPercent: v, memoryPeak: v, runs: 1 };
  });
  return loadSlots(w, buckets);
}

/** The local minute the view's window starts on, checking it ends with the step under way. */
function starts(tz, view) {
  process.env.TZ = tz;
  const now = Date.parse("2026-12-29T09:38:20Z");
  const w = loadWindow(view, now);
  const end = w.from + w.count * w.step * MINUTE;
  assert.ok(end > now && end - now <= w.step * MINUTE, "ends with the step under way");
  return new Date(w.from).getMinutes();
}

test("steps line up with the local clock, half-hour zones too", () => {
  assert.equal(starts("Asia/Kolkata", "strip"), 0);
  assert.equal(starts("Asia/Kathmandu", "24h") % 30, 0);
  assert.equal(starts("UTC", "1h"), 39);
});

test("a step the server did not send reads as nothing, not as zero", () => {
  process.env.TZ = "UTC";
  const w = loadWindow("1h", Date.parse("2026-12-29T09:38:20Z"));
  const slots = loadSlots(w, [{ at: "2026-12-29T09:38:00Z", cpuPercent: 0, cpuPeak: 1, memoryPercent: null, memoryPeak: null, runs: 2 }]);
  assert.equal(slots.length, 60);
  assert.equal(slots[58].cpu, null);
  assert.deepEqual([slots[59].cpu, slots[59].memory, slots[59].runs], [0, null, 2]);
});

test("heat follows use, and memory starts higher", () => {
  assert.deepEqual([49.9, 50, 80, 90].map((n) => loadHeat("cpu", n)), ["low", "medium", "high", "full"]);
  assert.deepEqual([63, 70, 85, 95].map((n) => loadHeat("memory", n)), ["low", "medium", "high", "full"]);
});

test("the day in a line", () => {
  assert.equal(daySummary(day((h) => (h >= 14 && h < 17 ? 90 : h >= 2 && h < 5 ? 5 : 40))), "Busiest 14:00 to 17:00, quietest 02:00 to 05:00");
  assert.equal(daySummary(day(() => 40)), "Steady all day");
  assert.equal(daySummary(day((_, i) => (i >= 42 ? 60 : null))), "Readings since 18:00");
  assert.equal(daySummary(day(() => null)), "No readings yet");
  // A window with a hole in it is neither.
  assert.equal(daySummary(day((h) => (h === 15 ? null : h === 14 || h === 16 ? 99 : h >= 8 && h < 11 ? 70 : 20))).split(",")[0], "Busiest 08:00 to 11:00");
});

test("totals skip what was not read", () => {
  assert.deepEqual(cpuTotals(day((_, i) => (i < 40 ? null : 50))), { average: 50, peak: 55 });
  assert.equal(cpuTotals(day(() => null)), null);
});

test("a day is marked every six local hours", () => {
  assert.deepEqual(loadTicks("24h", day(() => 1)).map((t) => t.text), ["00:00", "06:00", "12:00", "18:00"]);
});

/** A week of slots in Melbourne at 20:38, read up to `ends` steps ago. */
function week(ends) {
  process.env.TZ = "Australia/Melbourne";
  const w = loadWindow("7d", Date.parse("2026-12-29T20:38:00+11:00"));
  const buckets = Array.from({ length: w.count - ends }, (_, i) => ({ at: new Date(w.from + i * w.step * MINUTE).toISOString(), cpuPercent: 10, cpuPeak: 12, memoryPercent: 20, memoryPeak: 21, runs: 0 }));
  return loadSlots(w, buckets);
}

test("a week is marked by day, and says where its readings stop", () => {
  assert.deepEqual(loadTicks("7d", week(0)).map((t) => t.text), ["Wed", "Thu", "Fri", "Sat", "Sun", "Mon", "Tue"]);
  assert.equal(weekSummary(week(0)), "The last 7 days, in steps of two hours");
  assert.equal(weekSummary(week(24)), "Last readings Sun, 22:00");
});

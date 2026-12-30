// What the Stats page asks for and adds up. A wrong day boundary or a double count shows a believable wrong number.
import assert from "node:assert/strict";
import { test } from "node:test";
import { customPeriod, parsePeriod, periodAt, periodDays, periodParams, periodQuery, resizePeriod, stepPeriod } from "../src/lib/period.ts";
import { prRows, prTotal, statsWork, workRows, workTotal } from "../src/lib/stats.ts";

const day = (iso) => Date.parse(`${iso}T00:00:00Z`) / 86_400_000;
const iso = (d) => new Date(d * 86_400_000).toISOString().slice(0, 10);
const today = day("2026-12-29");
const bounds = { since: day("2026-11-08"), today };
const run = (projectId, model, machineId) => ({ projectId, model, machineId, harness: "t3" });
const span = (p) => [iso(p.first), iso(p.last)];

test("periods join without a gap or an overlap, whatever the clock does", () => {
  const { TZ } = process.env;
  try {
    // Sydney's clocks change on 4 October 2026: that day is 23 hours long.
    process.env.TZ = "Australia/Sydney";
    for (const unit of ["day", "week", "month", "year"]) {
      const p = periodAt(unit, day("2026-10-04"), today);
      const next = stepPeriod(p, 1, { since: 0, today: day("2028-01-01") });
      assert.equal(periodQuery(p).to, periodQuery(next).from, unit);
      assert.deepEqual(stepPeriod(next, -1, { since: 0, today: day("2028-01-01") }), p, unit);
    }
    assert.deepEqual(periodQuery(periodAt("day", day("2026-10-04"), today)), { from: "2026-10-03T14:00:00.000Z", to: "2026-10-04T13:00:00.000Z" });
  } finally {
    if (TZ === undefined) delete process.env.TZ;
    else process.env.TZ = TZ;
  }
  assert.deepEqual(span(periodAt("week", day("2027-01-01"), today)), ["2026-12-28", "2027-01-03"]);
  assert.deepEqual(span(periodAt("month", day("2028-02-10"), today)), ["2028-02-01", "2028-02-29"]);
  assert.deepEqual(periodQuery(periodAt("all", today, today)), {});
});

test("stepping stays within recorded work, and the address keeps the period", () => {
  const month = parsePeriod(new URLSearchParams(), today);
  assert.deepEqual(span(periodDays(month, bounds)), ["2026-12-01", "2026-12-29"]);
  assert.equal(stepPeriod(month, 1, bounds), null);
  const november = stepPeriod(month, -1, bounds);
  assert.deepEqual(span(periodDays(november, bounds)), ["2026-11-08", "2026-11-30"]);
  assert.equal(stepPeriod(november, -1, bounds), null);
  assert.deepEqual(span(resizePeriod(november, "week", today)), ["2026-11-30", "2026-12-06"]);
  assert.deepEqual(span(stepPeriod(customPeriod(day("2026-12-10"), day("2026-12-03"), today), -1, bounds)), ["2026-11-25", "2026-12-02"]);
  for (const p of [month, november, periodAt("week", day("2026-12-15"), today), periodAt("all", today, today), customPeriod(day("2026-12-03"), day("2026-12-10"), today)]) {
    const params = new URLSearchParams(Object.entries(periodParams(p, today)).filter(([, value]) => value !== null));
    assert.deepEqual(parsePeriod(params, today), p);
  }
});

test("one model or machine under two keys is one row, and a tree counts once", () => {
  const a = run(1, '["opencode","vendor/fast-1"]', 1);
  const b = run(1, "fast-1", 2);
  const c = run(2, "slow-1", 3);
  const none = { projectId: 2, model: "", machineId: null, harness: null };
  const data = statsWork({
    work: [{ ...a, tasks: 2, sessions: 3, runSeconds: 60 }, { ...b, tasks: 1, sessions: 1, runSeconds: 30 }, { ...c, tasks: 4, sessions: 4, runSeconds: 10 }, { ...none, tasks: 1, sessions: 0, runSeconds: 0 }],
    trees: [{ runs: [a, b, c] }, { runs: [c] }],
  }, (id) => (id === 3 ? "laptop" : "box"));

  assert.deepEqual(workRows(data, "tasks", "model", {}), [{ key: "slow-1", value: 4 }, { key: "fast-1", value: 3 }, { key: "", value: 1 }]);
  assert.deepEqual(workRows(data, "sessions", "machine", { project: "1" }), [{ key: "box", value: 4 }]);
  assert.equal(workTotal(data, "tasks", {}), 8);
  assert.equal(workTotal(data, "hours", { machine: "box" }), 90);
  // Filters hold for one run of the tree together: no run of it had fast-1 on the laptop.
  assert.equal(workTotal(data, "trees", { model: "fast-1" }), 1);
  assert.equal(workTotal(data, "trees", { model: "fast-1", machine: "laptop" }), 0);
  assert.deepEqual(workRows(data, "trees", "machine", {}), [{ key: "laptop", value: 2 }, { key: "box", value: 1 }]);

  const prs = [{ repo: "o/a", state: "merged", count: 3 }, { repo: "o/a", state: null, count: 1 }, { repo: "o/b", state: "merged", count: 2 }];
  assert.equal(prTotal(prs, { state: "merged" }), 5);
  assert.deepEqual(prRows(prs, "state", { repo: "o/a" }), [{ key: "merged", value: 3 }, { key: "none", value: 1 }]);
});

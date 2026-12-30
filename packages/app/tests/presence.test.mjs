import assert from "node:assert/strict";
import { test } from "node:test";
import { PRESENCE_BEAT_MS, presenceReporter } from "../src/lib/presence.ts";

function harness(active = true) {
  const reports = [];
  const timers = [];
  const state = { active };
  const reporter = presenceReporter({
    report: (a) => reports.push(a),
    isActive: () => state.active,
    every(fn, ms) {
      const timer = { fn, ms, cancelled: false };
      timers.push(timer);
      return () => {
        timer.cancelled = true;
      };
    },
  });
  const tick = () => timers.filter((t) => !t.cancelled).forEach((t) => t.fn());
  return { reporter, reports, timers, state, tick };
}

test("an active client reports at once and beats while it stays active", () => {
  const h = harness();
  h.reporter.update();
  assert.deepEqual(h.reports, [true]);
  assert.equal(h.timers.length, 1);
  assert.equal(h.timers[0].ms, PRESENCE_BEAT_MS);
  h.tick();
  h.tick();
  assert.deepEqual(h.reports, [true, true, true]);
  h.reporter.update();
  assert.equal(h.timers.filter((t) => !t.cancelled).length, 1, "one heartbeat at a time");
});

test("leaving reports inactive once and stops beating; returning reports at once", () => {
  const h = harness();
  h.reporter.update();
  h.state.active = false;
  h.reporter.update();
  h.reporter.update();
  assert.deepEqual(h.reports, [true, false]);
  assert.equal(h.timers[0].cancelled, true);
  h.state.active = true;
  h.reporter.update();
  assert.deepEqual(h.reports, [true, false, true]);
});

test("a beat that finds the client inactive reports it and stops", () => {
  const h = harness();
  h.reporter.update();
  h.state.active = false;
  h.tick();
  assert.deepEqual(h.reports, [true, false]);
  assert.equal(h.timers.every((t) => t.cancelled), true);
});

test("a client that starts in the background reports inactive once; stop after active reports inactive", () => {
  const h = harness(false);
  h.reporter.update();
  h.reporter.stop();
  assert.deepEqual(h.reports, [false]);
  const g = harness();
  g.reporter.update();
  g.reporter.stop();
  assert.deepEqual(g.reports, [true, false]);
  assert.equal(g.timers[0].cancelled, true);
});

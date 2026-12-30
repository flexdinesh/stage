import assert from "node:assert/strict";
import { test } from "node:test";
import { planStepLive, sessionLive } from "../src/lib/sessionActivity.ts";

test("a plan step in progress moves only while its current session runs", () => {
  assert.equal(planStepLive(true, "running", false), true);
  for (const state of ["needs_input", "done", "failed", "interrupted", "cancelled", ""]) {
    assert.equal(planStepLive(true, state, false), false, state);
  }
  // A past attempt, or a last read Stage can no longer refresh, says nothing about now.
  assert.equal(planStepLive(false, "running", false), false);
  assert.equal(planStepLive(true, "running", true), false);
});

test("a session header moves only while its current session runs or launches", () => {
  assert.equal(sessionLive(true, "running", false), true);
  assert.equal(sessionLive(true, "launching", false), true);
  for (const state of ["needs_input", "done", "failed", "interrupted", "cancelled", "idle", ""]) {
    assert.equal(sessionLive(true, state, false), false, state);
  }
  assert.equal(sessionLive(false, "running", false), false);
  assert.equal(sessionLive(true, "running", true), false);
});

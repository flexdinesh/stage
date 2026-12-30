import assert from "node:assert/strict";
import { test } from "node:test";
import { newTaskState } from "../src/lib/newTask.ts";

const project = { type: "open", projectId: 42, mode: "backlog" };
const global = { type: "open", projectId: undefined, mode: undefined };

test("reopening from a different entry point keeps the same form and its original destination scope", () => {
  const first = newTaskState(null, project);
  assert.equal(first.restored, false);
  const closed = newTaskState(first, { type: "keep" });
  assert.equal(closed.opening, null);
  const resumed = newTaskState(closed, global);
  assert.equal(resumed.restored, true);
  assert.equal(resumed.form, first.form);
  assert.equal(resumed.form.projectId, 42);
  assert.equal(resumed.form.mode, "backlog");
});

test("reset uses the latest opening's defaults and Undo restores the exact previous form", () => {
  const initial = newTaskState(null, global);
  const restored = newTaskState(newTaskState(initial, { type: "keep" }), project);
  const reset = newTaskState(restored, { type: "reset" });
  assert.notEqual(reset.form.key, initial.form.key);
  assert.equal(reset.form.projectId, 42);
  assert.equal(reset.form.mode, "backlog");
  assert.equal(reset.restored, false);
  assert.equal(reset.undo, initial.form);
  const undone = newTaskState(reset, { type: "undo" });
  assert.equal(undone.form, initial.form);
  assert.equal(undone.restored, true);
  assert.equal(undone.undo, null);
});

test("editing after reset retires the old form and only the replacement can resume", () => {
  const initial = newTaskState(null, global);
  const resumed = newTaskState(newTaskState(initial, { type: "keep" }), global);
  const reset = newTaskState(resumed, { type: "reset" });
  const edited = newTaskState(reset, { type: "edit" });
  assert.equal(edited.undo, null);
  assert.equal(newTaskState(edited, { type: "undo" }).form, reset.form);
  const reopened = newTaskState(newTaskState(edited, { type: "keep" }), project);
  assert.equal(reopened.form, reset.form);
});

test("clearing a saved or untouched form forgets it, including a save finishing after dismissal", () => {
  const first = newTaskState(null, project);
  const hidden = newTaskState(first, { type: "keep" });
  for (const state of [first, hidden]) {
    const cleared = newTaskState(state, { type: "clear" });
    assert.equal(cleared, null);
    const next = newTaskState(cleared, global);
    assert.equal(next.restored, false);
    assert.equal(next.form.projectId, undefined);
  }
});

import assert from "node:assert/strict";
import { test } from "node:test";
import { goalProgress, itemLines, readyToFinish } from "../src/lib/goals.ts";

const done = { doneAt: "2026-12-27T00:00:00Z" };
const open = { doneAt: null };

test("a goal is offered for finishing only when it is open and every item is ticked", () => {
  assert.equal(readyToFinish({ ...open, items: [done, done] }), true);
  assert.equal(readyToFinish({ ...open, items: [done, open] }), false);
  assert.equal(readyToFinish({ ...open, items: [] }), false);
  assert.equal(readyToFinish({ ...done, items: [done] }), false);
  assert.equal(goalProgress({ ...open, items: [done, open] }), "1 of 2");
  assert.equal(goalProgress({ ...open, items: [] }), null);
});

test("pasted items are one per line, blanks dropped", () => {
  assert.deepEqual(itemLines(" one \n\n two\n"), ["one", "two"]);
});

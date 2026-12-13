// Task and tree rows share one axis (DESIGN.md "The Kind Mark Rule"): both lead line one with their KindMark from the
// row edge and lay out on the shared row columns, so a mixed list (Dashboard groups, Completed) reads kind at a glance.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const read = (rel) => readFileSync(new URL(`../src/${rel}`, import.meta.url), "utf8");
const taskList = read("components/TaskList.tsx");
const treeRow = read("components/trees/TreeRow.tsx");

test("task and tree rows lead with their kind mark", () => {
  assert.match(taskList, /<KindMark kind="task"/, "TaskRow renders the task kind mark");
  assert.match(treeRow, /<KindMark kind="tree"/, "TreeRow renders the tree kind mark");
});

test("task and tree rows use the shared row columns", () => {
  for (const [name, src] of [["TaskList.tsx", taskList], ["TreeRow.tsx", treeRow]]) {
    assert.match(src, /ROW_STATE_COLUMNS/, `${name} lays out on ROW_STATE_COLUMNS`);
    assert.doesNotMatch(src, /md:grid-cols-\[/, `${name} keeps no row columns of its own; change rowGrid.ts`);
  }
});

test("task rows have no chip-first or project column", () => {
  assert.doesNotMatch(taskList, /118px/, "the state chip lives in the state column, not a leading column");
  assert.doesNotMatch(taskList, /ProjectCell/, "the project leads line two, not a column");
});

test("kind marks name their kind for screen readers", () => {
  const mark = read("components/KindMark.tsx");
  assert.match(mark, /role="img"/);
  assert.match(mark, /"Tree" : "Task"/);
});

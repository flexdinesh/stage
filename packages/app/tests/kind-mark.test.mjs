// Task and tree rows share one axis (DESIGN.md "The Kind Mark Rule"): both lead line one with their kind mark from the
// row edge and lay out on the shared row columns, so a mixed list (Dashboard groups, Completed) reads kind at a glance.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const read = (rel) => readFileSync(new URL(`../src/${rel}`, import.meta.url), "utf8");
const taskList = read("components/TaskList.tsx");
const treeRow = read("components/trees/TreeRow.tsx");
const mark = read("components/KindMark.tsx");

test("task and tree rows lead with their kind mark", () => {
  assert.match(taskList, /<KindTitleLine kind="task"/, "TaskRow leads line one with the task kind mark");
  assert.match(treeRow, /<KindTitleLine kind="tree"/, "TreeRow leads line one with the tree kind mark");
});

test("the kind mark sits in a leading slot, not inline in the title text", () => {
  for (const [name, src] of [["TaskList.tsx", taskList], ["TreeRow.tsx", treeRow]]) {
    // An inline grid's baseline is its glyph's bottom, so a vertical-align nudge lands the box low.
    assert.doesNotMatch(src, /<KindMark\b/, `${name} places the mark through KindTitleLine`);
  }
  assert.match(mark, /items-start/, "line one tops its slot and title block, so wrapped titles hang past the mark");
  assert.match(mark, /h-lh/, "the slot is one title line tall, centering the mark on the first line");
  assert.doesNotMatch(mark, /align-\[/, "no vertical-align nudge");
});

test("the kind mark is a 16px square holding an 11px glyph", () => {
  assert.match(mark, /size-4/);
  assert.match(mark, /<IconTree size=\{11\}/);
  assert.match(mark, /<IconTaskKind size=\{11\}/);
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
  assert.match(mark, /role="img"/);
  assert.match(mark, /"Tree" : "Task"/);
});

// Task and tree rows share one axis (DESIGN.md "The Kind Mark Rule"): both lead line one with their kind mark from the
// row edge and lay out on the shared row columns, so a mixed list (Dashboard groups, Completed) reads kind at a glance.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const read = (rel) => readFileSync(new URL(`../src/${rel}`, import.meta.url), "utf8");
const taskList = read("components/TaskList.tsx");
const treeRow = read("components/trees/TreeRow.tsx");
const mark = read("components/KindMark.tsx");
const icons = read("components/icons.tsx");
const layout = read("components/Layout.tsx");
const activity = read("components/session/ActivitySection.tsx");
const palette = read("components/CommandPalette.tsx");
const treeNode = read("components/trees/TreeNode.tsx");
const treeGraph = read("components/trees/TreeGraph.tsx");
const uiLayout = read("components/ui/layout.tsx");
const taskDetail = read("pages/TaskDetailPage.tsx");
const treeDetail = read("pages/TreeDetailPage.tsx");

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

// One task glyph everywhere (DESIGN.md "The Kind Mark Rule"): bare in navigation and trails, in its slot in rows.
test("navigation draws the task glyph, not a checklist", () => {
  assert.match(layout, /<SideLink to="\/tasks" icon=\{<IconTaskKind \/>\}/, "sidebar Tasks uses the task glyph");
  assert.match(layout, /to: "\/tasks", label: "Tasks", icon: <IconTaskKind size=\{TAB_ICON\} \/>/, "phone Tasks tab uses the task glyph");
  assert.doesNotMatch(layout, /IconTasks\b|IconPlan\b/, "no checklist for Stage tasks");
});

test("the checklist means a harness plan, never a Stage task", () => {
  assert.doesNotMatch(icons, /export const IconTasks\b/);
  assert.match(icons, /export const IconPlan = sharp\(ListChecksIcon\)/);
  assert.match(activity, /plan: IconPlan/);
});

test("the task glyph is drawn per size on whole pixels", () => {
  for (const size of [11, 12, 16, 24]) assert.match(icons, new RegExp(`\\b${size}: \\{ inset: `), `TASK_GLYPH draws ${size}px`);
  assert.match(icons, /size\?: TaskGlyphSize/, "only drawn sizes type-check");
  assert.match(icons, /viewBox=\{`0 0 \$\{size\} \$\{size\}`\}/, "a pixel grid, not a scaled 24px drawing");
});

test("palette task and tree results lead with their kind mark", () => {
  assert.match(palette, /group: "Tasks",\s+kind: "task"/);
  assert.match(palette, /group: "Trees",\s+kind: "tree"/);
  assert.match(palette, /<KindMark kind=\{item\.kind\} \/>\}\s+\{item\.badge\}/, "the mark comes before the badge");
});

test("tree graph and tree list members lead with the task mark", () => {
  for (const [name, src] of [["TreeNode.tsx", treeNode], ["TreeGraph.tsx", treeGraph]]) {
    assert.match(src, /<KindTitleLine kind="task"/, `${name} leads its title line with the task mark`);
  }
  assert.doesNotMatch(mark, /<div\b/, "KindTitleLine is spans, valid inside a graph node's button");
});

test("detail trails lead their kind steps with the kind glyph", () => {
  assert.match(uiLayout, /segment\.icon/, "the trail renders a step's glyph");
  assert.match(taskDetail, /label: `task \$\{task\.id\}`, icon: <IconTaskKind size=\{12\} \/>/);
  assert.match(taskDetail, /treeTaskPath\(task\.tree\.id, task\.id\), icon: <IconTree size=\{12\} \/>/);
  assert.match(treeDetail, /label: `tree \$\{tree\.id\}`, icon: <IconTree size=\{12\} \/>/, "tree detail matches the other trails (`tree 12`)");
});

// Row Wash (DESIGN.md "Row hover"): a list row that opens or selects one thing is one target. The row washes on hover
// and press, its title stays clean, and every other control or tooltip in it sits above the row's target.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const read = (rel) => readFileSync(new URL(`../src/${rel}`, import.meta.url), "utf8");
const css = read("index.css");
const list = read("components/ui/list.tsx");
const text = read("components/ui/text.tsx");

const rows = {
  TaskRow: read("components/TaskList.tsx"),
  TreeRow: read("components/trees/TreeRow.tsx"),
  ScheduleRow: read("components/ScheduleList.tsx"),
  ProjectRow: read("pages/ProjectsPage.tsx"),
  TreeNode: read("components/trees/TreeNode.tsx"),
  GraphNode: read("components/trees/TreeGraph.tsx"),
};

/** Every opening JSX tag (multi-line included) for one of the given component or element names. */
function tags(src, names) {
  const out = [];
  const re = new RegExp(`<(${names.join("|")})\\b`, "g");
  for (let m = re.exec(src); m !== null; m = re.exec(src)) {
    let depth = 0;
    let i = m.index + 1;
    for (; i < src.length; i++) {
      const c = src[i];
      if (c === "{") depth++;
      else if (c === "}") depth--;
      else if (c === ">" && depth === 0 && src[i - 1] !== "=") break;
    }
    out.push(src.slice(m.index, i + 1));
  }
  return out;
}

test("the row hover token is defined for light, system dark and forced dark", () => {
  const defs = css.match(/--row-hover:\s*#[0-9a-f]{6};/g) ?? [];
  assert.equal(defs.length, 3, "light :root, prefers-color-scheme dark and [data-theme=dark]");
  assert.match(css, /--color-row-hover:\s*var\(--row-hover\)/, "exposed to Tailwind as bg-row-hover");
  assert.doesNotMatch(css, /--row-hover:\s*#f6f7f9;/, "differs from Bench Gray, so hover never reads as selected");
});

test("rowHoverClass washes on hover and press and rings the row when its target has keyboard focus", () => {
  assert.match(list, /hover:bg-row-hover/);
  assert.match(list, /active:bg-row-hover/);
  assert.match(list, /has-\[\[data-row-target\]:focus-visible\]:outline-2/);
  assert.match(list, /has-\[\[data-row-target\]:focus-visible\]:outline-accent/);
  // A row positions itself (relative, or absolute in the graph); the shared class must not fight that.
  const hover = list.match(/export const rowHoverClass = cx\(([\s\S]*?)\);/);
  assert.ok(hover, "rowHoverClass is defined");
  assert.doesNotMatch(hover[1], /\b(relative|absolute)\b/);
});

test("the row target covers the row with no underline, and TextLink's row variant marks itself", () => {
  assert.match(list, /export const rowTargetClass = "after:absolute after:inset-0 focus-visible:outline-none hover:no-underline!"/);
  assert.match(text, /row: rowTargetClass/);
  assert.match(text, /data-row-target=\{variant === "row" \? "" : undefined\}/);
});

test("tooltip lifts apply on pointer devices only, so touch keeps the whole row as its tap target", () => {
  assert.match(list, /export const rowTipClass = "pointer-fine:relative pointer-fine:z-\[2\]"/);
  assert.match(list, /export const rowLiftClass = "relative z-\[2\]"/);
});

test("each list row uses the Row Wash", () => {
  for (const [name, src] of Object.entries(rows)) {
    assert.match(src, /rowHoverClass/, `${name} washes on hover`);
  }
});

test("row titles are the row's target and never underline on hover", () => {
  for (const name of ["TaskRow", "TreeRow", "ScheduleRow", "ProjectRow"]) {
    assert.match(rows[name], /variant="row"/, `${name}'s title link is the row target`);
  }
  assert.match(rows.TreeNode, /data-row-target="" className=\{cx\(titleCls, rowTargetClass/, "a member's select button is the row target");
  assert.match(rows.TreeNode, /variant="row" className=\{cx\(titleCls/, "a member's narrow link is the row target");
  assert.equal((rows.GraphNode.match(/data-row-target=""/g) ?? []).length, 2, "both graph node controls ring the node");
  for (const [name, src] of Object.entries(rows)) {
    assert.doesNotMatch(src, /group-hover:underline/, `${name} has no title underline on row hover`);
    assert.doesNotMatch(src, /max-md:after:absolute/, `${name} covers the row on every breakpoint, not phone only`);
  }
  // The graph node's control fills the node: an overlay would swallow the chip, time and run line tooltips.
  assert.doesNotMatch(rows.GraphNode, /rowTargetClass/);
});

test("every other link and button in a row sits above the row target", () => {
  const controls = ["TextLink", "Link", "Button", "IconButton", "DisclosureButton"];
  for (const name of ["TaskRow", "TreeRow", "ScheduleRow"]) {
    for (const tag of tags(rows[name], controls)) {
      if (/variant="row"/.test(tag)) continue;
      // A control is lifted itself, or is a button in a lifted action column (checked below).
      if (/rowLiftClass/.test(tag) || /^<Button\b/.test(tag) || /buttonClass\(/.test(tag)) continue;
      assert.fail(`${name}: ${tag.split("\n")[0]} is under the row target; add rowLiftClass`);
    }
  }
  assert.match(rows.TaskRow, /rowLiftClass,\s*"order-4 col-span-2 flex-wrap/, "TaskRow's action column is lifted");
  assert.match(rows.TreeRow, /cx\(rowLiftClass, "flex items-center justify-end gap-1\.5"/, "TreeRow's action column is lifted");
  assert.match(rows.ScheduleRow, /cx\(rowLiftClass, "order-4 col-span-2 flex flex-wrap/, "ScheduleRow's action column is lifted");
  assert.match(rows.ProjectRow, /cx\(rowLiftClass, "col-start-2 row-start-1 flex size-control-sm/, "the rename pencil is lifted");
  assert.match(rows.TaskRow, /<ResumeCommand [^>]*rowLiftClass/, "the resume command's Copy is lifted");
  assert.match(rows.TaskRow, /<AgentRunLine task=\{task\} className=\{cx\(rowLiftClass/, "the agent run's session link is lifted");
});

test("exact times and harness marks keep their tooltips above the row target", () => {
  assert.match(rows.TaskRow, /<RelTime at=\{since\} className=\{cx\("tabular", rowTipClass\)\}/);
  // The run line, or a backlog task's run-target boxes (lifted above the row target in RunTarget.tsx).
  assert.match(rows.TaskRow, /<TaskRunTarget task=\{task\} className=\{rowTipClass\}/);
  assert.match(rows.TreeRow, /title=\{`Last activity \$\{dateTime\(tree\.lastActivityAt\)\}`\} className=\{cx\(rowTipClass/);
  assert.match(rows.TreeRow, /<HarnessMarks kinds=\{marks\} className=\{rowTipClass\}/);
  assert.match(rows.TreeRow, /<MachinesLabel machines=\{machines\} ink className=\{rowTipClass\}/);
  assert.match(rows.ScheduleRow, /<NextRun schedule=\{s\} className=\{rowTipClass\}/);
});

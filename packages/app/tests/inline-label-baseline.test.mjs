// Harness and machine names in prose share the text's baseline (DESIGN.md "The Machine Glyph Rule", "The Harness Mark
// Rule"). An inline flex box takes its baseline from its first item, the icon's bottom edge, so a 12px mark and an 11px
// glyph land their names at different heights; the name supplies the baseline instead, with no vertical-align nudge.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const read = (rel) => readFileSync(new URL(`../src/${rel}`, import.meta.url), "utf8");
const machineLabel = read("components/MachineLabel.tsx");
const harnessMark = read("components/HarnessMark.tsx");
const treeRow = read("components/trees/TreeRow.tsx");
const projectLabel = read("components/ProjectLabel.tsx");

/** The JSX body of the exported component `name`, up to the next top-level export. */
function component(src, name) {
  const start = src.indexOf(`export function ${name}(`);
  assert.notEqual(start, -1, `${name} is exported`);
  const next = src.indexOf("\nexport function ", start + 1);
  return src.slice(start, next === -1 ? undefined : next);
}

test("harness and machine labels take their baseline from the name, not the icon", () => {
  for (const [name, src] of [
    ["MachineName", component(machineLabel, "MachineName")],
    ["MachinesLabel", component(machineLabel, "MachinesLabel")],
    ["HarnessLabel", component(harnessMark, "HarnessLabel")],
  ]) {
    assert.match(src, /className="min-w-0 self-baseline truncate"/, `${name}'s name span supplies the baseline`);
    assert.doesNotMatch(src, /align-\[/, `${name} has no vertical-align nudge`);
  }
});

test("project labels take their baseline from the name, not the glyph", () => {
  const src = component(projectLabel, "ProjectLabel");
  assert.match(src, /<IconProject \/>/, "the project glyph leads the name");
  assert.match(src, /cx\("min-w-0 self-baseline", /, "ProjectLabel's name span supplies the baseline");
  assert.doesNotMatch(src, /align-\[/, "ProjectLabel has no vertical-align nudge");
});

test("a mark stack centers on its line through a zero-width text strut", () => {
  const marks = component(harnessMark, "HarnessMarks");
  assert.match(marks, /<span aria-hidden className="w-0 self-baseline overflow-hidden">\{"\\u200b"\}<\/span>/);
});

test("tree rows place marks and machines without vertical-align nudges", () => {
  assert.doesNotMatch(treeRow, /<HarnessMarks[^>]*align-\[/);
  assert.doesNotMatch(treeRow, /<MachinesLabel[^>]*align-\[/);
});

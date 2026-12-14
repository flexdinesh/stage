// Private work stays marked on phones (DESIGN.md "Phone task row"): the phone meta line is cut at its end, so the
// `private` mark must come before the project name, which is what gives way.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const row = readFileSync(new URL("../src/components/TaskList.tsx", import.meta.url), "utf8");

test("the phone task line marks private work before the project, so truncation cuts the project, not the mark", () => {
  const start = row.indexOf("{/* Phone line two");
  const end = row.indexOf("{/* Phone line three", start);
  assert.ok(start >= 0 && end > start, "phone line two is marked in TaskList.tsx");
  const line = row.slice(start, end);
  assert.match(line, /className="truncate[^"]*md:hidden"/, "the phone line is cut at its end");
  const mark = line.indexOf("{privateMark}");
  const project = line.indexOf("<ProjectLabel");
  assert.ok(mark >= 0, "the phone line shows the private mark");
  assert.ok(project >= 0, "the phone line shows the project");
  assert.ok(mark < project, "private comes before the project on the phone line");
});

const treeRow = readFileSync(new URL("../src/components/trees/TreeRow.tsx", import.meta.url), "utf8");

test("the phone tree line marks private work before the project, with the private tooltip", () => {
  const start = treeRow.indexOf('<MetaLine className="text-fg');
  const end = treeRow.indexOf("</MetaLine>", start);
  assert.ok(start >= 0 && end > start, "the phone meta line is in TreeRow.tsx");
  const line = treeRow.slice(start, end);
  assert.match(line, /md:hidden/, "it is the phone line");
  const mark = line.indexOf("{privateMark}");
  const project = line.indexOf("<ProjectLabel");
  assert.ok(mark >= 0, "the phone line shows the private mark");
  assert.ok(mark < project, "private comes before the project on the phone line");
  assert.match(line.slice(0, mark), /title=\{PRIVATE_TITLE\}[^>]*>$/, "the phone mark carries the private tooltip");
});

test("the laptop tree line marks private work with the private tooltip, after the rest of its meta", () => {
  const start = treeRow.indexOf("function TreeWhenLine");
  const end = treeRow.indexOf("</MetaLine>", start);
  const line = treeRow.slice(start, end);
  assert.match(line, /\{meta\}\s*\{privateMark === null \? "" : <span className=\{rowTipClass\} title=\{PRIVATE_TITLE\}>\{privateMark\}<\/span>\}/);
});

test("rows and detail pages read the private mark through the active-team predicate, so personal mode shows none", () => {
  const files = [
    "components/TaskList.tsx", "components/ScheduleList.tsx", "components/trees/TreeRow.tsx", "pages/TaskDetailPage.tsx",
    "pages/TreeDetailPage.tsx", "pages/ScheduleDetailPage.tsx", "components/trees/AddExistingTaskDrawer.tsx",
  ];
  for (const file of files) {
    const text = readFileSync(new URL(`../src/${file}`, import.meta.url), "utf8");
    assert.match(text, /useActiveTeam\(\)/, `${file} reads the active team`);
    const calls = text.match(/privateWord\(/g) ?? [];
    const gated = text.match(/privateWord\(\w+, (teams|useActiveTeam\(\) !== null)\)/g) ?? [];
    assert.ok(calls.length > 0, `${file} marks private work`);
    assert.equal(gated.length, calls.length, `${file}: every privateWord call passes the team predicate`);
  }
});

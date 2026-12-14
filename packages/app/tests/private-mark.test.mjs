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

// Copy link sits beside the H1 as a title action on every detail page (DESIGN.md "Copy link"), never in PageHeader
// `tools`: there it floated between the title block and the actions on pages that have both (project, closed tree).
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";

const src = new URL("../src/", import.meta.url).pathname;
const read = (rel) => readFileSync(join(src, rel), "utf8");
const PAGES = ["ProjectDetailPage", "TaskDetailPage", "TreeDetailPage", "ScheduleDetailPage"];

/** A JSX prop's source in a PageHeader: from `name=` up to the next prop on its own line (or the tag's end). */
function prop(header, name) {
  const start = header.search(new RegExp(`\\n\\s*${name}=`));
  if (start === -1) return "";
  const rest = header.slice(start + 1);
  const next = rest.slice(1).search(/\n\s*(?:[a-zA-Z]+=|\{\.\.\.)/);
  return next === -1 ? rest : rest.slice(0, next + 1);
}

test("detail pages pass Copy link as a title action, not a header tool", () => {
  for (const page of PAGES) {
    const header = read(`pages/${page}.tsx`).match(/<PageHeader\b[\s\S]*?\n\s*\/>/g)?.find((h) => h.includes("<CopyLink"));
    assert.ok(header, `${page} renders CopyLink in its PageHeader`);
    assert.match(prop(header, "titleAction"), /<CopyLink\b/, `${page} passes CopyLink through titleAction`);
    assert.doesNotMatch(prop(header, "tools"), /<CopyLink\b/, `${page} keeps CopyLink out of tools`);
  }
});

test("Copy link is a ghost icon, like the rename pencil beside it", () => {
  const copyLink = read("components/StageLinks.tsx").match(/export function CopyLink[\s\S]*?\n}\n/)?.[0];
  assert.ok(copyLink, "StageLinks.tsx exports CopyLink");
  assert.doesNotMatch(copyLink, /variant=/);
});

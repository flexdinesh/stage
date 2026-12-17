// Below 1024px the bottom tabs name their pages, so exactly the tab destinations pass PageHeader `tabRoot` (DESIGN.md
// "Phone tabs"). A new tab, or a detail page borrowing the flag, would leave a page unnamed or a tab page double-titled.
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import { isScopedPath } from "../src/lib/scope.ts";

const src = new URL("../src/", import.meta.url).pathname;
const read = (rel) => readFileSync(join(src, rel), "utf8");

function tabPaths() {
  const layout = read("components/Layout.tsx");
  const block = layout.match(/const TABS = \[([\s\S]*?)\] as const;/);
  assert.ok(block, "Layout.tsx declares TABS");
  const paths = [...block[1].matchAll(/to: "([^"]+)"/g)].map((m) => m[1]);
  assert.match(layout, /<Link\s+to="\/more"/, "the More tab links /more");
  return [...paths, "/more"];
}

function routePage(path) {
  const router = read("router.tsx");
  const line = path === "/"
    ? router.split("\n").find((l) => /index: true, element: <\w+Page \/>/.test(l))
    : router.split("\n").find((l) => l.includes(`path: "${path.slice(1)}",`));
  assert.ok(line, `router.tsx routes ${path}`);
  const page = line.match(/<(\w+Page) \/>/)?.[1] ?? line.match(/\)\)\.(\w+Page)\)/)?.[1];
  assert.ok(page, `router.tsx names a page for ${path}`);
  return page;
}

test("exactly the bottom tab pages pass PageHeader tabRoot", () => {
  const expected = tabPaths().map(routePage).toSorted();
  const actual = readdirSync(join(src, "pages"))
    .filter((f) => /\btabRoot\b/.test(read(join("pages", f))))
    .map((f) => f.replace(/\.tsx$/, ""))
    .toSorted();
  assert.deepEqual(actual, expected);
});

test("project filtering keeps each list title fixed and supplies the project separately", () => {
  for (const path of tabPaths().filter(isScopedPath)) {
    const page = routePage(path);
    const header = read(`pages/${page}.tsx`).match(/<PageHeader\b[\s\S]*?\/>/)?.[0];
    assert.ok(header, page);
    assert.ok(header.includes(`title="${page.replace(/Page$/, "")}"`), `${page} has a stable heading`);
    assert.match(header, /projectTitle=\{scope\.project\?\.title\}/, page);
  }
});

test("the phone project sheet links the scoped project's settings, only while a project is scoped", () => {
  const layout = read("components/Layout.tsx");
  const sheet = layout.match(/<Drawer title="Projects"[\s\S]*?<\/Drawer>/)?.[0];
  assert.ok(sheet, "Layout.tsx has the Projects sheet");
  assert.match(sheet, /scope\.project === null \? null : \(\s*<Link\s+to=\{`\/projects\/\$\{scope\.project\.id\}`\}/);
  assert.match(sheet, />Project settings</);
});

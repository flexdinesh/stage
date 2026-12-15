import assert from "node:assert/strict";
import { test } from "node:test";
import { clampSidebarWidth, parseSidebarWidth, sidebarMaxWidth } from "../src/lib/sidebarWidth.ts";

test("large windows recover the saved sidebar width after a narrow window clamps it", () => {
  const saved = parseSidebarWidth("402");
  assert.equal(clampSidebarWidth(saved, sidebarMaxWidth(1024)), 248);
  assert.equal(clampSidebarWidth(saved, sidebarMaxWidth(1100)), 324);
  assert.equal(clampSidebarWidth(saved, sidebarMaxWidth(1440)), 402);
});

test("sidebar widths stay within usable bounds and use whole pixels", () => {
  assert.equal(clampSidebarWidth(100, sidebarMaxWidth(1440)), 208);
  assert.equal(clampSidebarWidth(261.8, sidebarMaxWidth(1440)), 262);
  assert.equal(clampSidebarWidth(900, sidebarMaxWidth(1440)), 440);
});

test("missing and invalid sidebar preferences use the default width", () => {
  for (const value of [null, "", "wide", "249.5", "207", "441"]) {
    assert.equal(parseSidebarWidth(value), 248);
  }
});

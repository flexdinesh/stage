import assert from "node:assert/strict";
import { test } from "node:test";
import { isDeciding } from "../src/lib/accessState.ts";
import { BOOT_KEY, BOOT_PAGES, MORE_KEY, bootKind, bootNav, bootPage, bootStrip, formatBoot, parseBoot } from "../src/lib/boot.ts";
import { DEVICE_PREFERENCES } from "../src/platform/index.ts";
import { REVEAL_MS, skeletonClock } from "../src/lib/skeletonClock.ts";

test("the boot record survives storage; a first visit or anything unknown shows the brand alone", () => {
  for (const record of [
    { kind: "app", team: true, scoped: true },
    { kind: "app", team: false, scoped: false },
    { kind: "login", team: false, scoped: false },
  ]) assert.deepEqual(parseBoot(formatBoot(record)), record);
  for (const value of [null, "", "admin", "{}"]) assert.equal(parseBoot(value).kind, "plain");
  // Read before the app runs and for every account, so each host keeps it for the device.
  assert.equal(DEVICE_PREFERENCES.has(BOOT_KEY), true);
  assert.equal(DEVICE_PREFERENCES.has(MORE_KEY), true);
});

test("a start never shows the app frame on the sign-in page or a single-use link", () => {
  const app = parseBoot("app team");
  assert.equal(bootKind(app, "/tasks"), "app");
  assert.equal(bootKind(app, "/auth/login/"), "login");
  for (const path of ["/auth/setup", "/auth/invite", "/auth/reset"]) {
    assert.equal(bootKind(app, path), "plain");
    assert.equal(bootKind(parseBoot("login"), path), "plain");
  }
  assert.equal(bootKind(parseBoot("login"), "/tasks"), "login");
});

test("each prerendered page answers its own path; other pages wait for the app", () => {
  for (const [page, path] of Object.entries(BOOT_PAGES)) assert.equal(bootPage(path), page);
  assert.equal(bootPage("/tasks/"), "tasks");
  for (const path of ["/tasks/1/session", "/trees/4", "/settings", "/nowhere"]) assert.equal(bootPage(path), null);
});

test("a page marks the navigation entry it belongs to", () => {
  assert.equal(bootNav("/"), "/");
  assert.equal(bootNav("/tasks/12"), "/tasks");
  assert.equal(bootNav("/trees"), "/trees");
  assert.equal(bootNav("/machines/2/harnesses"), "/machines");
  assert.equal(bootNav("/settings/notifications"), null);
  assert.equal(bootNav("/projects"), null);
});

test("a phone start names the tab page it opens; every other page shares one strip", () => {
  assert.equal(bootStrip("/"), "strip:/");
  assert.equal(bootStrip("/trees/"), "strip:/trees");
  assert.equal(bootStrip("/notes"), "strip:/notes");
  assert.equal(bootStrip("/machines"), "strip:/machines");
  for (const path of ["/tasks/12", "/machines/2", "/settings", "/projects"]) assert.equal(bootStrip(path), "strip:other");
});

test("only a view still being read keeps the startup skeleton: a person's own choice never hides behind it", () => {
  assert.equal(isDeciding({ kind: "checking" }), true);
  assert.equal(isDeciding({ kind: "teams", step: { kind: "opening", path: "/" } }), true);
  assert.equal(isDeciding({ kind: "teams", step: { kind: "choose" } }), false);
  for (const kind of ["signed_out", "personal", "setup_pending", "error"]) assert.equal(isDeciding({ kind }), false);
});

test("skeletons that take over from each other are one wait, counted from opening the page", () => {
  const clock = skeletonClock();
  // The first one appears late, once the code has loaded: the page has been waiting since 0.
  assert.equal(clock.since(900), 0);
  clock.join(900);
  // The next mounts before the last leaves, or right after it.
  clock.join(1500);
  clock.leave(1500);
  clock.leave(1800);
  assert.equal(clock.since(1850), 0);
  clock.join(1850);
  clock.leave(2000);
});

test("a later wait starts over, so a fast load shows no skeleton", () => {
  const clock = skeletonClock();
  clock.join(100);
  clock.leave(400);
  assert.equal(clock.since(5000), 5000);
  clock.join(5000);
  // Others joining the new wait share its start.
  assert.equal(clock.since(5000 + REVEAL_MS / 2), 5000);
});

// Where Close leads from a stacked phone page: the page it came from, never the same page's other tab, and never out of Stage.
import assert from "node:assert/strict";
import test from "node:test";
import { labelCurrent, pageBehind, recordNavigation, startHistory } from "../src/lib/history.ts";

const visit = (first, ...paths) => paths.reduce((h, path, i) => recordNavigation(h, i + 1, "PUSH", path), startHistory(0, first));

test("Close returns to the page it came from", () => {
  const named = labelCurrent(visit("/", "/trees/4"), "/trees/4", "Ship auth");
  assert.deepEqual(pageBehind(recordNavigation(named, 2, "PUSH", "/tasks/12")), { delta: -1, path: "/trees/4", label: "Ship auth" });
});

test("Close skips the page's own tabs and filters", () => {
  assert.equal(pageBehind(visit("/tasks?state=done", "/tasks/12", "/tasks/12/session", "/tasks/12/session/1")).delta, -3);
  assert.equal(pageBehind(visit("/", "/settings", "/settings/notifications")).delta, -2);
  assert.equal(pageBehind(visit("/machines", "/machines/2", "/machines/2/harnesses?connection=7")).delta, -2);
  assert.equal(pageBehind(visit("/tasks/1", "/tasks/12")).path, "/tasks/1");
});

test("a page opened by a link closes to the list it belongs to", () => {
  assert.deepEqual(pageBehind(visit("/tasks/12", "/tasks/12/session")), { delta: null, path: "/tasks", label: "Tasks" });
  assert.deepEqual(pageBehind(visit("/settings")), { delta: null, path: "/", label: "Dashboard" });
  assert.deepEqual(pageBehind(visit("/machines/2/settings")), { delta: null, path: "/machines", label: "Machines" });
  // After a reload the entries before this one exist but are unknown.
  assert.equal(pageBehind(startHistory(3, "/schedules/2")).path, "/schedules");
});

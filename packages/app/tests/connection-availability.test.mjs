import assert from "node:assert/strict";
import { test } from "node:test";
import { connectionAvailability, connectionChoices, connectionSettingsPath, pickerFooter } from "../src/lib/connectionAvailability.ts";

const setUp = { active: true, configured: true, label: "devbox", tasks: 4, bindings: 1 };
const placeholder = { active: true, configured: false, label: "", tasks: 0, bindings: 0 };
const disconnected = { ...setUp, configured: false };
const main = { kind: "local", status: "online", label: "workstation", lastSeenAt: null };
const worker = { kind: "remote", status: "online", label: "travelbook", lastSeenAt: "2026-12-12T01:00:00Z" };
const ok = { tone: "ok", state: "connected", label: "T3 connected" };

test("a placeholder never set up and a retired connection are not choices", () => {
  assert.deepEqual(connectionAvailability(placeholder, main, undefined), { kind: "hidden" });
  assert.deepEqual(connectionAvailability({ ...setUp, active: false }, main, ok), { kind: "hidden" });
  assert.deepEqual(connectionAvailability(undefined, main, ok), { kind: "hidden" });
  // Even on an offline machine: it holds nothing to come back to.
  assert.deepEqual(connectionAvailability(placeholder, { ...worker, status: "offline" }, undefined), { kind: "hidden" });
});

test("a set-up connection runs now, also while its live status is still being read", () => {
  assert.deepEqual(connectionAvailability(setUp, main, ok), { kind: "runnable" });
  assert.deepEqual(connectionAvailability(setUp, worker, undefined), { kind: "runnable" });
  assert.deepEqual(connectionAvailability(setUp, worker, { tone: "idle", state: "checking", label: "Checking T3" }), { kind: "runnable" });
  assert.deepEqual(connectionAvailability(setUp, undefined, ok), { kind: "runnable" });
});

test("an offline or connecting machine keeps its connections choosable, even when they read not set up", () => {
  for (const status of ["offline", "negotiating"]) {
    const m = { ...worker, status };
    assert.deepEqual(connectionAvailability(setUp, m, undefined), { kind: "offline", lastSeenAt: worker.lastSeenAt });
    // After a main server restart an offline worker's connection reads configured false: still offline, not broken.
    assert.deepEqual(connectionAvailability(disconnected, m, undefined), { kind: "offline", lastSeenAt: worker.lastSeenAt });
  }
});

test("disconnected, failing its live check, or a machine that needs an update: repaired in Settings", () => {
  assert.deepEqual(connectionAvailability(disconnected, main, undefined), { kind: "broken", label: "disconnected", reason: "Not connected. Reconnect it in Settings." });
  assert.deepEqual(connectionAvailability(setUp, main, { tone: "need", state: "signed out", label: "Codex signed out" }),
    { kind: "broken", label: "signed out", reason: "Codex signed out" });
  assert.deepEqual(connectionAvailability(setUp, main, { tone: "bad", state: "unreachable", label: "T3 unreachable" }),
    { kind: "broken", label: "unreachable", reason: "T3 unreachable" });
  const behind = connectionAvailability(setUp, { ...worker, status: "needs_update", statusReason: "Update the worker." }, ok);
  assert.deepEqual(behind, { kind: "broken", label: "needs update", reason: "Update the worker." });
});

test("the picker keeps offline work in order but only auto-picks a runnable connection", () => {
  const remote = { ...setUp, id: 1 };
  const local = { ...setUp, id: 2 };
  const rows = [remote, { ...placeholder, id: 3 }, { ...disconnected, id: 4 }];
  const state = (c) => connectionAvailability(c, c === remote ? { ...worker, status: "offline" } : main, ok);
  assert.deepEqual(connectionChoices(rows, state, []), { choices: [remote], broken: [4], sole: undefined });
  assert.deepEqual(connectionChoices([...rows, local], state, []), { choices: [remote, local], broken: [4], sole: 2 });
});

test("a recorded instance excluded by the machine profile still has a repair row", () => {
  const connections = [{ id: 8, label: "studio" }, { id: 9, label: "" }];
  const catalog = (machine) => connectionChoices([], () => ({ kind: "hidden" }), [{ ...machine, connections }]);
  assert.deepEqual(catalog(main), { choices: [], broken: [8], sole: undefined });
  assert.deepEqual(catalog({ ...worker, status: "offline" }).broken, []);
});

test("the picker footer counts what it leaves out and links to the first one, else to Settings", () => {
  assert.deepEqual(pickerFooter([]), { text: null, link: "Manage connections", to: "/settings/connections" });
  assert.deepEqual(pickerFooter([7, 9]), { text: "2 unavailable", link: "Fix in Settings", to: "/settings/connections?connection=7" });
  assert.equal(connectionSettingsPath(4), "/settings/connections?connection=4");
});

// Old links and alerts name a connection or a machine: each must still reach the right page.
import assert from "node:assert/strict";
import { test } from "node:test";
import { connectionRowPath, connectionSettingsPath, machineTab, oldConnectionsPath } from "../src/lib/machinePages.ts";

const machines = [{ id: 1, connections: [{ id: 3 }] }, { id: 2, connections: [{ id: 7 }, { id: 9 }] }];

test("a link to the old Connections tab reaches the machine it named", () => {
  assert.equal(oldConnectionsPath(""), "/machines");
  assert.equal(oldConnectionsPath("?machine=2"), "/machines/2");
  assert.equal(oldConnectionsPath("?connection=7"), connectionSettingsPath(7));
  assert.equal(oldConnectionsPath("?machine=x"), "/machines?machine=x");
});

test("a connection's link leads to its row on its machine; a previous one stays on Machines", () => {
  assert.equal(connectionRowPath(machines, 9), "/machines/2/harnesses?connection=9");
  assert.equal(connectionRowPath(machines, 40), null);
});

test("a machine page has its five tabs and no other", () => {
  assert.deepEqual([undefined, "harnesses", "setup", "commands", "settings", "runs"].map(machineTab), ["overview", "harnesses", "setup", "commands", "settings", null]);
});

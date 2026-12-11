import assert from "node:assert/strict";
import { test } from "node:test";
import { inventoryRefreshable, inventorySummary } from "../src/lib/workspaceInventory.ts";

const row = (n) => ({ externalId: `p${n}`, workspace: `/w/${n}`, title: `p${n}` });
const inventory = (state, workspaces = [row(1), row(2)]) => ({
  workspaces, inventory: { state, refreshedAt: "2026-12-11T12:55:39Z", lastError: null },
});

test("summary counts reported workspaces once the inventory is ready", () => {
  assert.equal(inventorySummary(inventory("ready")), "2 workspaces reported.");
  assert.equal(inventorySummary(inventory("ready", [row(1)])), "1 workspace reported.");
});

test("a refresh in flight reads as refreshing whatever the last state", () => {
  assert.equal(inventorySummary(inventory("ready"), true), "Refreshing workspaces…");
  assert.equal(inventorySummary(inventory("stale"), true), "Refreshing workspaces…");
});

test("no inventory status: no summary", () => {
  assert.equal(inventorySummary({ workspaces: [] }), null);
});

test("refresh is offered on any active connection, including a failed or unreachable one; never retired or unloaded", () => {
  for (const state of ["pending", "refreshing", "ready", "stale", "unavailable"]) assert.equal(inventoryRefreshable(state), true, state);
  assert.equal(inventoryRefreshable("retired"), false);
  assert.equal(inventoryRefreshable(undefined), false);
});

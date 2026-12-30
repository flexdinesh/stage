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

test("offline inventory describes the last refresh and cannot be refreshed until reconnect", () => {
  assert.match(inventorySummary(inventory("offline")), /offline/);
  assert.equal(inventoryRefreshable("offline"), false);
});

test("refresh is offered on a failed or unreachable connection, never retired or unloaded", () => {
  for (const state of ["pending", "refreshing", "ready", "stale", "unavailable"]) assert.equal(inventoryRefreshable(state), true, state);
  assert.equal(inventoryRefreshable("retired"), false);
  assert.equal(inventoryRefreshable(undefined), false);
});

// A connection's workspace inventory as Settings › Connections › Manage reads it (components/WorkspaceInventoryStatus.tsx).
import type { WorkspaceInventory } from "../api/types.ts";

type InventoryState = NonNullable<WorkspaceInventory["inventory"]>["state"];

/** One line naming the inventory's state; a refresh in flight reads as refreshing. */
export function inventorySummary(data: WorkspaceInventory, refreshing = false): string | null {
  if (data.inventory === undefined) return null;
  const n = data.workspaces.length;
  return {
    pending: "Waiting for the first workspace refresh.",
    refreshing: "Refreshing workspaces…",
    ready: `${n} ${n === 1 ? "workspace" : "workspaces"} reported.`,
    stale: "Workspace refresh failed.",
    offline: "Its machine is offline. Showing the last workspace refresh.",
    unavailable: "The connection is unavailable.",
    retired: "This connection was retired.",
  }[refreshing ? "refreshing" : data.inventory.state];
}

/** The server refreshes only an active connection; a failed or unreachable one can retry. */
export function inventoryRefreshable(state: InventoryState | undefined): boolean {
  return state !== undefined && state !== "retired" && state !== "offline";
}

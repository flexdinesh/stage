import type { WorkspaceInventory } from "../api/types.ts";
import { dateTime } from "../lib/format.ts";
import { inventorySummary } from "../lib/workspaceInventory.ts";
import { Meta } from "./ui.tsx";

export function WorkspaceInventoryStatus({ data, refreshing = false }: { data: WorkspaceInventory; refreshing?: boolean }) {
  const summary = inventorySummary(data, refreshing);
  if (data.inventory === undefined || summary === null) return null;
  const { state, refreshedAt, lastError } = data.inventory;
  return (
    <div role="status" className="flex min-w-0 flex-col gap-1">
      <p className="text-small">{summary}</p>
      {refreshedAt === null ? null : <Meta>
        {state === "ready" ? "Refreshed" : "Last successful refresh"} {dateTime(refreshedAt)}
      </Meta>}
      {lastError === null ? null : <Meta className="wrap-anywhere">{lastError}</Meta>}
    </div>
  );
}

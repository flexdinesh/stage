import { isReview } from "./notification-events.ts";
import type { Notification } from "../api/types.ts";

/** New events toast oldest first. Muted events are already read in shared mode. */
export function newToastEvents(items: Notification[], after: number, includeRead: boolean): Notification[] {
  return items.filter((n) => n.id > after && (includeRead || n.readAt === null)).toSorted((a, b) => a.id - b.id);
}

const entityKey = (n: Notification) => {
  if (n.taskId !== null) return `task:${n.taskId}`;
  // Older payloads may omit tree and schedule ids.
  if (n.treeId != null) return `tree:${n.treeId}`;
  if (n.scheduleId != null) return `schedule:${n.scheduleId}`;
  // Older payloads may omit the connection: they key by session alone (never assume a fixed connection id).
  if (n.externalSessionId !== null) return `session:${n.connectionId ?? ""}:${n.externalSessionId}`;
  return `notification:${n.id}`;
};

/** Agent messages stand for their task only without another row: they never replace a request still waiting. */
const replaces = (n: Notification, previous: Notification) =>
  (n.event === "agent_message") === (previous.event === "agent_message") ? n.id > previous.id : previous.event === "agent_message";

/** Refresh queued events from live state, removing needs-input alerts that resolved. */
export function reconcileToasts(queued: Notification[], latest: Notification[]): Notification[] {
  const live = new Map<string, Notification>();
  for (const n of latest) {
    const key = entityKey(n);
    const previous = live.get(key);
    if (previous === undefined || replaces(n, previous)) live.set(key, n);
  }

  return queued.flatMap((n) => {
    const current = live.get(entityKey(n));
    if (isReview(n)) return current?.id === n.id && current.reviewPending ? [current] : [];
    const refreshed = current === undefined ||
      current.currentState === n.currentState
      ? n
      : { ...n, currentState: current.currentState };
    if (refreshed.event === "needs_input" && refreshed.currentState !== null && refreshed.currentState !== "needs_input") {
      return [];
    }
    return [refreshed];
  });
}

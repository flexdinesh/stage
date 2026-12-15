import type { Notification, NotificationGroup, NotificationGroupPage } from "../api/types.ts";

/** Inbox drawer tabs: `unread` (unread groups plus current needs input) or `all`. */
export type InboxFilter = "unread" | "all";

/** Sessions with no notification history have no read state. */
export function silentSessions(tab: InboxFilter, page: NotificationGroupPage | undefined) {
  return tab === "all" ? (page?.waitingSessions ?? []) : [];
}

export type InboxRow = { group: NotificationGroup; unread: boolean };

const waiting = (n: NotificationGroup) => Number(n.currentState === "needs_input");

/** Server order: groups needing input first, then newest event first. */
export const inboxOrder = (a: NotificationGroup, b: NotificationGroup) => waiting(b) - waiting(a) || b.id - a.id;

/**
 * One group per key across loaded pages. A live state change can move a group across a page boundary: the newest page
 * wins, so the same task never renders twice after loading older pages.
 */
export function mergeInboxPages(pages: readonly { groups: readonly NotificationGroup[] }[]): NotificationGroup[] {
  const byKey = new Map<string, NotificationGroup>();
  for (const page of pages) {
    for (const group of page.groups) if (!byKey.has(group.key)) byKey.set(group.key, group);
  }
  return [...byKey.values()].toSorted(inboxOrder);
}

/**
 * The row's "N new" count, or null. A group of one event shows none: its unread square and title weight already say
 * it is new.
 */
export function newCount({ group, unread }: InboxRow): number | null {
  return unread && group.unreadCount > 0 && group.eventCount > 1 ? group.unreadCount : null;
}

/**
 * Rows to render. `kept` holds groups the Unread tab showed earlier this visit: once read they drop out of the
 * server's unread list but stay here, read, so rows never jump while the drawer is open. `readNow` maps groups read
 * here, before their refetch lands, to their newest event id then: a newer event makes the group unread again.
 */
export function inboxRows(
  items: readonly NotificationGroup[],
  kept: ReadonlyMap<string, NotificationGroup>,
  readNow: ReadonlyMap<string, number>,
): InboxRow[] {
  const live = new Set(items.map((n) => n.key));
  const gone = [...kept.values()].filter((n) => !live.has(n.key)).map((n) => ({ ...n, unreadCount: 0 }));
  return [...items, ...gone]
    .toSorted(inboxOrder)
    .map((group) => ({ group, unread: group.unreadCount > 0 && group.id > (readNow.get(group.key) ?? 0) }));
}

/**
 * The task whose pending requests a notification row may read; null for none. On Teams (#903, #908) the server leaves a
 * session's details out of a row for anyone but the run's initiator: no session ID, no request read. An agent run's
 * questions follow the task (any member who sees it).
 */
export function notificationRequestsTask(n: Pick<Notification, "taskId" | "externalSessionId" | "agentRun">, teams: boolean): number | null {
  if (n.taskId === null) return null;
  if (!teams || n.agentRun) return n.taskId;
  return n.externalSessionId === null || n.externalSessionId === "" ? null : n.taskId;
}

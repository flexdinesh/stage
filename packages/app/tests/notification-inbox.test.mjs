import assert from "node:assert/strict";
import { test } from "node:test";
import { inboxRows, mergeInboxPages, newCount, notificationRequestsTask, silentSessions } from "../src/lib/notification-inbox.ts";

const group = (key, id, extra = {}) => ({
  key,
  id,
  eventCount: 1,
  unreadCount: 1,
  currentState: "running",
  title: key,
  createdAt: "2026-12-09T00:00:00Z",
  ...extra,
});

test("14 silent waiting sessions appear only under All, even with no unread groups", () => {
  const waitingSessions = Array.from({ length: 14 }, (_, i) => ({ connectionId: 1, externalSessionId: String(i) }));
  const page = { groups: [], unread: 0, waitingSessions };
  assert.deepEqual(silentSessions("unread", page), []);
  assert.deepEqual(silentSessions("all", page), waitingSessions);
  assert.deepEqual(silentSessions("all", undefined), []);
});

test("pages merge one group per key, newest page wins, needs input first", () => {
  const moved = group("task:1", 9);
  const stale = group("task:1", 3);
  const waiting = group("task:2", 2, { currentState: "needs_input" });
  const merged = mergeInboxPages([{ groups: [moved, group("task:3", 5)] }, { groups: [stale, waiting] }]);
  assert.deepEqual(merged.map((n) => n.key), ["task:2", "task:1", "task:3"]);
  assert.equal(merged[1], moved);
});

test("unread follows unreadCount; read groups render read", () => {
  const rows = inboxRows([group("task:1", 2), group("task:2", 1, { unreadCount: 0 })], new Map(), new Map());
  assert.deepEqual(rows.map((r) => [r.group.key, r.unread]), [["task:1", true], ["task:2", false]]);
});

test("a group read this visit stays in the Unread tab, read, after leaving the server's unread list", () => {
  const read = group("task:1", 4);
  const kept = new Map([[read.key, read], ["task:2", group("task:2", 3)]]);
  const rows = inboxRows([group("task:2", 3)], kept, new Map());
  assert.deepEqual(rows.map((r) => [r.group.key, r.unread, r.group.unreadCount]), [["task:1", false, 0], ["task:2", true, 1]]);
});

test("a local read hides the marker until refetch, unless a newer event arrived", () => {
  const readNow = new Map([["task:1", 4], ["task:2", 4]]);
  const rows = inboxRows([group("task:1", 4), group("task:2", 6)], new Map(), readNow);
  assert.deepEqual(rows.map((r) => [r.group.key, r.unread]), [["task:2", true], ["task:1", false]]);
});

test("N new shows on unread groups of more than one event only", () => {
  // One event: the unread square and title weight already say it is new.
  assert.equal(newCount({ group: group("a", 1, { eventCount: 1, unreadCount: 1 }), unread: true }), null);
  assert.equal(newCount({ group: group("b", 2, { eventCount: 3, unreadCount: 2 }), unread: true }), 2);
  // Read here before the refetch lands: no count.
  assert.equal(newCount({ group: group("c", 3, { eventCount: 3, unreadCount: 2 }), unread: false }), null);
  assert.equal(newCount({ group: group("d", 4, { eventCount: 3, unreadCount: 0 }), unread: true }), null);
});


const row = (extra) => ({ taskId: 12, externalSessionId: "thr-908", agentRun: false, ...extra });

test("a notification row reads its task's requests only where the server kept its session (Teams: the initiator's)", () => {
  assert.equal(notificationRequestsTask(row(), true), 12, "the initiator's row keeps its session");
  assert.equal(notificationRequestsTask(row({ externalSessionId: null }), true), null, "someone else's run: no request read");
  assert.equal(notificationRequestsTask(row({ externalSessionId: "" }), true), null);
  assert.equal(notificationRequestsTask(row({ externalSessionId: null, agentRun: true }), true), 12, "an agent run's questions follow the task");
  assert.equal(notificationRequestsTask(row({ taskId: null }), true), null);
  assert.equal(notificationRequestsTask(row({ externalSessionId: null }), false), 12, "legacy and personal unchanged");
});

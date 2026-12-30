import assert from "node:assert/strict";
import { test } from "node:test";
import { POLL } from "../src/lib/polling.ts";
import { moveQueued, queuePoll, queueView, taskQueueKey } from "../src/lib/sessionQueue.ts";

test("queued previews preserve native order and show known metadata", () => {
  const later = "2026-11-29T02:00:00Z";
  const earlier = "2026-11-29T01:00:00Z";
  const messages = [
    { id: "second", text: " Review\n\n the patch ", delivery: "queue", createdAt: later, source: "stage" },
    { id: "first", text: "Run checks", delivery: "steer", createdAt: earlier, source: "harness" },
    { id: "unknown", text: "Follow up", delivery: "queue", createdAt: "0001-01-01T00:00:00Z", source: "", truncated: true },
    { id: "blank", text: "  ", delivery: "queue", createdAt: "", source: "" },
  ];
  assert.deepEqual(queueView(messages), [
    { id: "second", text: " Review\n\n the patch ", preview: "Review the patch", canSteer: true, editable: true, at: later, source: "Stage", moveDown: "unknown" },
    { id: "first", text: "Run checks", preview: "Run checks", canSteer: false, editable: true, at: earlier, source: "Harness", moveUp: "second", moveDown: "blank" },
    { id: "unknown", text: "Follow up", preview: "Follow up", canSteer: true, editable: false, at: null, source: null, moveUp: "first", moveDown: null },
    { id: "blank", text: "  ", preview: "Message preview unavailable", canSteer: true, editable: true, at: null, source: null, moveUp: "unknown" },
  ]);
  assert.deepEqual(queueView([]), []);
});

test("queue state distinguishes tasks, attempts and native sessions", () => {
  const session = { launchAttempt: 2, externalSessionId: "first" };
  const key = taskQueueKey(7, session);
  assert.deepEqual(taskQueueKey(7, { ...session, state: "needs_input" }), key);
  assert.notDeepEqual(taskQueueKey(8, session), key);
  assert.notDeepEqual(taskQueueKey(7, { ...session, launchAttempt: 3 }), key);
  assert.notDeepEqual(taskQueueKey(7, { ...session, externalSessionId: "second" }), key);
});

const ids = (messages) => messages.map((message) => message.id);

test("moves follow the native before-target rule", () => {
  const queue = ["a", "b", "c"].map((id) => ({ id, text: id, delivery: "queue", createdAt: "", source: "" }));
  assert.deepEqual(ids(moveQueued(queue, "c", "a")), ["c", "a", "b"]);
  assert.deepEqual(ids(moveQueued(queue, "a", null)), ["b", "c", "a"]);
  assert.deepEqual(ids(moveQueued(queue, "a", "c")), ["b", "a", "c"]);
  // Each row's move targets reproduce one step up or down.
  for (const [index, row] of queueView(queue).entries()) {
    if ("moveUp" in row) assert.equal(ids(moveQueued(queue, row.id, row.moveUp)).indexOf(row.id), index - 1);
    if ("moveDown" in row) assert.equal(ids(moveQueued(queue, row.id, row.moveDown)).indexOf(row.id), index + 1);
  }
  assert.deepEqual(ids(moveQueued(queue, "gone", null)), ["a", "b", "c"]);
  assert.deepEqual(ids(moveQueued(queue, "a", "gone")), ["a", "b", "c"]);
});

test("a running queue polls slowly only while its harness pushes over a live stream", () => {
  const live = { changedAt: "2026-11-29T02:00:00Z", live: true };
  assert.equal(queuePoll(true, undefined), POLL.live);
  assert.equal(queuePoll(true, live), POLL.pushed);
  // A failed or reconnecting stream may miss changes: back to the live cadence.
  assert.equal(queuePoll(true, { ...live, live: false }), POLL.live);
  // An ended turn re-reads only on a pushed change or a write.
  assert.equal(queuePoll(false, live), false);
  assert.equal(queuePoll(false, undefined), false);
  assert.ok(POLL.pushed > POLL.live);
});

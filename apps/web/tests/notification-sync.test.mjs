import assert from "node:assert/strict";
import { test } from "node:test";
import { staleTags } from "../src/platform/webPush.ts";

test("closes task/session notifications whose group was viewed on any device", () => {
  const stale = staleTags(["task-1", "session-abc", "task-2", "session-xyz"], new Set(["task-2", "session-xyz"]));
  assert.deepEqual([...stale].toSorted(), ["session-abc", "task-1"]);
});

test("closes tree and schedule notifications whose group was viewed", () => {
  const stale = staleTags(["tree-3", "schedule-4", "tree-5", "schedule-6"], new Set(["tree-5", "schedule-6"]));
  assert.deepEqual([...stale].toSorted(), ["schedule-4", "tree-3"]);
});

test("keeps unread groups, foreign tags and untagged notifications", () => {
  const stale = staleTags(["task-1", "test", null, "other-1", "thread-legacy", "tasks-1", "trees-1", "project-1"], new Set(["task-1"]));
  assert.deepEqual([...stale], []);
});

test("nothing unread closes every shown task/session notification once", () => {
  const stale = staleTags(["task-1", "task-1", "session-a"], new Set());
  assert.deepEqual([...stale].toSorted(), ["session-a", "task-1"]);
});

test("delivery listeners fire on the service worker's push message only, and unsubscribe", async () => {
  const { webPushNotifications } = await import("../src/platform/webPush.ts");
  const sw = new EventTarget();
  const original = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  Object.defineProperty(globalThis, "navigator", { value: { serviceWorker: sw }, configurable: true });
  try {
    let delivered = 0;
    const off = webPushNotifications({}).onDelivered(() => delivered++);
    sw.dispatchEvent(new MessageEvent("message", { data: { type: "push" } }));
    sw.dispatchEvent(new MessageEvent("message", { data: { type: "other" } }));
    sw.dispatchEvent(new MessageEvent("message", { data: "push" }));
    off();
    sw.dispatchEvent(new MessageEvent("message", { data: { type: "push" } }));
    assert.equal(delivered, 1);
  } finally {
    if (original !== undefined) Object.defineProperty(globalThis, "navigator", original);
  }
});

test("without service workers, delivery subscription is a no-op", async () => {
  const { webPushNotifications } = await import("../src/platform/webPush.ts");
  const original = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  Object.defineProperty(globalThis, "navigator", { value: {}, configurable: true });
  try {
    const off = webPushNotifications({}).onDelivered(() => assert.fail("never"));
    off();
    await webPushNotifications({}).closeShown("task-1");
    await webPushNotifications({}).syncShown();
  } finally {
    if (original !== undefined) Object.defineProperty(globalThis, "navigator", original);
  }
});

// Teams v1 (#903, #910): a tab's late sync or close for one team never closes another team's alerts.
test("a late notification sync for Red, answered after Blue's alerts appeared, closes only Red's viewed alerts", async (t) => {
  const { webPushNotifications } = await import("../src/platform/webPush.ts");
  const alerts = [];
  const alert = (tag, team) => {
    const n = { tag, data: { tag, team }, closed: false, close: () => { n.closed = true; } };
    alerts.push(n);
    return n;
  };
  const registration = { getNotifications: async () => alerts.filter((n) => !n.closed) };
  const original = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  Object.defineProperty(globalThis, "navigator", {
    value: { serviceWorker: { getRegistration: async () => registration, ready: Promise.resolve(registration) } },
    configurable: true,
  });
  t.after(() => original === undefined ? Reflect.deleteProperty(globalThis, "navigator") : Object.defineProperty(globalThis, "navigator", original));

  const asked = Promise.withResolvers();
  const redTags = Promise.withResolvers();
  // Each team's API is bound to its own transport; Red's unread-tags answer is held until the test releases it.
  const apiFor = (transport) => ({
    unreadNotificationTags: transport === "red"
      ? () => {
        asked.resolve();
        return redTags.promise;
      }
      : async () => ({ tags: ["task-1"] }),
  });
  const push = webPushNotifications({}, { apiFor });
  const red = push.forTeam(3, "red");
  const blue = push.forTeam(4, "blue");
  const redViewed = alert("task-1", 3);
  const blueSameTag = alert("task-1", 4);
  const sync = red.syncShown();
  await asked.promise;
  // Blue's alerts arrive (from a Blue tab) while Red's answer is still in flight.
  const blueLater = alert("task-2", 4);
  const redLater = alert("task-2", 3);
  redTags.resolve({ tags: [] });
  await sync;
  assert.equal(redViewed.closed, true, "Red's viewed alert closes");
  assert.equal(blueSameTag.closed, false, "Blue's alert with the same tag stays");
  assert.equal(blueLater.closed, false);
  assert.equal(redLater.closed, false, "an alert newer than the check waits for the next sync");

  // A late close from Red's view (it marked task-2 read) closes Red's alert only.
  await red.closeShown("task-2");
  assert.equal(redLater.closed, true);
  assert.equal(blueLater.closed, false);
  // Blue's own sync closes Blue's viewed alerts only.
  await blue.syncShown();
  assert.equal(blueLater.closed, true);
  assert.equal(blueSameTag.closed, false, "task-1 is still unread in Blue");
});

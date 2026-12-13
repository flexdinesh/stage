import assert from "node:assert/strict";
import { test } from "node:test";
import { afterLaunch, notifyAskVariant, parseNotifyAsk } from "../src/lib/notifyAsk.ts";

test("the first launch arms the ask; an answer is never undone", () => {
  assert.equal(afterLaunch(null), "pending");
  assert.equal(afterLaunch("pending"), "pending");
  assert.equal(afterLaunch("done"), "done");
  assert.equal(parseNotifyAsk("pending"), "pending");
  assert.equal(parseNotifyAsk("done"), "done");
  assert.equal(parseNotifyAsk("junk"), null);
  assert.equal(parseNotifyAsk(null), null);
});

test("the ask shows only while armed and this device can still turn notifications on", () => {
  assert.equal(notifyAskVariant("pending", "off", undefined), "enable");
  assert.equal(notifyAskVariant("pending", "off", "native"), "enable");
  assert.equal(notifyAskVariant("pending", "ios-install", "web-push"), "install");
  for (const state of ["on", "blocked", "insecure", "unsupported", undefined]) {
    assert.equal(notifyAskVariant("pending", state, undefined), null, String(state));
  }
  assert.equal(notifyAskVariant(null, "off", undefined), null, "never before a launch");
  assert.equal(notifyAskVariant("done", "off", undefined), null, "never after an answer");
});

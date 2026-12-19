import assert from "node:assert/strict";
import { test } from "node:test";
import { composerDelivery, isSendKey, MAX_MESSAGE_BYTES, sendable, sessionMessage } from "../src/lib/sessionComposer.ts";

const clear = { ready: true, count: 0 };
const offered = { available: true };
const ops = { send: offered, steer: offered, queue: offered };
const modes = (state, operations = ops, requests = clear) => composerDelivery(state, operations, requests, "Fixture");
const withSession = (state, sessionOps) => composerDelivery(state, ops, clear, "Fixture", sessionOps);

test("running exposes only native delivery modes with Steer as primary", () => {
  assert.deepEqual(modes("running").buttons, ["steer", "queue"]);
  assert.deepEqual(modes("running", {
    queue: offered, send: offered, steer: { available: false, reason: "No turn to steer." },
  }), { buttons: ["queue"], blocked: [], reasons: ["No turn to steer."], notice: [] });
  assert.deepEqual(modes("running", { send: offered }).buttons, []);
});

test("ended turns send, and a needs-input reply waits for known requests", () => {
  for (const state of ["done", "idle", "needs_input"]) assert.deepEqual(modes(state).buttons, ["send"]);
  for (const requests of [{ ready: false, count: 0 }, { ready: true, count: 1 }, { ...clear, unlisted: "Approve in Fixture." }]) {
    assert.deepEqual(modes("needs_input", ops, requests).buttons, []);
  }
  for (const state of ["launching", "failed", "interrupted", "cancelled", "backlog"]) {
    assert.deepEqual(modes(state).buttons, []);
  }
  assert.deepEqual(modes("done", { send: { available: false, reason: "Resume the session." } }).reasons, ["Resume the session."]);
});

test("a session's own refusal narrows the connection's offer and is shown disabled with its reason", () => {
  const inDesktop = { available: false, reason: "This session continues in Claude Desktop; reply there." };
  const session = { send: inDesktop, steer: inDesktop, queue: inDesktop };
  assert.deepEqual(withSession("done", session), { buttons: [], blocked: ["send"], reasons: [], notice: [inDesktop.reason] });
  assert.deepEqual(withSession("running", session), { buttons: [], blocked: ["steer", "queue"], reasons: [], notice: [inDesktop.reason] });
  // Partly refused: the rest stays offered.
  assert.deepEqual(withSession("running", { steer: { available: false, reason: "Moving." }, queue: offered }), {
    buttons: ["queue"], blocked: ["steer"], reasons: [], notice: ["Moving."],
  });
  // A blank reason still says why.
  assert.deepEqual(withSession("done", { send: { available: false } }).notice, ["Send is unavailable for this session now."]);
});

test("a session state never offers what the connection doesn't, and an unreported one changes nothing", () => {
  const connection = { send: { available: false, reason: "Resume the session." } };
  const narrowed = (sessionOps) => composerDelivery("done", connection, clear, "Fixture", sessionOps);
  assert.deepEqual(narrowed({ send: offered }), { buttons: [], blocked: [], reasons: ["Resume the session."], notice: [] });
  assert.deepEqual(narrowed({ send: { available: false, reason: "In another app." } }), {
    buttons: [], blocked: [], reasons: ["Resume the session."], notice: [],
  });
  for (const state of ["done", "running"]) {
    assert.deepEqual(composerDelivery(state, ops, clear, "Fixture", undefined), modes(state));
    assert.deepEqual(composerDelivery(state, ops, clear, "Fixture", {}), modes(state));
  }
  // State gates come first: pending requests still lead.
  assert.deepEqual(composerDelivery("needs_input", ops, { ready: true, count: 1 }, "Fixture", { send: { available: false, reason: "x" } }).reasons,
    ["Answer the pending requests above."]);
});

test("only a Send reply guards the needs-input revision", () => {
  assert.deepEqual(sessionMessage("answer", "send", "needs_input", 7), {
    text: "answer", delivery: "send", expectedStateRevision: 7,
  });
  assert.deepEqual(sessionMessage("next", "send", "done", 7), { text: "next", delivery: "send" });
  assert.deepEqual(sessionMessage("next", "queue", "running", 7), { text: "next", delivery: "queue" });
});

test("the limit is UTF-8 bytes and shortcuts leave normal Enter and IME alone", () => {
  const exact = "é".repeat(MAX_MESSAGE_BYTES / 2);
  assert.equal(sendable(exact), true);
  assert.equal(sendable(exact + "x"), false);
  assert.equal(sendable(" \n\t"), false);
  for (const [ctrlKey, metaKey, isComposing, expected] of [
    [true, false, false, true], [false, true, false, true], [false, false, false, false], [true, false, true, false],
  ]) {
    assert.equal(isSendKey({ key: "Enter", ctrlKey, metaKey, isComposing }), expected);
  }
});

test("the composer gives no reason while it reads what the session takes", () => {
  for (const delivery of [
    composerDelivery("running", undefined, { ready: true, count: 0 }, "T3"),
    composerDelivery("needs_input", undefined, { ready: false, count: 0 }, "T3"),
  ]) {
    assert.equal(delivery.checking, true);
    assert.deepEqual([delivery.buttons, delivery.reasons], [[], []]);
  }
});

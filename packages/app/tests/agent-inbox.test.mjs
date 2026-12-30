import assert from "node:assert/strict";
import { test } from "node:test";
import { ANSWER_FIRST, conversation, conversationKey, messageBlock, questionStatus, speaker, withdrawnText } from "../src/lib/agentInbox.ts";

const question = (id, askedAt, extra = {}) => ({
  id, requestId: `q${id}`, question: `Question ${id}?`, options: [], askedAt, askedBy: "agent",
  answer: null, answeredAt: null, answeredBy: null, closedAt: null, closeReason: null, ...extra,
});
const message = (id, createdAt, text = `Message ${id}`) => ({ id, text, createdAt });

test("the timeline interleaves the agent's notes, questions and messages oldest first", () => {
  const inbox = {
    questions: [question(1, "2026-12-01T10:00:00Z"), question(2, "2026-12-01T10:30:00Z")],
    messages: [message(40, "2026-12-01T10:10:00Z"), message(41, "2026-12-01T10:45:00Z")],
    notes: [message(38, "2026-12-01T09:50:00Z", "Started"), message(44, "2026-12-01T11:00:00Z", "Done")],
  };
  assert.deepEqual(conversation(inbox).map(conversationKey), ["note-38", "question-1", "message-40", "question-2", "message-41", "note-44"]);
});

test("a timeline tie keeps the question first, then the lower id; no inbox is empty", () => {
  const at = "2026-12-01T10:00:00Z";
  const inbox = { questions: [question(3, at)], messages: [message(9, at), message(8, at)], notes: [message(7, at)] };
  assert.deepEqual(conversation(inbox).map(conversationKey), ["question-3", "note-7", "message-8", "message-9"]);
  assert.deepEqual(conversation(null), []);
  assert.deepEqual(conversation({ questions: [], messages: [], notes: [] }), []);
});

test("a question is answered, withdrawn when the claim closed first, or waiting", () => {
  assert.deepEqual(
    questionStatus(question(1, "2026-12-01T10:00:00Z", { answer: "Yes", answeredBy: "user", answeredAt: "2026-12-01T10:05:00Z" })),
    { kind: "answered", answer: "Yes", by: "user", at: "2026-12-01T10:05:00Z" },
  );
  // An answer wins over a later close: the claimant got it before it reported.
  assert.equal(questionStatus(question(1, "x", { answer: "Yes", closedAt: "y", closeReason: "reported" })).kind, "answered");
  assert.deepEqual(questionStatus(question(2, "x", { closedAt: "2026-12-01T11:00:00Z", closeReason: "released" })), { kind: "withdrawn", at: "2026-12-01T11:00:00Z" });
  assert.deepEqual(questionStatus(question(3, "x")), { kind: "waiting" });
});

test("speakers and withdrawn reasons read in the row's words", () => {
  assert.equal(speaker("user"), "you");
  assert.equal(speaker("agent"), "agent");
  assert.equal(speaker(null), null);
  assert.equal(withdrawnText("reported"), "Withdrawn · the agent reported");
  assert.equal(withdrawnText("released"), "Withdrawn · the claim was released");
  assert.equal(withdrawnText(null), "Withdrawn");
});

test("Send to agent waits while a question pends: answer it instead", () => {
  assert.equal(messageBlock({ state: "running" }), null);
  assert.equal(messageBlock({ state: "needs_input" }), ANSWER_FIRST);
  assert.equal(ANSWER_FIRST, "Answer the question above.");
});

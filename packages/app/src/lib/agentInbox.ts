// An agent-run task's record under its claim (the Agent view): the claimant's notes and questions, their answers, and
// the messages a person left it as task notes. Pure ordering, labels and the Message gate; UI in session/AgentView.tsx.
import type { AgentInbox, AgentMessage, AgentQuestion, AgentRunActor, TaskState } from "../api/types.ts";

/** One timeline row, at the time it was asked or written: a question, a person's message, or the agent's own note. */
export type ConversationItem =
  | { kind: "question"; at: string; question: AgentQuestion }
  | { kind: "message"; at: string; message: AgentMessage }
  | { kind: "note"; at: string; message: AgentMessage };

/** The row's stable key within the timeline. */
export const conversationKey = (item: ConversationItem) => `${item.kind}-${item.kind === "question" ? item.question.id : item.message.id}`;

/**
 * Notes, questions and messages interleaved oldest first; a tie keeps the question first, then the lower id (journal
 * order for notes and messages).
 */
export function conversation(inbox: Pick<AgentInbox, "questions" | "messages" | "notes"> | null): ConversationItem[] {
  if (inbox === null) return [];
  const items: ConversationItem[] = [
    ...inbox.questions.map((question): ConversationItem => ({ kind: "question", at: question.askedAt, question })),
    ...inbox.messages.map((message): ConversationItem => ({ kind: "message", at: message.createdAt, message })),
    ...inbox.notes.map((message): ConversationItem => ({ kind: "note", at: message.createdAt, message })),
  ];
  const id = (item: ConversationItem) => (item.kind === "question" ? item.question.id : item.message.id);
  return items.toSorted((a, b) => Date.parse(a.at) - Date.parse(b.at) || Number(a.kind !== "question") - Number(b.kind !== "question") || id(a) - id(b));
}

/** Where a question stands: answered (by whom, when), withdrawn unanswered, or still waiting on the user. */
export type QuestionStatus =
  | { kind: "answered"; answer: string; by: AgentRunActor | null; at: string | null }
  | { kind: "withdrawn"; at: string }
  | { kind: "waiting" };

export function questionStatus(q: Pick<AgentQuestion, "answer" | "answeredBy" | "answeredAt" | "closedAt">): QuestionStatus {
  if (q.answer !== null) return { kind: "answered", answer: q.answer, by: q.answeredBy, at: q.answeredAt };
  if (q.closedAt !== null) return { kind: "withdrawn", at: q.closedAt };
  return { kind: "waiting" };
}

/** Who a Conversation line names: "agent", or "you" for the user (an unknown answerer reads "answered"). */
export const speaker = (actor: AgentRunActor | null) => (actor === "user" ? "you" : actor === "agent" ? "agent" : null);

/** Why a withdrawn question closed, as its status line's detail. */
export const withdrawnText = (reason: AgentQuestion["closeReason"]) =>
  reason === "reported" ? "Withdrawn · the agent reported" : reason === "released" ? "Withdrawn · the claim was released" : "Withdrawn";

export const ANSWER_FIRST = "Answer the question above.";

/**
 * Why Send to agent is off: the task waits on the claimant's question (shown above the composer), which takes an
 * answer, not a message. Null when a message can go.
 */
export const messageBlock = (t: { state: TaskState }): string | null => (t.state === "needs_input" ? ANSWER_FIRST : null);

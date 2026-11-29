import type { QueuedMessage, SessionPush, Task } from "../api/types.ts";
import { POLL } from "./polling.ts";

export type QueueSession = Pick<Task, "launchAttempt" | "externalSessionId">;

export const taskQueueKey = (taskId: number, session: QueueSession) =>
  ["task-queue", taskId, session.launchAttempt, session.externalSessionId];

/**
 * How often a running turn's native queue is re-read: slowly while its harness pushes queue changes over a live
 * stream (each pushed change re-reads it), otherwise at the live cadence. An ended turn re-reads only on change.
 */
export function queuePoll(live: boolean, push: SessionPush | undefined): number | false {
  if (!live) return false;
  return push?.live === true ? POLL.pushed : POLL.live;
}

const sourceLabel: Record<QueuedMessage["source"], string | null> = {
  stage: "Stage",
  harness: "Harness",
  "": null,
};

const zeroTime = Date.parse("0001-01-01T00:00:00Z");

/**
 * Rows in native order. `text` is the full text when `editable`; a shortened
 * preview is never offered for editing. `moveUp` and `moveDown` are the
 * `before` targets for a move (`null`: the end), absent at the edges.
 */
export function queueView(messages: readonly QueuedMessage[]) {
  return messages.map(({ id, text, delivery, createdAt, source, truncated }, index) => {
    const timestamp = Date.parse(createdAt);
    const up = messages[index - 1];
    const down = index < messages.length - 1 ? (messages[index + 2]?.id ?? null) : undefined;
    return {
      id,
      text,
      preview: text.trim().replace(/\s+/g, " ") || "Message preview unavailable",
      canSteer: delivery === "queue",
      editable: truncated !== true,
      at: Number.isFinite(timestamp) && timestamp !== zeroTime ? createdAt : null,
      source: sourceLabel[source],
      ...(up === undefined ? {} : { moveUp: up.id }),
      ...(down === undefined ? {} : { moveDown: down }),
    };
  });
}

/** The queue after moving `id` before `before`, or to the end with `null`. */
export function moveQueued(messages: readonly QueuedMessage[], id: string, before: string | null): QueuedMessage[] {
  const moving = messages.find((message) => message.id === id);
  if (moving === undefined) return [...messages];
  const rest = messages.filter((message) => message.id !== id);
  const at = before === null ? rest.length : rest.findIndex((message) => message.id === before);
  if (at < 0) return [...messages];
  return [...rest.slice(0, at), moving, ...rest.slice(at)];
}

import type { FinishedBy, Review, SessionActivity, Task, TaskState, TaskStatus, UpdateTaskRequest } from "../api/types.ts";
import { changedFields } from "./changes.ts";
import { isRetired } from "./harnesses.ts";

const STARTABLE: readonly TaskState[] = ["backlog", "failed", "interrupted", "cancelled"];
const ACTIVE: readonly TaskState[] = ["launching", "running", "needs_input"];

/** POST /tasks/:id/start allowed (never for a replaced connection). Blocked tasks require user completion of every need. */
export const canStart = (t: Task) => !isRetired(t) && t.acceptanceId === null && t.closedAt === null && t.readiness !== "blocked" && (t.treeStatus === null || t.treeStatus === "open") && STARTABLE.includes(t.state);
/** Backlog tree member with a need not accepted yet: it starts when every need is completed. */
export const isWaiting = (t: Task) => t.readiness === "blocked";

/** "#12", or "#3, #5": the tasks a task needs, for copy. */
export const waitTarget = (t: Pick<Task, "needs">) => t.needs.map((id) => `#${id}`).join(", ");
/** Session is live: stop allowed, delete refused. */
export const isActive = (t: Task) => ACTIVE.includes(t.state);
/** Never for agent-run work: Stage follows no session of it (ADR 0016). */
export const canStop = (t: Task) => !isRetired(t) && t.externalSessionId !== null && isActive(t) && t.agentRun?.active !== true;
/** Stage edits launch settings only for work it can start. */
export const isFullyEditable = (t: Task) => t.state === "backlog";
/** Accepted: satisfies dependents until explicitly reopened. */
export const isFinal = (t: Task) => t.acceptanceId !== null;
/** Closed (ADR 0031): a decision not to do it; it never releases dependents and refuses changes until reopened. */
export const isClosed = (t: Pick<Task, "closedAt">) => t.closedAt !== null;
/** When the task reached its outcome: its acceptance, else its close; null while open. Completed groups sort on it. */
export const outcomeAt = (t: Pick<Task, "completedAt" | "closedAt">): string | null => t.completedAt ?? t.closedAt;
/** Why Close is refused now ("Stop it first."); null when it can close. A completed task is reopened first. */
export function closeBlock(t: Pick<Task, "state" | "acceptanceId" | "closedAt">): string | null {
  if (t.closedAt !== null) return "Already closed.";
  if (t.acceptanceId !== null) return "Reopen it first: a completed task does not close.";
  if (ACTIVE.includes(t.state)) return "Stop it first: a running task or one waiting on input does not close.";
  return null;
}

/** The review policy in the UI's words. */
export const REVIEW_LABELS: Record<Review, string> = { optional: "Agent may complete", required: "Review required" };

/** What a review policy does, as a caption under its control. */
export const REVIEW_MEANING: Record<Review, string> = {
  optional: "An agent reporting done completes the task.",
  required: "A done task waits for you to complete it.",
};

/** A finished run its review policy holds for a person: done, not completed, review required. */
export const heldForReview = (t: Pick<Task, "state" | "acceptanceId" | "effectiveReview">) =>
  t.state === "done" && t.acceptanceId === null && t.effectiveReview === "required";

/** A status chip: the task's one status (see `TaskStatus`). */
export type StatusChip = TaskStatus;

/** A task's status chip: its server-derived `status`. */
export const statusChip = (t: Pick<Task, "status">): StatusChip => t.status;

/** A status chip for work not started yet (backlog): phone rows draw its marker hollow. */
export const notStarted = (c: StatusChip): boolean => c === "backlog";

/** Running includes unconfirmed launches and agent claims. Other uses of the run tone stay still. */
export const isLive = (c: StatusChip): boolean => c === "running";

/** `isLive` for an execution state, where no status is at hand (a notification, a session link). */
export const isLiveState = (s: TaskState): boolean => s === "running" || s === "launching";

/** The status an open (neither completed nor closed) task has, as the server derives it from its execution state. */
export function openStatus(t: Pick<Task, "state">): TaskStatus {
  switch (t.state) {
    case "done":
      return "to_review";
    case "launching":
    case "running":
      return "running";
    case "interrupted":
    case "cancelled":
    case "failed":
      return "failed";
    default:
      return t.state;
  }
}

/** "need #3 closed", "needs #3, #5 closed". */
const closedNeedsText = (ids: readonly number[]) => `need${ids.length === 1 ? "" : "s"} ${ids.map((id) => `#${id}`).join(", ")} closed`;

/**
 * The detail beside a status chip that the chip no longer carries (ADR 0031), as mono meta: a backlog task's readiness
 * ("ready", "blocked", "blocked · need #4 closed"), "launching", or how a failed run ended ("interrupted",
 * "cancelled"). `blocked`: its connection cannot launch it now, so a ready task carries no "ready". Null when none.
 */
export function statusTag(t: Pick<Task, "status" | "state" | "readiness" | "closedNeeds">, { blocked = false }: { blocked?: boolean } = {}): string | null {
  switch (t.status) {
    case "backlog":
      if (t.closedNeeds.length > 0) return `blocked · ${closedNeedsText(t.closedNeeds)}`;
      if (t.readiness === "blocked") return "blocked";
      return t.readiness === "ready" && !blocked ? "ready" : null;
    case "running":
      return t.state === "launching" ? "launching" : null;
    case "failed":
      return t.state === "interrupted" || t.state === "cancelled" ? t.state : null;
    default:
      return null;
  }
}

/** A tag's tooltip, where its word alone says too little. */
export const statusTagTitle = (tag: string): string | undefined =>
  tag === "launching" ? "Launch not confirmed yet." : tag.startsWith("blocked · ") ? "A closed need never releases its dependents: remove the need or close this task." : undefined;

const BY: Record<FinishedBy, string> = { user: "you", agent: "agent", system: "Stage" };

/** "you", "agent" or "Stage": who finished it, as provenance reads it. */
export const finishedByLabel = (by: FinishedBy) => BY[by];

/**
 * The provenance line of a finished task (ADR 0031): `completed by agent`, `closed by you · "reason"`, `closed with
 * tree`; null while open or when the server names no one.
 */
export function outcomeProvenance(t: Pick<Task, "status" | "completedBy" | "closedBy" | "closeReason" | "closedWithTree">): string | null {
  if (t.status === "completed") return t.completedBy === null ? null : `completed by ${BY[t.completedBy]}`;
  if (t.status !== "closed") return null;
  if (t.closedWithTree) return "closed with tree";
  if (t.closedBy === null) return null;
  const reason = t.closeReason === null || t.closeReason.trim() === "" ? "" : ` · "${t.closeReason.trim()}"`;
  return `closed by ${BY[t.closedBy]}${reason}`;
}

const SESSION_ACTIVITY_META: Record<SessionActivity, string> = { active: "session active", needs_input: "session needs input" };

/** Row meta for a completed task whose session went on after completion; null otherwise. */
export const sessionActivityMeta = (t: Pick<Task, "sessionActivity">): string | null =>
  t.sessionActivity === null ? null : SESSION_ACTIVITY_META[t.sessionActivity];

// ---- Editing ----

/** A task's editable fields as an edit form opened, in update-body shape: what `taskEditChanges` compares against. */
export function taskEditBaseline(task: Pick<Task, "projectId" | "title" | "prompt" | "connectionId" | "workspaceId" | "executionConfig" | "attachments">): UpdateTaskRequest {
  const config = task.executionConfig;
  return {
    projectId: task.projectId,
    title: task.title,
    prompt: task.prompt,
    connectionId: task.connectionId,
    ...(task.workspaceId === undefined ? {} : { workspaceId: task.workspaceId }),
    ...(config === null || config === undefined ? {} : { executionConfig: { ...config, options: config.options ?? [] } }),
    attachmentIds: task.attachments.map((a) => a.id),
  };
}

/**
 * The update body for a full edit: only the fields that differ from the baseline, so an untouched field never
 * reverts a change another client made while the form was open. A new project or harness also carries the
 * execution config, which the server checks against them. Switching to no harness clears the workspace and sends no
 * config: the server clears both with the connection.
 */
export function taskEditChanges(baseline: UpdateTaskRequest, next: UpdateTaskRequest): UpdateTaskRequest {
  const body = changedFields(baseline, next);
  if (body.connectionId === null) {
    delete body.executionConfig;
    return { ...body, workspaceId: null };
  }
  if (body.projectId === undefined && body.connectionId === undefined && body.workspaceId === undefined) return body;
  return {
    ...body,
    ...(next.executionConfig === undefined ? {} : { executionConfig: next.executionConfig }),
  };
}

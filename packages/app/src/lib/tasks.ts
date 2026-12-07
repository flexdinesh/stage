import type { Review, SessionActivity, Task, TaskState, TaskStatus, UpdateTaskRequest } from "../api/types.ts";
import { changedFields } from "./changes.ts";
import { isRetired } from "./harnesses.ts";

const STARTABLE: readonly TaskState[] = ["backlog", "failed", "interrupted", "cancelled"];
const ACTIVE: readonly TaskState[] = ["launching", "running", "needs_input"];

/** POST /tasks/:id/start allowed (never for a replaced connection). Blocked tasks require user completion of every need. */
export const canStart = (t: Task) => !isRetired(t) && t.acceptanceId === null && t.readiness !== "blocked" && (t.treeStatus === null || t.treeStatus === "open") && STARTABLE.includes(t.state);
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

/**
 * A task's status chip: its server-derived `status`. A ready task its connection cannot launch (`blocked`, from
 * launchBlock) is not ready: it reads backlog.
 */
export function statusChip(t: Pick<Task, "status">, { blocked = false }: { blocked?: boolean } = {}): StatusChip {
  return blocked && t.status === "ready" ? "backlog" : t.status;
}

/** A status chip for work not started yet (backlog, blocked): phone rows draw its marker hollow. */
export const notStarted = (c: StatusChip): boolean => c === "backlog" || c === "blocked";

/** The status an open (not completed) task has, as the server derives it from its state and readiness. */
export function openStatus(t: Pick<Task, "state" | "readiness">): TaskStatus {
  if (t.state === "done") return "to_review";
  if (t.state === "backlog") return t.readiness ?? "backlog";
  return t.state;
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

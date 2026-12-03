import type { Review, Task, TaskState, UpdateTaskRequest } from "../api/types.ts";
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

/** One status chip: acceptance ("completed", "to review"), readiness, or an execution state. */
export type StatusChip = TaskState | "completed" | "to_review" | "ready" | "blocked";

/**
 * A task's status chips, acceptance first. Completed: "completed", plus the execution state only while execution is
 * active again (launching, running, needs input); an ended run (done, failed, interrupted, cancelled) or no run stays
 * unsaid. A finished run not accepted yet reads "to review"; a backlog tree member reads its readiness.
 */
export function statusChips(t: Pick<Task, "state" | "readiness" | "acceptanceId">, { blocked = false }: { blocked?: boolean } = {}): StatusChip[] {
  if (t.acceptanceId !== null) return ACTIVE.includes(t.state) ? ["completed", t.state] : ["completed"];
  if (t.state === "done") return ["to_review"];
  // A ready task its connection cannot launch (launchBlock) is not ready: it reads backlog.
  if (t.state === "backlog" && t.readiness !== null) return [blocked && t.readiness === "ready" ? "backlog" : t.readiness];
  return [t.state];
}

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

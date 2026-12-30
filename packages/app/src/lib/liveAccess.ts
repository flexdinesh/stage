// Teams v1 live session access in the app (#900, #908, docs/api.md "Live sessions"). A run attempt's live session
// (activity, conversation, requests, queue, links, messages, approvals) is its initiator's. The server decides every
// read and write and strips session fields for everyone else; these helpers decide, before mounting, which views
// and reads the caller may open at all, so a denied viewer sends no session request and sees no session control.
// Off Teams (`teams` false: personal and legacy servers) everything stays as before. On Teams a missing flag is
// denied. Pure: no React, no platform.
import type { LiveAccess, PublishedResult, Task, TaskState } from "../api/types.ts";
import { agentRunView } from "./agentRun.ts";
import { taskPath, taskSessionPath } from "./taskSession.ts";

interface LiveScoped {
  liveAccess?: LiveAccess | undefined;
}

/** Whether the caller may read the task's current live session. */
export const canReadLive = (task: LiveScoped, teams: boolean): boolean => !teams || task.liveAccess?.read === true;

/** The selected tree task links directly to its readable, recorded harness session. */
export function treeSessionPath(task: Pick<Task, "id" | "session" | "agentRun" | "liveAccess">, teams: boolean): string | null {
  return task.session && !agentRunView(task) && canReadLive(task, teams) ? taskSessionPath(task.id) : null;
}

/** Whether the caller may answer, message and queue on the task's current live session (in person). */
export const canInteractLive = (task: LiveScoped, teams: boolean): boolean => !teams || task.liveAccess?.interact === true;

/** Whether the caller may read one recorded attempt's session (`readable`, per attempt on Teams). */
export const canReadAttempt = (attempt: { readable?: boolean | undefined } | undefined, teams: boolean): boolean =>
  !teams || attempt?.readable === true;

/** Where a resolved session reference opens: its session when the caller may read it, else its task (Teams). */
export function sessionRefPath(resolved: { taskId: number; attempt?: number | undefined; readable?: boolean | undefined }, teams: boolean): string {
  return canReadAttempt(resolved, teams) ? taskSessionPath(resolved.taskId, resolved.attempt) : taskPath(resolved.taskId);
}

/**
 * The words a denied viewer reads in place of a live session: generic, naming nobody and no session. Progress and the
 * published result stay on Task.
 */
export const PRIVATE_SESSION_TEXT = "This live session is private to whoever started the run.";
export const PRIVATE_SESSION_HINT = "Its progress and any published result are on the Task tab.";
/** A needs-input run the caller can't answer. */
export const WAITING_ELSEWHERE = "Waiting on whoever started the run.";

interface Previewed extends LiveScoped {
  state: TaskState;
  lastWordPreview: string | null;
  result?: PublishedResult | undefined;
}

/**
 * A task row's reply preview: the raw reply for a reader of the session (on Teams only their own run), else the shared
 * published summary, else nothing.
 */
export function rowPreview(task: Previewed, teams: boolean): string | null {
  if (canReadLive(task, teams) && task.lastWordPreview !== null) return task.lastWordPreview;
  const summary = task.result?.summary;
  return summary === undefined || summary === "" ? null : summary;
}

/**
 * A done report's summary prefill: the reply (else its preview) for a reader of the session; on Teams for anyone else
 * the shared published summary, else nothing.
 */
export function reportPrefill(task: Previewed, reply: string | undefined, teams: boolean): string | undefined {
  if (canReadLive(task, teams)) return reply ?? task.lastWordPreview ?? undefined;
  return task.result?.summary;
}

// Agent-run tasks (ADR 0016): an agent (or the user) claims work, runs it anywhere and reports back; Stage
// launches and watches no session for it. Copy, meta lines and the "finished elsewhere" report body.
import type { AgentRun, AgentRunActor, ReportTaskRequest, Task, TaskState } from "../api/types.ts";
import { relativeTime } from "./format.ts";
import { taskUrl, treeUrl, type StageLink } from "./refs.ts";

/** Claimed and not reported or released yet: Stage launches, watches and stops nothing for it. */
export const isAgentRun = (t: Pick<Task, "agentRun">) => t.agentRun?.active === true;

/** The claimant as rows read it: "agent", or "you" for the user. */
export const actorLabel = (actor: AgentRunActor) => (actor === "user" ? "you" : "agent");

/** "agent · Fix login": who runs it and from which session. */
export function agentRunWho(run: Pick<AgentRun, "actor" | "sessionTitle">): string {
  return `${actorLabel(run.actor)} · ${run.sessionTitle ?? "no session"}`;
}

/** "reported 12m ago", or "stale · reported 3h ago" once the claim went quiet past its stale time. */
export function agentRunReported(run: Pick<AgentRun, "active" | "reportedAt" | "staleAt">, now: number = Date.now()): string {
  const reported = `reported ${relativeTime(run.reportedAt, now)}`;
  return isStaleClaim(run, now) ? `stale · ${reported}` : reported;
}

/** "agent · Fix login · reported 12m ago": who runs it, from which session, and when it last reported. */
export function agentRunMeta(run: Pick<AgentRun, "actor" | "sessionTitle" | "active" | "reportedAt" | "staleAt">, now: number = Date.now()): string {
  return `${agentRunWho(run)} · ${agentRunReported(run, now)}`;
}

/**
 * An open claim with no note or report since `staleAt` (STAGE_CLAIM_STALE_AFTER, default 2h). Read live against `now`
 * so a row turns stale without a refetch. Stage never releases it: a person or agent decides.
 */
export function isStaleClaim(run: Pick<AgentRun, "active" | "staleAt"> | null, now: number = Date.now()): boolean {
  return run !== null && run.active && run.staleAt !== null && now >= Date.parse(run.staleAt);
}

/** Release's tooltip: what it does, and for a stale claim why it may be time. */
export function releaseTitle(t: Pick<Task, "agentRun">, now: number = Date.now()): string {
  return isStaleClaim(t.agentRun, now)
    ? "No note or report for a while: Stage never releases a claim on its own. Release ends the claim and returns it to backlog"
    : "Hand it back: ends the claim and returns it to backlog";
}

/** An Open in {harness} for the task's session: not while an agent run took that session over (Stage left it). */
export const sessionUnfollowed = (t: Pick<Task, "agentRun">) => t.agentRun?.active === true && t.agentRun.tookOver;

/** A reported pull request as a link target: only http(s), else shown as text. */
export const httpUrl = (value: string | undefined): string | null => (value !== undefined && /^https?:\/\//i.test(value) ? value : null);

/** What "Copy for agent" puts on the clipboard for a task: its link and the claim, work, report loop. */
export const taskPickupText = (link: StageLink, id: number) =>
  `Pick up Stage task #${id} (${taskUrl(link, id)}): claim it, do the work, then report done with a summary.`;

/** What "Copy for agent" puts on the clipboard for a tree. */
export const treePickupText = (link: StageLink, id: number) =>
  `Pick up Stage tree #${id} (${treeUrl(link, id)}): set it to run by agent, then claim ready tasks in dependency order and report each one when done.`;

/** States a report may take over without an open claim: a session that never reported back, or one that ended. */
const TAKEOVER: readonly TaskState[] = ["running", "needs_input", "failed", "interrupted", "cancelled"];

type FinishTask = Pick<Task, "agentRun" | "acceptanceId" | "state" | "treeStatus">;

/**
 * "Finished elsewhere" is offered: open work that is agent-run, or whose session is stuck or ended. Never for a
 * member of a closed tree (the server refuses those takeovers).
 */
export function canFinishElsewhere(t: FinishTask): boolean {
  if (t.acceptanceId !== null) return false;
  if (isAgentRun(t)) return true;
  return TAKEOVER.includes(t.state) && (t.treeStatus === null || t.treeStatus === "open");
}

/** The form's fields. A blank PR link is omitted. */
export interface FinishedElsewhere {
  summary: string;
  prUrl: string;
  complete: boolean;
}

/** Correlation key, not a credential: plain JS works in every host. */
function reportKey(taskId: number, now: number): string {
  const random = Math.floor(Math.random() * 0x100000000).toString(16).padStart(8, "0");
  return `finished-${taskId}-${now.toString(36)}-${random}`;
}

/**
 * The report body for work finished elsewhere. Keeps the previous request (and its id) while the content is
 * unchanged, so a retry after an ambiguous failure replays instead of reporting twice.
 */
export function finishedElsewhereRequest(
  taskId: number,
  fields: FinishedElsewhere,
  previous: ReportTaskRequest | null = null,
  now: number = Date.now(),
): ReportTaskRequest {
  const summary = fields.summary.trim();
  const prUrl = fields.prUrl.trim();
  const body: Omit<ReportTaskRequest, "requestId"> = { state: "done", summary, ...(prUrl === "" ? {} : { prUrl }), complete: fields.complete };
  if (previous !== null && previous.summary === body.summary && previous.prUrl === body.prUrl && previous.complete === body.complete) return previous;
  return { ...body, requestId: reportKey(taskId, now) };
}

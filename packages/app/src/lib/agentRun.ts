// Agent-run tasks (ADR 0016): an agent (or the user) claims work, runs it anywhere and reports back; Stage
// launches and watches no session for it. Copy, meta lines and the "finished elsewhere" report body.
import type { AgentRun, AgentRunActor, ClaimSession, ReportTaskRequest, Reporter, Task, TaskState } from "../api/types.ts";
import { relativeTime } from "./format.ts";
import { taskUrl, treeUrl, type StageLink } from "./refs.ts";
import { isPaused } from "./tasks.ts";

/** Claimed and not reported or released yet: Stage launches, watches and stops nothing for it. */
export const isAgentRun = (t: Pick<Task, "agentRun">) => t.agentRun?.active === true;

/** Its current attempt is an agent's, open or ended by a report: the Session tab is the Agent view. */
export const agentRunView = (t: Pick<Task, "agentRun">) => t.agentRun !== null;

/** The claimant as rows read it: "agent", or "you" for the user. */
export const actorLabel = (actor: AgentRunActor) => (actor === "user" ? "you" : "agent");

/**
 * Who a claimant or listed session is, as lines show it: its harness, a name (the reporter's label, else the session
 * title) and the link to its session when the reporter's url is http(s). A link with no name reads "session"; a
 * non-http(s) url with no name shows as text. `name` is null when nothing names it.
 */
export interface Who {
  harness: string | null;
  name: string | null;
  href: string | null;
}

export function whoOf(reporter: Reporter | null, sessionTitle: string | null): Who {
  const href = httpUrl(reporter?.url);
  const name = reporter?.label ?? sessionTitle ?? (href !== null ? "session" : (reporter?.url ?? null));
  return { harness: reporter?.harness ?? null, name, href };
}

/** The claim line's leading items: actor, harness, name and "+N sessions". */
export interface AgentRunParts extends Who {
  actor: string;
  /** "+2 sessions" when other sessions are listed, else null. */
  more: string | null;
}

/**
 * The claim line's parts. "no session" stands in for the name only when the claimant named no session, no session
 * title and no reporter.
 */
export function agentRunParts(run: Pick<AgentRun, "actor" | "session" | "sessionTitle" | "reporter" | "sessions">): AgentRunParts {
  const who = whoOf(run.reporter, run.sessionTitle);
  const name = who.name ?? (run.session !== null ? "session" : who.harness === null ? "no session" : null);
  const n = run.sessions.length;
  return { ...who, name, actor: actorLabel(run.actor), more: n === 0 ? null : `+${n} ${n === 1 ? "session" : "sessions"}` };
}

/** "agent · Claude Desktop · Fix login · +2 sessions": who runs it, where, and who else works it. */
export function agentRunWho(run: Pick<AgentRun, "actor" | "session" | "sessionTitle" | "reporter" | "sessions">): string {
  const p = agentRunParts(run);
  return [p.actor, p.harness, p.name, p.more].filter((item) => item !== null).join(" · ");
}

/** "reported 12m ago", or "stale · reported 3h ago" once the claim went quiet past its stale time. */
export function agentRunReported(run: Pick<AgentRun, "active" | "reportedAt" | "staleAt">, now: number = Date.now()): string {
  const reported = `reported ${relativeTime(run.reportedAt, now)}`;
  return isStaleClaim(run, now) ? `stale · ${reported}` : reported;
}

/** "agent · Claude Desktop · Fix login · reported 12m ago": who runs it, from where, and when it last reported. */
export function agentRunMeta(
  run: Pick<AgentRun, "actor" | "session" | "sessionTitle" | "reporter" | "sessions" | "active" | "reportedAt" | "staleAt">,
  now: number = Date.now(),
): string {
  return `${agentRunWho(run)} · ${agentRunReported(run, now)}`;
}

/** One row of a claim's Sessions list. */
export interface ClaimSessionRow extends Who {
  key: string;
  verb: "claimed" | "attached";
  at: string;
  actor: string;
}

/**
 * The Sessions list of a claim: the claimant first ("claimed"), then the listed sessions oldest first ("attached").
 * Empty while no other session is listed: the claim line already says who the claimant is.
 */
export function claimSessionRows(run: Pick<AgentRun, "actor" | "claimedAt" | "session" | "sessionTitle" | "reporter" | "sessions">): ClaimSessionRow[] {
  if (run.sessions.length === 0) return [];
  const row = (key: string, verb: ClaimSessionRow["verb"], at: string, actor: AgentRunActor, s: Pick<ClaimSession, "session" | "sessionTitle" | "reporter">): ClaimSessionRow => {
    const who = whoOf(s.reporter, s.sessionTitle);
    return { key, verb, at, actor: actorLabel(actor), ...who, name: who.name ?? (s.session === null ? null : s.session.externalSessionId) };
  };
  return [
    row("claimant", "claimed", run.claimedAt, run.actor, run),
    ...run.sessions.map((s, i) => row(`attached-${i}`, "attached", s.attachedAt, s.actor, s)),
  ];
}

/** A reporter as evidence reads it: "Fix login (Claude Desktop)", linked when its url is http(s). */
export function reporterText(r: Reporter): { text: string; href: string | null } {
  const harness = r.harness === undefined || r.label === undefined ? r.harness : `(${r.harness})`;
  const text = [r.label, harness].filter((p) => p !== undefined).join(" ");
  return { text: text === "" ? (r.url ?? "") : text, href: httpUrl(r.url) };
}

/**
 * An open claim with no journal entry or report since `staleAt` (STAGE_CLAIM_STALE_AFTER, default 2h). Read live against `now`
 * so a row turns stale without a refetch. Stage never releases it: a person or agent decides.
 */
export function isStaleClaim(run: Pick<AgentRun, "active" | "staleAt"> | null, now: number = Date.now()): boolean {
  return run !== null && run.active && run.staleAt !== null && now >= Date.parse(run.staleAt);
}

/** Release's tooltip: what it does, and for a stale claim why it may be time. */
export function releaseTitle(t: Pick<Task, "agentRun">, now: number = Date.now()): string {
  return isStaleClaim(t.agentRun, now)
    ? "No journal entry or report for a while: Stage never releases a claim on its own. Release ends the claim and returns it to backlog"
    : "Hand it back: ends the claim and returns it to backlog";
}

/** An Open in {harness} for the task's session: not while an agent run took that session over (Stage left it). */
export const sessionUnfollowed = (t: Pick<Task, "agentRun">) => t.agentRun?.active === true && t.agentRun.tookOver;

/** A reported pull request as a link target: only http(s), else shown as text. */
export const httpUrl = (value: string | undefined): string | null => (value !== undefined && /^https?:\/\//i.test(value) ? value : null);

/** Copy for agent's prompt for a task: its link and the claim, work, report loop. */
export const taskPickupText = (link: StageLink, id: number) =>
  `Pick up Stage task #${id} (${taskUrl(link, id)}): claim it, do the work, then report done with a summary.`;

/**
 * Copy for agent's prompt for a tree run by agent: coordinate (a session per ready task) where the harness can start
 * sessions, else work the tasks in order. The Stage skill's Run a tree section carries the rest.
 */
export const treePickupText = (link: StageLink, id: number) =>
  `Run Stage tree #${id} (${treeUrl(link, id)}) with the Stage skill: coordinate it, one new session per ready task, if your harness can start sessions; otherwise work its tasks yourself in order.`;

/** States an agent can take a task from: not run yet, or a run that ended without a result. */
const HANDABLE: readonly TaskState[] = ["backlog", "failed", "interrupted", "cancelled"];

type HandTask = Pick<Task, "state" | "acceptanceId" | "closedAt" | "archivedAt" | "treeStatus" | "agentRun" | "pause">;

/**
 * Copy for agent is offered: open work an agent could claim (not run yet, or ended without a result), not archived,
 * not in a closed tree, not paused (Resume continues it), and not already agent-run. A blocked member is offered too: its brief says what it waits on.
 */
export const canHandToAgent = (t: HandTask) =>
  t.acceptanceId === null && t.closedAt === null && t.archivedAt === null && (t.treeStatus === null || t.treeStatus === "open") && !isAgentRun(t) && !isPaused(t) && HANDABLE.includes(t.state);

/**
 * The Agent view's opening line: Stage follows no session for the task, and either the agent is on it or how its run
 * ended (the report, by whom, when). Null without an agent run.
 */
export function agentRunSummary(t: Pick<Task, "agentRun" | "state">, now: number = Date.now()): string | null {
  const run = t.agentRun;
  if (run === null) return null;
  if (run.active) return "Stage launches and watches no session for this task: the agent works wherever it runs and reports here.";
  const outcome = t.state === "failed" ? "failed" : "done";
  const when = run.endedAt === null ? "" : ` ${relativeTime(run.endedAt, now)}`;
  return `Reported ${outcome} by ${actorLabel(run.actor)}${when}. Stage followed no session for this run.`;
}

/** The preview line under an agent-run row: its latest note since the claim, null for other tasks. */
export const agentNotePreview = (t: Pick<Task, "agentRun">): string | null => t.agentRun?.lastNote?.preview ?? null;

/** States a report may take over without an open claim: a session that never reported back, or one that ended. */
const TAKEOVER: readonly TaskState[] = ["running", "needs_input", "failed", "interrupted", "cancelled"];

type FinishTask = Pick<Task, "agentRun" | "acceptanceId" | "closedAt" | "state" | "treeStatus">;

/**
 * The State picker offers Completed "finished elsewhere": open work that is agent-run, or whose session is stuck or
 * ended. Never for a member of a closed tree (the server refuses those takeovers).
 */
export function canFinishElsewhere(t: FinishTask): boolean {
  if (t.acceptanceId !== null || t.closedAt !== null) return false;
  if (isAgentRun(t)) return true;
  return TAKEOVER.includes(t.state) && (t.treeStatus === null || t.treeStatus === "open");
}

/** The form's fields. A blank PR link or commit is omitted. */
export interface FinishedElsewhere {
  summary: string;
  prUrl: string;
  commit: string;
}

/** Correlation key, not a credential: plain JS works in every host. */
function reportKey(taskId: number, now: number): string {
  const random = Math.floor(Math.random() * 0x100000000).toString(16).padStart(8, "0");
  return `finished-${taskId}-${now.toString(36)}-${random}`;
}

/**
 * The report body for work finished elsewhere: a person's done report that completes the task (it is the review).
 * Keeps the previous request (and its id) while the content is unchanged, so a retry after an ambiguous failure
 * replays instead of reporting twice.
 */
export function finishedElsewhereRequest(
  taskId: number,
  fields: FinishedElsewhere,
  previous: ReportTaskRequest | null = null,
  now: number = Date.now(),
): ReportTaskRequest {
  const summary = fields.summary.trim();
  const prUrl = fields.prUrl.trim();
  const commit = fields.commit.trim();
  const body: Omit<ReportTaskRequest, "requestId"> = { state: "done", summary, ...(prUrl === "" ? {} : { prUrl }), ...(commit === "" ? {} : { commit }), complete: true };
  if (previous !== null && previous.summary === body.summary && previous.prUrl === body.prUrl && previous.commit === body.commit && previous.complete === true) return previous;
  return { ...body, requestId: reportKey(taskId, now) };
}

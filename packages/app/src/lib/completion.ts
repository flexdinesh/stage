import type { CompletionPreview, HarnessDescriptor, Provenance, Task } from "../api/types.ts";
import { canFinishElsewhere } from "./agentRun.ts";
import { relativeTime } from "./format.ts";
import { closeBlock, isPaused, openStatus, pausedLine, pausePending, waitTarget, type StatusChip } from "./tasks.ts";

type Dependent = CompletionPreview["dependents"][number];

/** Dependents completing the task would start: unclaimed ones run by Stage, while the task's tree (if any) is open. */
export function autoStarts(preview: Pick<CompletionPreview, "dependents">, task: Pick<Task, "treeStatus">): Dependent[] {
  if (task.treeStatus !== null && task.treeStatus !== "open") return [];
  return preview.dependents.filter((d) => !d.claimed && d.runBy === "stage");
}

/** "Starts #12, #13" (ids deduplicated, first-seen order); "" when nothing starts. */
export function startsText(dependents: readonly Pick<Dependent, "taskId">[]): string {
  const ids = [...new Set(dependents.map((d) => d.taskId))];
  return ids.length === 0 ? "" : `Starts ${ids.map((id) => `#${id}`).join(", ")}`;
}

/** The task's harness closure that produced an inferred completion's provenance. */
const closureFor = (provenance: Provenance | null, harness: Pick<HarnessDescriptor, "closures"> | undefined) =>
  harness?.closures.find((c) => c.provenance === provenance);

/**
 * Accepted result line: who completed it and what stays fixed. `harness` is the task's harness descriptor (copy);
 * `reportedBy` ("agent", "you") marks a result accepted from an agent-run report (ADR 0016).
 */
export function provenanceText(provenance: Provenance, harness?: Pick<HarnessDescriptor, "closures">, reportedBy?: string): string {
  if (reportedBy !== undefined) return `Completed from a report by ${reportedBy}. This result stays unchanged when execution continues.`;
  switch (provenance) {
    case "historical_settlement":
      return "Migrated from historical T3 settlement. Evidence reflects the local cache at migration.";
    case "user":
      return "Completed in Stage. This result stays unchanged when execution continues.";
    default:
      return closureFor(provenance, harness)?.completed ?? "Completed automatically when its harness closed the session. This result stays unchanged when execution continues.";
  }
}

/** How an inferred completion happened, after "completed 3h ago" from the harness descriptor. */
export function autoCompletedMeta(provenance: Provenance | null, harness?: Pick<HarnessDescriptor, "closures">): string | null {
  if (provenance === null || provenance === "user" || provenance === "historical_settlement") return null;
  return closureFor(provenance, harness)?.via ?? "via harness";
}

type StateTask = Pick<
  Task,
  "state" | "readiness" | "acceptanceId" | "sessionActivity" | "needs" | "completedAt" | "finishedAt" | "completionProvenance" | "agentRun" | "closedAt" | "closedNeeds"
> &
  Partial<Pick<Task, "runDiscardedAt" | "launchAttempt" | "pause">>;

/**
 * A manual state change the State picker offers after the current state: Completed for open work (accept it, or
 * report it finished elsewhere: a person's done report, and Stage stops following its session), Closed (a decision
 * not to do it, ADR 0031), and backlog for work that ran (discard the run, ADR 0029); for completed or closed work,
 * back to the status it would show without the outcome ("to review", "backlog"...).
 */
export type StateMove =
  | { kind: "complete"; to: "completed"; detail: string; disabled: boolean }
  | { kind: "report"; to: "completed"; detail: string; disabled: false }
  | { kind: "close"; to: "closed"; detail: string; disabled: boolean }
  | { kind: "discard"; to: "backlog"; detail: string; disabled: false }
  | { kind: "uncomplete"; to: StatusChip; detail: string; disabled: false }
  | { kind: "reopen"; to: StatusChip; detail: string; disabled: false };

type MoveTask = Pick<Task, "state" | "acceptanceId" | "closedAt" | "treeId" | "treeStatus" | "agentRun" | "pause">;

/** States whose run a person may discard (the server's discardFrom): not backlog, launching or completed work. */
const DISCARD_FROM: readonly Task["state"][] = ["done", "failed", "interrupted", "cancelled", "running", "needs_input"];

/** The run can be discarded: it ran (or is running), is not completed, and no agent holds a claim on it (Release that). */
export const canDiscardRun = (t: Pick<Task, "state" | "acceptanceId" | "agentRun">): boolean =>
  t.acceptanceId === null && t.agentRun?.active !== true && DISCARD_FROM.includes(t.state);

/**
 * The task's State moves, in picker order. Work that is agent-run, running or waiting completes only by a report
 * (finished elsewhere) and closes only once stopped; a run that ended offers both accepting it and reporting it.
 */
export function stateMoves(t: MoveTask): StateMove[] {
  if (t.closedAt !== null) return [{ kind: "reopen", to: openStatus(t), detail: "clears the close", disabled: false }];
  if (t.acceptanceId !== null) return [{ kind: "uncomplete", to: openStatus(t), detail: "clears acceptance", disabled: false }];
  const report: StateMove[] = canFinishElsewhere(t) ? [{ kind: "report", to: "completed", detail: "finished elsewhere", disabled: false }] : [];
  const discard: StateMove[] = canDiscardRun(t)
    ? [{ kind: "discard", to: "backlog", detail: isActiveState(t.state) ? "stop and discard this run" : "discard this run", disabled: false }]
    : [];
  const claimed = t.agentRun?.active === true;
  const blocked = claimed || closeBlock(t) !== null;
  const close: StateMove[] = [{ kind: "close", to: "closed", detail: claimed ? "release it first" : blocked ? "pause it first" : "will not be done", disabled: blocked }];
  if (t.agentRun?.active === true || isActiveState(t.state)) {
    const stopFirst: StateMove = { kind: "complete", to: "completed", detail: "pause it first", disabled: true };
    return [...(report.length > 0 ? report : [stopFirst]), ...close, ...discard];
  }
  const detail =
    t.state === "backlog" ? "accept without a run" : t.state === "done" && !isPaused(t) ? "review, then accept" : "accept as it ended";
  return [{ kind: "complete", to: "completed", detail, disabled: false }, ...report, ...close, ...discard];
}

const isActiveState = (s: Task["state"]) => s === "launching" || s === "running" || s === "needs_input";
/** A run that ended without finishing. */
const isEndedState = (s: Task["state"]) => s === "failed" || s === "interrupted" || s === "cancelled";

/** One line under the State picker: what the current state means. `harness` is the task's descriptor (closure copy). */
export function stateSummary(t: StateTask, now: number = Date.now(), harness?: Pick<HarnessDescriptor, "closures">): string {
  // Who closed it and why is the provenance line under this one.
  if (t.closedAt !== null) return `Closed ${relativeTime(t.closedAt, now)}. It accepts no changes; its journal is kept. Reopen it to change course.`;
  if (t.acceptanceId !== null) {
    const via = autoCompletedMeta(t.completionProvenance, harness);
    const accepted = t.completedAt === null ? "Accepted" : `Accepted ${relativeTime(t.completedAt, now)}`;
    // The session went on after completion (a follow-up turn); an active state is legacy data from before completion was terminal.
    const moved =
      t.sessionActivity !== null || isActiveState(t.state)
        ? " The session continued after completion. This result stays until a new done report replaces it, or you reopen."
        : isEndedState(t.state)
          ? ` Run ended ${t.state}.`
          : "";
    return `${accepted}${via === null ? "" : ` ${via}`}.${moved}`;
  }
  if (t.agentRun?.active === true) return "Agent-run. Stage watches no session; it waits for a report.";
  if (isPaused(t)) return `${pausedLine(t.pause?.pausedAt, t.pause?.by, now) ?? "Paused"}.`;
  const pause = pausePending(t);
  switch (t.state) {
    case "backlog":
      if (t.closedNeeds.length > 0) return `Blocked: ${t.closedNeeds.map((id) => `#${id}`).join(", ")} ${t.closedNeeds.length === 1 ? "is" : "are"} closed and never ${t.closedNeeds.length === 1 ? "releases" : "release"} this task. Remove the need or close it.`;
      if (t.readiness === "blocked") return `Waiting on ${waitTarget(t)}.`;
      if ((t.runDiscardedAt ?? null) !== null) {
        const next = t.launchAttempt === undefined ? "Start" : `Start, which runs attempt ${t.launchAttempt + 1}`;
        return `Run discarded ${relativeTime(t.runDiscardedAt ?? null, now)}. Held until you press ${next}.`;
      }
      if (t.readiness === "ready" && t.needs.length > 0) return "Needs met. Not run yet.";
      return "Not run yet.";
    case "launching":
      return "Launch not confirmed yet.";
    case "running":
      if (pause !== null) return pause === "turn" ? "Running. Pauses after this turn." : "Running. Interrupting it to pause.";
      return "Running. Completing it now stops Stage following the session.";
    case "needs_input":
      if (pause === "turn") return "Waiting for your input in the harness. Pauses once the turn you answer ends.";
      return "Waiting for your input in the harness.";
    case "done":
      return t.finishedAt === null ? "Run finished." : `Run finished ${relativeTime(t.finishedAt, now)}.`;
    case "failed":
    case "interrupted":
    case "cancelled":
      return `Run ${t.state}.`;
  }
}

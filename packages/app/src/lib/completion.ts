import type { CompletionPreview, HarnessDescriptor, Provenance, Task } from "../api/types.ts";
import { canFinishElsewhere } from "./agentRun.ts";
import { relativeTime } from "./format.ts";
import { openStatus, waitTarget, type StatusChip } from "./tasks.ts";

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

type StateTask = Pick<Task, "state" | "readiness" | "acceptanceId" | "sessionActivity" | "needs" | "completedAt" | "finishedAt" | "completionProvenance" | "agentRun"> &
  Partial<Pick<Task, "runDiscardedAt" | "launchAttempt">>;

/**
 * A manual state change the State picker offers after the current state: Completed for open work (accept it, or
 * report it finished elsewhere: a person's done report, and Stage stops following its session), and backlog for work
 * that ran (discard the run, ADR 0029); for completed work, back to the status it would show without acceptance
 * ("to review", "ready"...).
 */
export type StateMove =
  | { kind: "complete"; to: "completed"; detail: string; disabled: boolean }
  | { kind: "report"; to: "completed"; detail: string; disabled: false }
  | { kind: "discard"; to: "backlog"; detail: string; disabled: false }
  | { kind: "uncomplete"; to: StatusChip; detail: string; disabled: false };

type MoveTask = Pick<Task, "state" | "readiness" | "acceptanceId" | "treeId" | "treeStatus" | "needs" | "runBy" | "agentRun" | "archivedAt"> &
  Partial<Pick<Task, "runDiscardedAt">>;

/** States whose run a person may discard (the server's discardFrom): not backlog, launching or completed work. */
const DISCARD_FROM: readonly Task["state"][] = ["done", "failed", "interrupted", "cancelled", "running", "needs_input"];

/** The run can be discarded: it ran (or is running), is not completed, and no agent holds a claim on it (Release that). */
export const canDiscardRun = (t: Pick<Task, "state" | "acceptanceId" | "agentRun">): boolean =>
  t.acceptanceId === null && t.agentRun?.active !== true && DISCARD_FROM.includes(t.state);

/**
 * The task's State moves, in picker order. Work that is agent-run, running or waiting completes only by a report
 * (finished elsewhere); a run that ended offers both accepting it and reporting it. `accepted` holds the tree members
 * with current acceptance (the server clears a completed task's readiness).
 */
export function stateMoves(t: MoveTask, accepted: ReadonlySet<number>): StateMove[] {
  if (t.acceptanceId !== null) {
    const to = openStatus({ state: t.state, readiness: readinessWithout(t, accepted) });
    return [{ kind: "uncomplete", to, detail: "clears acceptance", disabled: false }];
  }
  const report: StateMove[] = canFinishElsewhere(t) ? [{ kind: "report", to: "completed", detail: "finished elsewhere", disabled: false }] : [];
  const discard: StateMove[] = canDiscardRun(t)
    ? [{ kind: "discard", to: "backlog", detail: isActiveState(t.state) ? "stop and discard this run" : "discard this run", disabled: false }]
    : [];
  if (t.agentRun?.active === true || isActiveState(t.state)) {
    const stopFirst: StateMove = { kind: "complete", to: "completed", detail: "stop execution first", disabled: true };
    return [...(report.length > 0 ? report : [stopFirst]), ...discard];
  }
  const detail =
    t.state === "backlog" ? "accept without a run" : t.state === "done" ? "review, then accept" : "accept as it ended";
  return [{ kind: "complete", to: "completed", detail, disabled: false }, ...report, ...discard];
}

/** Readiness once acceptance clears, as the server computes it (`readinessSQL`). */
function readinessWithout(t: MoveTask, accepted: ReadonlySet<number>): Task["readiness"] {
  if (t.state !== "backlog") return null;
  const held = (t.runDiscardedAt ?? null) !== null;
  // A standalone task run by agent reads ready: agents pull it (ADR 0025). A discarded run holds it (ADR 0029).
  if (t.treeId === null) return t.runBy === "agent" && t.archivedAt === null && !held ? "ready" : null;
  if (t.treeStatus !== null && t.treeStatus !== "open") return null;
  if (t.needs.some((id) => !accepted.has(id))) return "blocked";
  if (held) return null;
  return t.runBy === "agent" || t.needs.length === 0 ? "ready" : null;
}

const isActiveState = (s: Task["state"]) => s === "launching" || s === "running" || s === "needs_input";
/** A run that ended without finishing. */
const isEndedState = (s: Task["state"]) => s === "failed" || s === "interrupted" || s === "cancelled";

/** One line under the State picker: what the current state means. `harness` is the task's descriptor (closure copy). */
export function stateSummary(t: StateTask, now: number = Date.now(), harness?: Pick<HarnessDescriptor, "closures">): string {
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
  switch (t.state) {
    case "backlog":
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
      return "Running. Completing it now stops Stage following the session.";
    case "needs_input":
      return "Waiting for your input in the harness.";
    case "done":
      return t.finishedAt === null ? "Run finished." : `Run finished ${relativeTime(t.finishedAt, now)}.`;
    case "failed":
    case "interrupted":
    case "cancelled":
      return `Run ${t.state}.`;
  }
}

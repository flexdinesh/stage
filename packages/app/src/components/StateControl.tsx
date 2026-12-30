import { useState, type ReactNode } from "react";
import { useHarnesses } from "../api/queries.ts";
import type { Task } from "../api/types.ts";
import { stateMoves, stateSummary, type StateMove } from "../lib/completion.ts";
import { isHalted, isLive, outcomeProvenance, statusChip } from "../lib/tasks.ts";
import { AgentRunLine, ReportDoneDrawer } from "./AgentRun.tsx";
import { CloseTaskDrawer, ReopenClosedDrawer } from "./CloseTask.tsx";
import { CompletionDrawer } from "./Completion.tsx";
import { DiscardRunDrawer } from "./DiscardRun.tsx";
import { OutcomeProvenance, statusChipView } from "./StateBadge.tsx";
import { Combobox, Marker, Muted } from "./ui.tsx";
import { useActiveTeam } from "./access/SessionContext.ts";
import { reportPrefill } from "../lib/liveAccess.ts";

/**
 * The State picker: the task's current status and the manual changes it allows (Completed, accepted or reported
 * finished elsewhere; Closed; back from either; backlog, discarding the run), each with its consequence on the same line. Picking a change opens its confirm
 * drawer; the picker always shows the current state. `action` holds buttons that act (Start, Retry, Open in T3), never
 * a state change. `reply` prefills a report's summary (else the task's last word); on Teams only for a reader of the
 * session, anyone else gets the published summary or nothing (#908). `small` for dense panels.
 */
export function StateControl({ task, action, reply, small = false }: { task: Task; action?: ReactNode; reply?: string | undefined; small?: boolean }) {
  const [confirming, setConfirming] = useState<StateMove | null>(null);
  const { descriptor } = useHarnesses();
  const chip = statusChip(task);
  const current = statusChipView(chip);
  const moves = stateMoves(task);
  const close = () => setConfirming(null);
  const teams = useActiveTeam() !== null;
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <Combobox
        small={small}
        aria-label="Task state"
        listLabel="Task states"
        value="current"
        onChange={(value) => setConfirming(moves.find((move) => move.kind === value) ?? null)}
        className="w-full font-mono"
        leading={<Marker tone={current.tone} live={isLive(chip)} halted={isHalted(chip)} />}
        options={[
          { value: "current", label: current.label },
          ...moves.map((move) => ({ value: move.kind, label: statusChipView(move.to).label, tag: move.detail, disabled: move.disabled })),
        ]}
      />
      <Muted>{stateSummary(task, undefined, descriptor(task.harness))}</Muted>
      <OutcomeProvenance line={outcomeProvenance(task)} />
      <AgentRunLine task={task} />
      {action}
      {confirming === null ? null : confirming.kind === "report" ? (
        <ReportDoneDrawer task={task} reply={reportPrefill(task, reply, teams) ?? null} onClose={close} />
      ) : confirming.kind === "discard" ? (
        <DiscardRunDrawer task={task} onClose={close} />
      ) : confirming.kind === "close" ? (
        <CloseTaskDrawer task={task} onClose={close} />
      ) : confirming.kind === "reopen" ? (
        <ReopenClosedDrawer task={task} to={confirming.to} onClose={close} />
      ) : (
        <CompletionDrawer task={task} reopen={confirming.kind === "uncomplete"} to={confirming.to} onClose={close} />
      )}
    </div>
  );
}

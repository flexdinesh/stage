import { useState, type ReactNode } from "react";
import { useHarnesses } from "../api/queries.ts";
import type { Task, TreeDetail } from "../api/types.ts";
import { stateMoves, stateSummary, type StateMove } from "../lib/completion.ts";
import { statusChips } from "../lib/tasks.ts";
import { AgentRunLine, ReportDoneDrawer } from "./AgentRun.tsx";
import { CompletionDrawer } from "./Completion.tsx";
import { DiscardRunDrawer } from "./DiscardRun.tsx";
import { useReadyBlocked } from "./LaunchGate.tsx";
import { statusChipView } from "./StateBadge.tsx";
import { Combobox, Marker, Muted } from "./ui.tsx";

/**
 * The State picker: the task's current status and the manual changes it allows (Completed, accepted or reported
 * finished elsewhere, or back from it; backlog, discarding the run), each with its consequence on the same line. Picking a change opens its confirm
 * drawer; the picker always shows the current state. `action` holds buttons that act (Start, Retry, Open in T3), never
 * a state change. `reply` prefills a report's summary (else the task's last word). `small` for dense panels.
 */
export function StateControl({ task, tree, action, reply, small = false }: { task: Task; tree: TreeDetail | null; action?: ReactNode; reply?: string | undefined; small?: boolean }) {
  const [confirming, setConfirming] = useState<StateMove | null>(null);
  const { descriptor } = useHarnesses();
  const blocked = useReadyBlocked(task);
  const current = statusChipView(statusChips(task, { blocked })[0] ?? task.state);
  const moves = stateMoves(task, new Set((tree?.tasks ?? []).flatMap((t) => (t.acceptanceId === null ? [] : [t.id]))));
  const close = () => setConfirming(null);
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <Combobox
        small={small}
        aria-label="Task state"
        listLabel="Task states"
        value="current"
        onChange={(value) => setConfirming(moves.find((move) => move.kind === value) ?? null)}
        className="w-full font-mono"
        leading={<Marker tone={current.tone} />}
        options={[
          { value: "current", label: current.label },
          ...moves.map((move) => ({ value: move.kind, label: statusChipView(move.to).label, tag: move.detail, disabled: move.disabled })),
        ]}
      />
      <Muted>{stateSummary(task, undefined, descriptor(task.harness))}</Muted>
      <AgentRunLine task={task} />
      {action}
      {confirming === null ? null : confirming.kind === "report" ? (
        <ReportDoneDrawer task={task} reply={reply ?? task.lastWordPreview} onClose={close} />
      ) : confirming.kind === "discard" ? (
        <DiscardRunDrawer task={task} onClose={close} />
      ) : (
        <CompletionDrawer task={task} reopen={confirming.kind === "uncomplete"} to={confirming.to} onClose={close} />
      )}
    </div>
  );
}

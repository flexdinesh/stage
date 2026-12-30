// Pause and resume (ADR 0042), Stage's own controls on tasks and trees: a task pauses after the agent's turn or now, a
// tree starts nothing new and may pause its running tasks too. The harness's session view has none of them.
import { useMutation } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { useHarnesses, useInvalidateWork, useMachines } from "../api/queries.ts";
import type { PauseWhen, Task, Tree, TreeDetail, TreeMembersResponse } from "../api/types.ts";
import { stopWaits } from "../lib/launch.ts";
import { stopNotice } from "../lib/runs.ts";
import { canPause, canResume, isPaused, pausePending } from "../lib/tasks.ts";
import { canPauseTree, treePauseText, treePaused } from "../lib/trees.ts";
import { useApi } from "../platform/context.tsx";
import { BlockedReason, useOperationGate } from "./LaunchGate.tsx";
import { IconChevronDown, IconPause, IconPlay } from "./icons.tsx";
import { Alert, Button, Drawer, ErrorText, InlineError, Menu, MenuItem, PhoneActionBar, cx, errorText, rowButtonClass, rowTipClass, useMenu } from "./ui.tsx";

interface PauseChoice {
  label: string;
  note: string;
  /** Why it is off now. */
  reason?: string | null;
  onPick: () => void;
}

/** Pause with its two ways: a menu on laptop, a sheet below 1024px. */
function PauseMenu({ choices, busy, align = "left" }: { choices: readonly PauseChoice[]; busy: boolean; align?: "left" | "right" }) {
  const menu = useMenu();
  const [sheet, setSheet] = useState(false);
  const face = <><IconPause size={14} />Pause<IconChevronDown size={14} /></>;
  return (
    <>
      <Button busy={busy} className="max-lg:hidden" aria-haspopup="menu" {...menu.triggerProps}>{face}</Button>
      <Menu menu={menu} label="Pause" align={align} className="w-72">
        {choices.map((c) => <MenuItem key={c.label} note={c.note} reason={c.reason ?? null} onSelect={c.onPick}>{c.label}</MenuItem>)}
      </Menu>
      <Button busy={busy} className="lg:hidden" aria-haspopup="dialog" onClick={() => setSheet(true)}>{face}</Button>
      {sheet ? (
        <Drawer title="Pause" onClose={() => setSheet(false)}>
          <div className="-m-4 flex flex-col">
            {choices.map((c) => (
              <button
                key={c.label}
                type="button"
                disabled={c.reason != null}
                onClick={() => {
                  setSheet(false);
                  c.onPick();
                }}
                className={cx(rowButtonClass(), "min-h-14 flex-col items-start! justify-center gap-0! border-b border-line px-4 last:border-b-0")}
              >
                <span className="text-body font-medium">{c.label}</span>
                <span className="text-small text-muted">{c.reason ?? c.note}</span>
              </button>
            ))}
          </div>
        </Drawer>
      ) : null}
    </>
  );
}

/** Pausing and resuming one task. `block`: why it cannot be interrupted now; `waits`: its machine is offline, so Stage interrupts it once it is back. */
export function usePauseTask(task: Task) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const gate = useOperationGate();
  const { connection } = useHarnesses();
  const { machines } = useMachines();
  const machineId = task.connectionId === null ? undefined : connection(task.connectionId)?.machineId;
  const waits = stopWaits(machines.find((m) => m.id === machineId));
  const pausable = canPause(task);
  const block = pausable && !waits ? gate(task.connectionId, "stop") : null;
  const pause = useMutation({ mutationFn: (when: PauseWhen) => api.pauseTask(task.id, when), onSettled: invalidate });
  const resume = useMutation({ mutationFn: () => api.resumeTask(task.id), onSettled: invalidate });
  const begin = (when: PauseWhen) => {
    resume.reset();
    pause.mutate(when);
  };
  const end = () => {
    pause.reset();
    resume.mutate();
  };
  return { pausable, pending: pausePending(task), resumable: canResume(task), paused: isPaused(task), block, waits, pause, resume, begin, end };
}

type TaskPauseState = ReturnType<typeof usePauseTask>;

/** The task page's Pause: its two ways, then Pause now and Keep running once one is requested. */
export function TaskPauseButtons({ state }: { state: TaskPauseState }) {
  const { pausable, pending, resumable, block, pause, resume, begin, end } = state;
  const reason = block?.reason ?? null;
  if (resumable) {
    return <Button variant="primary" busy={resume.isPending} onClick={end}><IconPlay size={14} />Resume</Button>;
  }
  if (!pausable || pending === "now") return null;
  if (pending === "turn") {
    return (
      <>
        <BlockedReason reason={reason ?? undefined}>
          <Button busy={pause.isPending} disabled={reason !== null} onClick={() => begin("now")}>Pause now</Button>
        </BlockedReason>
        <Button variant="ghost" busy={resume.isPending} onClick={end}>Keep running</Button>
      </>
    );
  }
  return (
    <PauseMenu
      busy={pause.isPending}
      choices={[
        { label: "After this turn", note: "Lets the agent finish what it is doing", onPick: () => begin("turn") },
        { label: "Now", note: "Interrupts the agent mid-turn", reason, onPick: () => begin("now") },
      ]}
    />
  );
}

/** What the task's pause means now, under its actions, and why a pause or resume failed. */
export function TaskPauseNotice({ task, state }: { task: Task; state: TaskPauseState }) {
  const { pending, paused, waits, pause, resume } = state;
  const stop = pending === "now" ? stopNotice(pause.data?.stop) : null;
  const text = stop !== null && stop.tone === "bad" ? stop.text
    : pending === "now" ? (waits ? "Its machine is offline. Stage interrupts the agent once the machine is back." : "Interrupting the agent. The task pauses once its session stops.")
    : pending === "turn" ? (
      task.state === "needs_input"
        ? "The agent waits for your answer. The task pauses once the turn you answer ends."
        : "The agent finishes this turn, then waits for you. If it reports the task done first, the task completes as usual."
    )
    : !paused ? null
    : task.treePaused === true ? (
      task.pause?.withTree === true ? "Its tree is paused. Resuming the tree continues this session where it stopped." : "Its tree is paused. Resume the tree first, then this task."
    )
    : "Resume continues this session where it stopped. Restart begins a new one.";
  return (
    <>
      {text === null ? null : <Alert tone={stop?.tone === "bad" ? "bad" : "plain"}>{text}</Alert>}
      <ErrorText error={pause.error ?? resume.error} />
    </>
  );
}

/** Resume on a task's row; a failure prints under it. */
export function ResumeTaskButton({ task, small = false, className }: { task: Task; small?: boolean; className?: string | undefined }) {
  const { resume, end } = usePauseTask(task);
  return <ResumeButton label={`Resume #${task.id}`} small={small} busy={resume.isPending} error={errorText(resume.error)} onClick={end} className={className} />;
}

/** Resume on a tree's row. */
export function ResumeTreeButton({ tree, small = false, className }: { tree: Pick<Tree, "id" | "title">; small?: boolean; className?: string | undefined }) {
  const { resume } = usePauseTree(tree.id);
  return <ResumeButton label={`Resume ${tree.title}`} small={small} busy={resume.isPending} error={errorText(resume.error) ?? memberFailure(resume.data)} onClick={() => resume.mutate()} className={className} />;
}

const memberFailure = (result: TreeMembersResponse | undefined): string | null => {
  const [first] = result?.errors ?? [];
  return first === undefined ? null : `#${first.taskId}: ${first.error}`;
};

function ResumeButton({ label, small, busy, error, onClick, className }: { label: string; small: boolean; busy: boolean; error: string | null; onClick: () => void; className: string | undefined }) {
  const button = <Button small={small} busy={busy} aria-label={label} onClick={onClick} className={className}>Resume</Button>;
  if (error === null) return button;
  return (
    <span className="flex max-w-48 min-w-0 flex-col items-end gap-1">
      {button}
      <InlineError truncate className={cx(rowTipClass, "w-full")}>{error}</InlineError>
    </span>
  );
}

/** Pausing and resuming a tree. */
export function usePauseTree(id: number) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const pause = useMutation({ mutationFn: (running: "finish" | "now") => api.pauseTree(id, running), onSettled: invalidate });
  const resume = useMutation({ mutationFn: () => api.resumeTree(id), onSettled: invalidate });
  return { pause, resume };
}

type TreePauseState = ReturnType<typeof usePauseTree>;

/** Members whose run Stage can interrupt, the ones already being interrupted left out. */
const interruptible = (tree: TreeDetail) => tree.tasks.filter((t) => canPause(t) && pausePending(t) !== "now");

/** The tree page's Pause: a choice while Stage runs any of its tasks, else one press. Null when there is nothing to hold. */
export function treePauseButton(tree: TreeDetail, { pause, resume }: TreePauseState): ReactNode {
  if (!canPauseTree(tree, tree.tasks)) return null;
  const n = interruptible(tree).length;
  const begin = (running: "finish" | "now") => {
    resume.reset();
    pause.mutate(running);
  };
  if (n === 0) return <Button busy={pause.isPending} title="Nothing new starts until you resume" onClick={() => begin("finish")}><IconPause size={14} />Pause</Button>;
  return (
    <PauseMenu
      align="right"
      busy={pause.isPending}
      choices={[
        { label: "Let running tasks finish", note: "Nothing new starts", onPick: () => begin("finish") },
        { label: "Pause running tasks too", note: `Interrupts ${n} task${n === 1 ? "" : "s"}; Resume continues ${n === 1 ? "it" : "them"}`, onPick: () => begin("now") },
      ]}
    />
  );
}

/** A paused tree's notice: who paused it, what still runs, what Resume does. With what of a pause or resume failed. */
export function TreePauseNotice({ tree, state }: { tree: TreeDetail; state: TreePauseState }) {
  const { pause, resume } = state;
  const text = treePauseText(tree, tree.tasks);
  const running = interruptible(tree);
  const [only] = running;
  const verb = resume.data === undefined ? "pause" : "resume";
  const failures = resume.data?.errors ?? pause.data?.errors ?? [];
  return (
    <>
      {treePaused(tree) && tree.status === "open" ? (
        <Alert
          tone="plain"
          stackActionsOnPhone
          actions={
            <PhoneActionBar>
              <Button
                variant="primary"
                busy={resume.isPending}
                onClick={() => {
                  pause.reset();
                  resume.mutate();
                }}
              >
                <IconPlay size={14} />Resume
              </Button>
              {only === undefined ? null : (
                <Button busy={pause.isPending} onClick={() => pause.mutate("now")}>
                  {running.length === 1 ? `Pause #${only.id} now` : `Pause ${running.length} running tasks now`}
                </Button>
              )}
            </PhoneActionBar>
          }
        >
          <p className="font-medium">{text.state}</p>
          <p className="text-muted">{text.next}</p>
        </Alert>
      ) : null}
      <ErrorText error={pause.error ?? resume.error} />
      {failures.length === 0 ? null : (
        <Alert tone="bad">
          {failures.map((f) => (
            <span key={f.taskId} className="block">
              #{f.taskId} did not {verb}: {f.error}
            </span>
          ))}
        </Alert>
      )}
    </>
  );
}

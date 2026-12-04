// Who runs it (ADR 0023, ADR 0027): Stage or my agent, as two choices that each say what happens and carry their
// action. Copy for agent copies a short prompt; the Stage skill tells an agent how to run a tree or task.
import { useMutation } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { useInvalidateWork } from "../api/queries.ts";
import type { RunBy, Task, TreeDetail } from "../api/types.ts";
import { canHandToAgent, taskPickupText, treePickupText } from "../lib/agentRun.ts";
import { WHO_RUNS, runByCaption, stageLaunches, treeStarted } from "../lib/trees.ts";
import { waitTarget } from "../lib/tasks.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { FullBriefButton, type BriefSource } from "./AgentRun.tsx";
import { IconCopy, IconTree } from "./icons.tsx";
import { Button, ConfirmInline, CopyButton, ErrorText, Hint, cx } from "./ui.tsx";

const RUN_BYS: readonly RunBy[] = ["stage", "agent"];

/** Copy for agent: the short prompt an agent with the Stage skill runs from. */
function CopyForAgent({ text, small = false, primary = true }: { text: string; small?: boolean; primary?: boolean }) {
  return (
    <CopyButton
      text={text}
      label="Copy for agent"
      icon={IconCopy}
      small={small}
      variant={primary ? "primary" : "secondary"}
      title="Copies a short prompt for an agent with the Stage skill: it claims the work in Stage and reports back"
    />
  );
}

/**
 * The two choices, side by side (stacked on phones). Each is a pressed-state button naming the path and its steps;
 * the chosen one carries `actions[runBy]` and `detail[runBy]` below it.
 */
function Choices({
  label,
  scope,
  value,
  busy,
  onPick,
  actions,
  detail,
  compact = false,
}: {
  label: string;
  scope: keyof typeof WHO_RUNS;
  value: RunBy;
  busy: boolean;
  onPick: (next: RunBy) => void;
  actions: Record<RunBy, ReactNode>;
  detail?: Partial<Record<RunBy, ReactNode>>;
  compact?: boolean;
}) {
  return (
    <div role="group" aria-label={label} className={cx("grid grid-cols-1", compact ? "@md/who:grid-cols-2" : "md:grid-cols-2")}>
      {RUN_BYS.map((runBy, i) => {
        const on = runBy === value;
        const copy = WHO_RUNS[scope][runBy];
        return (
          <div
            key={runBy}
            className={cx(
              "flex min-w-0 flex-col gap-2 pb-3.5",
              i > 0 && (compact ? "border-t border-line-strong @md/who:border-t-0 @md/who:border-l" : "border-t border-line-strong md:border-t-0 md:border-l"),
              on && "bg-panel shadow-[inset_0_-2px_var(--accent)]",
            )}
          >
            <button
              type="button"
              aria-pressed={on}
              disabled={busy}
              onClick={() => onPick(runBy)}
              className={cx("flex flex-col gap-1.5 px-4 pt-3 text-left disabled:cursor-progress", !on && "hover:bg-panel")}
            >
              <span className="flex items-center gap-2.5">
                <span aria-hidden="true" className={cx("grid size-3.5 shrink-0 place-items-center border", on ? "border-accent" : "border-line-strong")}>
                  {on ? <span className="size-2 bg-accent" /> : null}
                </span>
                <span className="text-body font-semibold">{copy.title}</span>
              </span>
              <span className="flex flex-col gap-0.5 font-mono text-meta text-muted">
                {copy.steps.map((step) => (
                  <span key={step} className="relative pl-3.5 before:absolute before:top-[0.7em] before:left-0.5 before:h-px before:w-1.5 before:bg-current">
                    {step}
                  </span>
                ))}
              </span>
            </button>
            {detail?.[runBy] === undefined || !on ? null : <div className="px-4">{detail[runBy]}</div>}
            {actions[runBy] === null ? null : <div className="flex flex-wrap items-center gap-2 px-4">{actions[runBy]}</div>}
          </div>
        );
      })}
    </div>
  );
}

/** The prompt Copy for agent copies, shown so the coordinator default is visible before it is pasted. */
function PromptPreview({ text }: { text: string }) {
  return (
    <div className="border border-line-strong bg-surface">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 border-b border-line px-2.5 py-1.5">
        <IconTree size={14} />
        <span className="text-small font-semibold">Coordinates by default</span>
        <span className="text-meta text-muted">one session per ready task; works them in order if the harness can&apos;t start sessions</span>
      </div>
      <p className="px-2.5 py-2 font-mono text-meta break-words text-fg">{text}</p>
    </div>
  );
}

const treeBrief = (api: ReturnType<typeof useApi>, tree: Pick<TreeDetail, "id" | "runBy">): BriefSource => ({
  key: ["tree-brief", tree.id, tree.runBy],
  load: async () => (await api.treeBrief(tree.id)).brief,
});

const taskBrief = (api: ReturnType<typeof useApi>, task: Pick<Task, "id" | "runBy">): BriefSource => ({
  key: ["task-brief", task.id, task.runBy],
  load: async () => (await api.taskBrief(task.id)).brief,
});

/**
 * Who runs an open tree, under its header: both choices while nothing has started, then one line with Change. Start
 * ready rides with Stage (secondary, "myself", when an agent runs it). Switching to agent launches nothing, so it
 * applies at once; switching back to Stage launches members whose needs are completed, so it asks first when any would.
 */
export function TreeWhoRuns({ tree, startReady }: { tree: TreeDetail; startReady: (primary: boolean) => ReactNode }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const { links } = usePlatform();
  const [changing, setChanging] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const update = useMutation({
    mutationFn: (runBy: RunBy) => api.updateTree(tree.id, { runBy }),
    onSuccess: () => {
      setConfirming(false);
      setChanging(false);
    },
    onSettled: invalidate,
  });
  const launches = stageLaunches(tree.tasks);
  const pick = (next: RunBy) => {
    if (next === tree.runBy) return;
    if (next === "stage" && launches.length > 0) setConfirming(true);
    else update.mutate(next);
  };
  const prompt = treePickupText((path) => links.stageLink(path), tree.id);
  const agent = tree.runBy === "agent";
  const brief = <FullBriefButton heading={tree.title} brief={treeBrief(api, tree)} small />;
  const confirm = confirming ? (
    <ConfirmInline
      confirmLabel={`Switch and launch ${launches.length}`}
      busy={update.isPending}
      onConfirm={() => update.mutate("stage")}
      onCancel={() => setConfirming(false)}
    >
      Switch to Stage? Stage launches {launches.length === 1 ? "1 task" : `${launches.length} tasks`} now ({launches.map((t) => `#${t.id}`).join(", ")}): their
      needs are completed. Open agent claims stay.
    </ConfirmInline>
  ) : null;

  if (treeStarted(tree.tasks) && !changing) {
    return (
      <div className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 border border-line-strong py-1.5 pr-2 pl-3.5">
          <p className="min-w-0 flex-[1_1_16rem] text-small">
            <span className="font-semibold">{agent ? "My agent runs this tree." : "Stage runs this tree."}</span>{" "}
            <span className="text-muted">{agent ? "Stage launches nothing." : "It launches each next task as its needs complete."}</span>
          </p>
          <Button small variant="ghost" onClick={() => setChanging(true)}>
            Change
          </Button>
          {agent ? (
            <>
              {brief}
              {startReady(false)}
              <CopyForAgent text={prompt} small />
            </>
          ) : (
            startReady(true)
          )}
        </div>
      </div>
    );
  }

  return (
    <section aria-label="Who runs this tree" className="flex flex-col gap-2">
      <div className="border border-line-strong">
        <div className="flex items-center justify-between gap-2 border-b border-line py-1 pr-1.5 pl-3.5">
          <h2 className="label-caps text-muted">Who runs this tree</h2>
          {changing ? (
            <Button small variant="ghost" onClick={() => { setChanging(false); setConfirming(false); }}>
              Close
            </Button>
          ) : null}
        </div>
        <Choices
          label="Who runs this tree"
          scope="tree"
          value={tree.runBy}
          busy={update.isPending}
          onPick={pick}
          actions={{
            stage: startReady(!agent),
            agent: agent ? (
              <>
                <CopyForAgent text={prompt} />
                {brief}
              </>
            ) : null,
          }}
          detail={{ agent: <PromptPreview text={prompt} /> }}
        />
      </div>
      {confirm}
      <ErrorText error={update.error} />
    </section>
  );
}

/**
 * Who runs a standalone task, on its page: both choices while it is a backlog task you can still switch (Start stays
 * in the action row); for work that ran and ended without a result, the one line that lets an agent take it over.
 * A tree member's line lives in its Tree panel (MemberWhoRuns).
 */
export function TaskWhoRuns({ task }: { task: Task }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const { links } = usePlatform();
  const update = useMutation({ mutationFn: (runBy: RunBy) => api.updateTask(task.id, { runBy }), onSettled: invalidate });
  if (task.treeId !== null || !canHandToAgent(task)) return null;
  const prompt = taskPickupText((path) => links.stageLink(path), task.id);
  const brief = <FullBriefButton heading={`#${task.id} ${task.title}`} brief={taskBrief(api, task)} small />;
  if (task.state !== "backlog") return <TakeOverLine prompt={prompt} brief={brief} />;
  const value = update.isPending && update.variables !== undefined ? update.variables : task.runBy;
  return (
    <section aria-label="Who runs this task" className="@container/who flex flex-col gap-2">
      <div className="border border-line-strong">
        <Choices
          label="Who runs this task"
          scope="task"
          compact
          value={value}
          busy={update.isPending}
          onPick={(next) => next !== task.runBy && update.mutate(next)}
          actions={{
            stage: null,
            agent: value === "agent" ? (
              <>
                <CopyForAgent text={prompt} small />
                {brief}
              </>
            ) : null,
          }}
        />
      </div>
      <ErrorText error={update.error} />
    </section>
  );
}

/** Work that ran and ended without a result: an agent can claim it as is. */
function TakeOverLine({ prompt, brief }: { prompt: string; brief: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 border border-line-strong py-1.5 pr-2 pl-3.5">
      <p className="min-w-0 flex-[1_1_14rem] text-small">
        <span className="font-semibold">An agent can take it over.</span> <span className="text-muted">It claims the task as is and reports back.</span>
      </p>
      {brief}
      <CopyForAgent text={prompt} small />
    </div>
  );
}

/**
 * A tree member's who-runs-it line (tree side panel, task Tree panel): its tree decides, so it says which and what
 * that means for this member, with Copy for agent when an agent runs the tree. Work that ended without a result gets
 * the take-over line whoever runs the tree.
 */
export function MemberWhoRuns({ task, tree }: { task: Task; tree: Pick<TreeDetail, "runBy"> }) {
  const api = useApi();
  const { links } = usePlatform();
  if (!canHandToAgent(task)) return null;
  const prompt = taskPickupText((path) => links.stageLink(path), task.id);
  const waits = task.readiness === "blocked" ? <Hint>Waits on {waitTarget(task)}: an agent can claim it once they are completed in Stage.</Hint> : null;
  const brief = (
    <FullBriefButton heading={`#${task.id} ${task.title}`} brief={taskBrief(api, task)} small>
      {waits}
    </FullBriefButton>
  );
  if (task.state !== "backlog") return <TakeOverLine prompt={prompt} brief={brief} />;
  const agent = tree.runBy === "agent";
  return (
    <div className="flex flex-col gap-1.5">
      <p className="text-small">
        <span className="font-semibold">{agent ? "Its tree is run by my agent." : "Its tree is run by Stage."}</span>
        <span className="text-muted"> Set on the tree; every member follows it.</span>
      </p>
      <Hint>{runByCaption({ needs: task.needs, runBy: tree.runBy })}</Hint>
      {agent ? (
        <div className="flex flex-wrap items-center gap-2">
          <CopyForAgent text={prompt} small />
          {brief}
        </div>
      ) : null}
    </div>
  );
}

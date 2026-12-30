// Who runs it (ADR 0023, ADR 0027): Stage or my agent, as one panel: two choices that say what each does, with How they
// differ in its header. The page's main action follows the choice. Copy for agent copies a short prompt; the Stage skill
// tells an agent how to run a tree or task.
import { useMutation } from "@tanstack/react-query";
import { useId, useRef, useState, type ReactNode } from "react";
import { useInvalidateWork } from "../api/queries.ts";
import type { Review, RunBy, Task, TreeDetail } from "../api/types.ts";
import { canHandToAgent, taskPickupText, treePickupText } from "../lib/agentRun.ts";
import {
  treePaused,
  WHO_RUNS,
  WHO_RUNS_SWITCH,
  launchList,
  runByCaption,
  stageLaunches,
  stageSwitchLabel,
  whoRunsDiffer,
  type WhoRunsScope,
} from "../lib/trees.ts";
import { waitTarget } from "../lib/tasks.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { FullBriefButton, type BriefSource } from "./AgentRun.tsx";
import { IconCopy } from "./icons.tsx";
import { Button, ConfirmInline, CopyButton, DisclosureButton, Drawer, ErrorText, Hint, Muted, Panel, PhoneActionBar, Radio, cx } from "./ui.tsx";

const RUN_BYS: readonly RunBy[] = ["stage", "agent"];
const RUN_BY_LABEL: Record<RunBy, string> = { stage: "Stage", agent: "My agent" };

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

/** A run setting under the choice (a tree's Runs on and Review): a label and its control. */
export type RunSetting = { label: string; control: ReactNode; title?: string };

/**
 * The panel: How they differ in its header, then the two choices with what each does (stacked on phones, side by side
 * from md), then `footer` rows. `pending` marks the choice waiting on its confirm, which the caller renders under the
 * choices.
 */
function WhoRunsPanel({
  scope,
  label,
  value,
  pending,
  busy,
  onPick,
  review,
  lead,
  children,
}: {
  scope: WhoRunsScope;
  label: string;
  value: RunBy;
  pending?: RunBy | undefined;
  busy: boolean;
  onPick: (next: RunBy) => void;
  review: Review;
  lead: string;
  children?: ReactNode;
}) {
  const name = useId();
  return (
    <Panel title="Who runs it" flush actions={<HowTheyDiffer scope={scope} runBy={value} review={review} lead={lead} />}>
      <div role="radiogroup" aria-label={label} className="grid md:grid-cols-2">
        {RUN_BYS.map((r, i) => (
          <label
            key={r}
            className={cx(
              "flex min-w-0 cursor-pointer gap-2.5 px-3 py-2.5 transition-colors duration-150",
              i > 0 && "border-line max-md:border-t md:border-l",
              r === value ? "bg-panel" : "hover:bg-row-hover active:bg-row-hover",
              r === pending && "shadow-[inset_0_0_0_1px_var(--accent)]",
              busy && "cursor-not-allowed",
            )}
          >
            <span className="flex h-lh shrink-0 items-center text-ui">
              <Radio name={name} checked={r === value} disabled={busy} aria-describedby={`${name}-${r}`} aria-label={RUN_BY_LABEL[r]} onChange={() => onPick(r)} />
            </span>
            <span className="flex min-w-0 flex-col">
              <span className="text-ui font-medium">{RUN_BY_LABEL[r]}</span>
              <span id={`${name}-${r}`} className="text-small text-muted">{WHO_RUNS[scope][r].detail}</span>
            </span>
          </label>
        ))}
      </div>
      {children}
    </Panel>
  );
}

/** How they differ: a ghost button that opens the comparison drawer. */
export function HowTheyDiffer({ scope, runBy, review, lead }: { scope: WhoRunsScope; runBy: RunBy; review: Review; lead: string }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button small variant="ghost" title="What Stage running it and your agent running it each mean" onClick={() => setOpen(true)}>
        How they differ
      </Button>
      {open ? <HowTheyDifferDrawer scope={scope} runBy={runBy} review={review} lead={lead} onClose={() => setOpen(false)} /> : null}
    </>
  );
}

/**
 * Stage runs it and My agent runs it side by side (stacked on phones), the current choice lit: starting, status,
 * completion under the review policy, stalls and questions, plus where a tree's tasks run, its next tasks and handoff.
 */
function HowTheyDifferDrawer({ scope, runBy, review, lead, onClose }: { scope: WhoRunsScope; runBy: RunBy; review: Review; lead: string; onClose: () => void }) {
  const lit = (r: RunBy) => r === runBy && "bg-panel text-fg";
  return (
    <Drawer
      title="How they differ"
      onClose={onClose}
      wide
      footer={
        <Button variant="ghost" onClick={onClose}>
          Done
        </Button>
      }
    >
      <div className="flex flex-col gap-3">
        <Muted>
          {lead}: <span className="font-semibold text-fg">{WHO_RUNS[scope][runBy].title.toLowerCase()}</span>.
        </Muted>
        <div aria-hidden="true" className="grid grid-cols-2 overflow-clip rounded-control border border-line-strong max-md:hidden">
          {RUN_BYS.map((r, i) => (
            <div
              key={r}
              className={cx("flex items-center gap-2 px-2.5 py-2 text-small font-semibold", i > 0 && "border-l border-line-strong", r === runBy && "bg-panel shadow-[inset_0_-2px_var(--accent)]")}
            >
              <span className={cx("grid size-3.5 shrink-0 place-items-center border", r === runBy ? "border-accent" : "border-line-strong")}>
                {r === runBy ? <span className="size-2 bg-accent" /> : null}
              </span>
              {WHO_RUNS[scope][r].title}
            </div>
          ))}
        </div>
        {whoRunsDiffer(scope, review).map((row) => (
          <section key={row.label} aria-label={row.label} className="overflow-clip rounded-control border border-line-strong">
            <h3 className="flex flex-wrap items-center gap-x-2 border-b border-line px-2.5 py-1">
              <span className="label-caps text-muted">{row.label}</span>
              {row.kind === "same" ? <span className="text-meta text-muted">same either way</span> : null}
              {row.note === undefined ? null : <span className="rounded-mark border border-line-strong px-1 font-mono text-meta-sm text-fg">{row.note}</span>}
            </h3>
            {row.kind === "same" ? (
              <p className="px-2.5 py-2 text-detail text-muted">{row.both}</p>
            ) : (
              <div className="grid md:grid-cols-2">
                {RUN_BYS.map((r, i) => (
                  <p key={r} className={cx("px-2.5 py-2 text-detail text-muted", i > 0 && "border-line max-md:border-t md:border-l", lit(r))}>
                    <span className="font-semibold text-fg md:sr-only">{WHO_RUNS[scope][r].title}{r === runBy ? " (current)" : ""}: </span>
                    {r === "stage" ? row.stage : row.agent}
                  </p>
                ))}
              </div>
            )}
          </section>
        ))}
        <p className="text-meta text-muted">{WHO_RUNS_SWITCH[scope]}</p>
      </div>
    </Drawer>
  );
}

/**
 * The prompt Copy for agent copies, one line until opened (then the full text, and `note`), with Full brief beside it
 * for an agent without the Stage skill.
 */
function PromptRow({ text, note, brief }: { text: string; note?: string; brief: ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="flex flex-col gap-1 border-t border-line py-1.5 pr-2 pl-3">
      <div className="flex min-w-0 items-center gap-2">
        <DisclosureButton open={open} onClick={() => setOpen(!open)} className="min-w-0 flex-1 text-left">
          <span className="label-caps shrink-0 text-muted">Prompt</span>
          {open ? null : <span className="min-w-0 flex-1 truncate font-mono text-meta text-fg">{text}</span>}
        </DisclosureButton>
        {brief}
      </div>
      {open ? (
        <div className="flex flex-col gap-1 pb-1 pl-5">
          <p className="font-mono text-meta break-words text-fg">{text}</p>
          {note === undefined ? null : <p className="text-meta text-muted">{note}</p>}
        </div>
      ) : null}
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
 * Who runs an open tree, under its header, before and after it starts, with its run settings (Runs on, Review) as rows
 * under the choice. Its actions follow the choice: Start ready for Stage; Copy for agent first, then "Start ready
 * myself", for an agent (right of the settings on laptop, the page's action bar below it). Switching to agent launches
 * nothing, so it applies at once; switching back to Stage launches members whose needs are completed, so it asks first
 * when any would.
 */
export function TreeWhoRuns({ tree, startReady, pause, settings, spread }: { tree: TreeDetail; startReady: (primary: boolean) => ReactNode; pause: ReactNode; settings: readonly RunSetting[]; spread?: ReactNode }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const { links } = usePlatform();
  const [confirming, setConfirming] = useState(false);
  const confirmRef = useRef<HTMLButtonElement>(null);
  const update = useMutation({
    mutationFn: (runBy: RunBy) => api.updateTree(tree.id, { runBy }),
    onSuccess: () => setConfirming(false),
    onSettled: invalidate,
  });
  const launches = stageLaunches(tree.tasks);
  // Picking the current choice cancels a pending switch; picking Stage again while it asks moves focus to its confirm.
  const pick = (next: RunBy) => {
    if (next === tree.runBy) setConfirming(false);
    else if (next === "stage" && launches.length > 0) {
      if (confirming) confirmRef.current?.focus();
      else setConfirming(true);
    } else update.mutate(next);
  };
  const asking = confirming && launches.length > 0;
  const prompt = treePickupText((path) => links.stageLink(path), tree.id);
  const agent = tree.runBy === "agent";

  return (
    <section aria-label="Who runs this tree" className="flex flex-col gap-2">
      <WhoRunsPanel
        scope="tree"
        label="Who runs this tree"
        value={tree.runBy}
        pending={asking ? "stage" : undefined}
        busy={update.isPending}
        onPick={pick}
        review={tree.review}
        lead="This tree"
      >
        {asking ? (
          <ConfirmInline
            attached
            stackActionsOnPhone
            confirmLabel={stageSwitchLabel(launches)}
            cancelLabel="Keep my agent"
            confirmRef={confirmRef}
            busy={update.isPending}
            onConfirm={() => update.mutate("stage")}
            onCancel={() => setConfirming(false)}
          >
            Switch to Stage? It launches {launchList(launches)} now: {launches.length === 1 ? "its" : "their"} needs are completed. Open agent claims stay.
          </ConfirmInline>
        ) : null}
        <div className="flex flex-col border-t border-line px-3 lg:flex-row lg:flex-wrap lg:items-center lg:gap-x-5 lg:gap-y-2 lg:py-2">
          {settings.map((setting) => (
            <div key={setting.label} title={setting.title} className="flex min-h-12 min-w-0 items-center justify-between gap-3 border-line max-lg:not-first:border-t lg:min-h-0 lg:justify-start lg:gap-2">
              <span aria-hidden="true" className="shrink-0 text-small font-medium">{setting.label}</span>
              <div className="min-w-0">{setting.control}</div>
            </div>
          ))}
          {/* A paused tree starts nothing: Resume, in the notice above, has the action bar. */}
          {treePaused(tree) ? null : (
            <div className="contents lg:ml-auto lg:flex lg:items-center lg:gap-2">
              <PhoneActionBar>
                {pause}
                {startReady(!agent)}
                {agent ? <CopyForAgent text={prompt} /> : null}
              </PhoneActionBar>
            </div>
          )}
        </div>
        {spread}
        {agent ? (
          <PromptRow
            text={prompt}
            note="Coordinates by default: one session per ready task; works them in order if the harness can't start sessions."
            brief={<FullBriefButton heading={tree.title} brief={treeBrief(api, tree)} small />}
          />
        ) : null}
      </WhoRunsPanel>
      <ErrorText error={update.error} />
    </section>
  );
}

/** A standalone backlog task your agent runs: Copy for agent is its main action, ahead of Start. */
export const agentLeads = (task: Task): boolean => task.treeId === null && task.state === "backlog" && task.runBy === "agent" && canHandToAgent(task);

/** Copy for agent in the task page's action row, while `agentLeads`. */
export function TaskCopyForAgent({ task }: { task: Task }) {
  const { links } = usePlatform();
  return <CopyForAgent text={taskPickupText((path) => links.stageLink(path), task.id)} />;
}

/**
 * Who runs a standalone task, on its page: the choice while it is a backlog task you can still switch (its main action,
 * Start or Copy for agent, is in the action row); for work that ran and ended without a result, the one line that lets
 * an agent take it over. A tree member's line lives in its Tree panel (MemberWhoRuns).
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
    <section aria-label="Who runs this task" className="flex flex-col gap-2">
      <WhoRunsPanel
        scope="task"
        label="Who runs this task"
        value={value}
        busy={update.isPending}
        onPick={(next) => next !== task.runBy && update.mutate(next)}
        review={task.effectiveReview}
        lead="This task"
      >
        {value === "agent" ? <PromptRow text={prompt} brief={brief} /> : null}
      </WhoRunsPanel>
      <ErrorText error={update.error} />
    </section>
  );
}

/** Work that ran and ended without a result: an agent can claim it as is. */
function TakeOverLine({ prompt, brief }: { prompt: string; brief: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 rounded-control border border-line-strong py-1.5 pr-2 pl-3.5">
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
 * that means for this member, with Copy for agent when an agent runs the tree and How they differ. Work that ended
 * without a result gets the take-over line whoever runs the tree.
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
      <div className="flex flex-wrap items-center gap-2">
        {agent ? (
          <>
            <CopyForAgent text={prompt} small />
            {brief}
          </>
        ) : null}
        <HowTheyDiffer scope="tree" runBy={tree.runBy} review={task.effectiveReview} lead="Its tree" />
      </div>
    </div>
  );
}

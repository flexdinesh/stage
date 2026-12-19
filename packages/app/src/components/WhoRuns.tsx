// Who runs it (ADR 0023, ADR 0027): Stage or my agent, as one strip: a segmented choice, the chosen path's steps and
// its actions, with How they differ beside it. Copy for agent copies a short prompt; the Stage skill tells an agent how
// to run a tree or task.
import { useMutation } from "@tanstack/react-query";
import { Fragment, useRef, useState, type ReactNode } from "react";
import { useInvalidateWork } from "../api/queries.ts";
import type { Review, RunBy, Task, TreeDetail } from "../api/types.ts";
import { canHandToAgent, taskPickupText, treePickupText } from "../lib/agentRun.ts";
import {
  WHO_RUNS,
  WHO_RUNS_SWITCH,
  launchList,
  runByCaption,
  stageLaunches,
  stageSwitchLabel,
  stageSwitchLead,
  whoRunsDiffer,
  type WhoRunsScope,
} from "../lib/trees.ts";
import { waitTarget } from "../lib/tasks.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { FullBriefButton, type BriefSource } from "./AgentRun.tsx";
import { IconCopy } from "./icons.tsx";
import { Button, ConfirmInline, CopyButton, DisclosureButton, Drawer, ErrorText, Hint, Muted, Segmented, cx } from "./ui.tsx";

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

/**
 * The path's steps in one line; `preview` marks the steps of the choice under the pointer or focus, led by `stageLead`
 * (what a switch to Stage launches now) when previewing Stage.
 */
function Steps({ scope, runBy, preview, stageLead }: { scope: WhoRunsScope; runBy: RunBy; preview: boolean; stageLead?: string | undefined }) {
  const steps = preview && runBy === "stage" && stageLead !== undefined ? [stageLead, ...WHO_RUNS[scope][runBy].steps] : WHO_RUNS[scope][runBy].steps;
  return (
    <p className={cx("min-w-0 font-mono text-meta text-muted", preview && "italic")}>
      {preview ? `if ${runBy === "stage" ? "Stage" : "my agent"}: ` : null}
      {steps.map((step, i) => (
        <Fragment key={step}>
          {i > 0 ? (
            <>
              <span aria-hidden="true" className="px-1.5 opacity-60">→</span>
              <span className="sr-only">, then </span>
            </>
          ) : null}
          {step}
        </Fragment>
      ))}
    </p>
  );
}

/** A run setting beside Who runs it in the strip (a tree's Runs on and Review): a caps label and its control. */
export type StripSetting = { label: string; control: ReactNode; title?: string };

/**
 * The strip: the settings row (Who runs it, Stage | My agent, then `setting`), How they differ and the actions (right
 * of the settings from md, under the steps on phones), then the chosen path's steps (the other's while it is pointed
 * at or focused). One control per choice, so hover and press cover what they pick. `pending` marks the choice waiting
 * on its confirm, which the caller renders attached under the strip.
 */
function WhoRunsStrip({
  scope,
  label,
  value,
  pending,
  busy,
  onPick,
  review,
  lead,
  stageLead,
  settings = [],
  actions,
}: {
  scope: WhoRunsScope;
  label: string;
  value: RunBy;
  pending?: RunBy | undefined;
  busy: boolean;
  onPick: (next: RunBy) => void;
  review: Review;
  lead: string;
  stageLead?: string | undefined;
  settings?: readonly StripSetting[] | undefined;
  actions?: ReactNode;
}) {
  const [preview, setPreview] = useState<RunBy | null>(null);
  return (
    <div className="grid grid-cols-1 md:grid-cols-[minmax(0,1fr)_auto]">
      <div className="grid grid-cols-[max-content_minmax(0,1fr)] items-center gap-x-3 gap-y-2 py-1.5 pr-2 pl-3.5 md:flex md:flex-wrap">
        <span aria-hidden="true" className="label-caps text-muted">Who runs it</span>
        <div className="justify-self-start">
          <Segmented
            small
            label={label}
            options={RUN_BYS.map((r) => ({ value: r, label: RUN_BY_LABEL[r], disabled: busy }))}
            value={value}
            pending={pending}
            onChange={(next) => {
              setPreview(null);
              onPick(next);
            }}
            onPreview={setPreview}
          />
        </div>
        {/* Each label wraps with its control: grid cells on phone, one flex group on laptop. */}
        {settings.map((setting) => (
          <div key={setting.label} className="contents md:flex md:min-w-0 md:items-center md:gap-x-3">
            <span aria-hidden="true" className="label-caps whitespace-nowrap text-muted md:ml-3" title={setting.title}>{setting.label}</span>
            <div className="min-w-0 justify-self-start" title={setting.title}>{setting.control}</div>
          </div>
        ))}
      </div>
      <div className="flex flex-wrap items-center justify-end gap-2 pr-2 pb-1.5 pl-3.5 max-md:order-last md:pt-1.5">
        <HowTheyDiffer scope={scope} runBy={value} review={review} lead={lead} />
        {actions}
      </div>
      <div className="border-t border-line py-1.5 pr-2 pl-3.5 md:col-span-2">
        <Steps scope={scope} runBy={preview ?? value} preview={preview !== null} stageLead={stageLead} />
      </div>
    </div>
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

/** The prompt Copy for agent copies, one line until opened: the full text and the coordinator default. */
function PromptRow({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="flex flex-col gap-1 border-t border-line py-1.5 pr-2 pl-3.5">
      <DisclosureButton open={open} onClick={() => setOpen(!open)} className="w-full min-w-0 text-left">
        <span className="label-caps shrink-0 text-muted">Prompt</span>
        {open ? (
          <span className="min-w-0 text-meta text-muted">coordinates by default: one session per ready task; works them in order if the harness can&apos;t start sessions</span>
        ) : (
          <span className="min-w-0 flex-1 truncate font-mono text-meta text-fg">{text}</span>
        )}
      </DisclosureButton>
      {open ? <p className="pl-5 font-mono text-meta break-words text-fg">{text}</p> : null}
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
 * Who runs an open tree, under its header, before and after it starts, with its Review policy as `setting`. Start
 * ready rides with Stage (secondary, "myself", when an agent runs it). Switching to agent launches nothing, so it applies at once; switching back to
 * Stage launches members whose needs are completed, so it asks first when any would.
 */
export function TreeWhoRuns({ tree, startReady, settings }: { tree: TreeDetail; startReady: (primary: boolean) => ReactNode; settings?: readonly StripSetting[] }) {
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
      <div className="overflow-clip rounded-control border border-line-strong">
        <WhoRunsStrip
          scope="tree"
          label="Who runs this tree"
          value={tree.runBy}
          pending={asking ? "stage" : undefined}
          busy={update.isPending}
          onPick={pick}
          review={tree.review}
          lead="This tree"
          stageLead={agent && launches.length > 0 ? stageSwitchLead(launches) : undefined}
          settings={settings}
          actions={
            agent ? (
              <>
                <FullBriefButton heading={tree.title} brief={treeBrief(api, tree)} small />
                {startReady(false)}
                <CopyForAgent text={prompt} small />
              </>
            ) : (
              startReady(true)
            )
          }
        />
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
        {agent ? <PromptRow text={prompt} /> : null}
      </div>
      <ErrorText error={update.error} />
    </section>
  );
}

/**
 * Who runs a standalone task, on its page: the strip while it is a backlog task you can still switch (Start stays in
 * the action row); for work that ran and ended without a result, the one line that lets an agent take it over. A tree
 * member's line lives in its Tree panel (MemberWhoRuns).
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
      <div className="overflow-clip rounded-control border border-line-strong">
        <WhoRunsStrip
          scope="task"
          label="Who runs this task"
          value={value}
          busy={update.isPending}
          onPick={(next) => next !== task.runBy && update.mutate(next)}
          review={task.effectiveReview}
          lead="This task"
          actions={
            value === "agent" ? (
              <>
                {brief}
                <CopyForAgent text={prompt} small />
              </>
            ) : null
          }
        />
      </div>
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

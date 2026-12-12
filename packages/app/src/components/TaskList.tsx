import type { ReactNode } from "react";
import { useHarnesses, useSessionRequests } from "../api/queries.ts";
import { rowSessionAction } from "../lib/harnesses.ts";
import type { Task } from "../api/types.ts";
import { age, dateTime, duration, relativeTime } from "../lib/format.ts";
import type { CompletedItem } from "../lib/completed.ts";
import { canStart, heldForReview, isWaiting, outcomeAt, outcomeProvenance, sessionActivityMeta, waitTarget } from "../lib/tasks.ts";
import { OutcomeProvenance, ReviewRequiredMark, StatusTag } from "./StateBadge.tsx";
import { TaskRunLine } from "./TaskRunLine.tsx";
import { taskClosedLabel, treeTaskPath } from "../lib/trees.ts";
import { IconChainLink, IconRepeat, IconTree } from "./icons.tsx";
import { CompletionButton } from "./Completion.tsx";
import { useCompletionLinger, useQuickComplete, useUndoComplete } from "./QuickComplete.tsx";
import { LastWordLine } from "./LastWord.tsx";
import { taskPath, taskSessionPath } from "../lib/taskSession.ts";
import { autoCompletedMeta } from "../lib/completion.ts";
import { BlockedReason, useStartTask } from "./LaunchGate.tsx";
import { MachineText } from "./MachineText.tsx";
import { NodeChip, StateLead, useNodeState } from "./trees/TreeNode.tsx";
import { Button, Chip, EmptyState, ErrorText, Hint, IdTag, InlineError, Meta, RelTime, Row, RowList, SkeletonBar, TextLink, cx, needEdgeClass } from "./ui.tsx";
import { useSessionDestination } from "../lib/hostState.ts";
import { ResumeCommand, SessionActionButton } from "./SessionAction.tsx";
import { RowRequestControls, RowRequestLine, useRowRequest } from "./Requests.tsx";
import { RowCopyLink } from "./StageLinks.tsx";
import { TreeRow } from "./trees/TreeRow.tsx";
import { AgentRunLine, useReleaseTask } from "./AgentRun.tsx";
import { agentNotePreview, isAgentRun, releaseTitle, sessionUnfollowed } from "../lib/agentRun.ts";

/** Standalone bordered task list. Inside a `Panel flush`, use `TaskRows` instead. */
export function TaskList({ tasks, emptyText = "No tasks." }: { tasks: Task[]; emptyText?: string }) {
  if (tasks.length === 0) return <EmptyState>{emptyText}</EmptyState>;
  return (
    <div className="border border-line bg-surface">
      <TaskRows tasks={tasks} emptyText={emptyText} />
    </div>
  );
}

/**
 * Hairline-separated rows with no outer border (for `Panel flush`). Empty renders a padded hint line.
 * `showProject` gives the project its own column (laptop) or line above the title (phone).
 */
export function TaskRows({
  tasks,
  emptyText = "No tasks.",
  showProject = false,
  showTree = false,
}: {
  tasks: Task[];
  emptyText?: string;
  showProject?: boolean;
  /** Tree members name their tree in the meta line, linking it with the task selected. */
  showTree?: boolean;
}) {
  if (tasks.length === 0) return <EmptyState inset>{emptyText}</EmptyState>;
  return (
    <RowList>
      {tasks.map((t) => (
        <Row key={t.id} bare>
          <TaskRow task={t} showProject={showProject} showTree={showTree} />
        </Row>
      ))}
    </RowList>
  );
}

/** Project name in Ink Text; links to the project when it is mirrored. Full name in `title` for truncation. */
function ProjectName({ projectId, title, className }: { projectId: number | null; title: string; className: string }) {
  const cls = cx("font-mono text-detail font-medium text-fg", className);
  if (projectId === null)
    return (
      <span title={title} className={cls}>
        {title}
      </span>
    );
  return (
    <TextLink to={`/projects/${projectId}`} title={title} className={cls}>
      {title}
    </TextLink>
  );
}

/** Laptop-only project column cell; sits between the state chip and the title. */
function ProjectCell({ projectId, title }: { projectId: number | null; title: string }) {
  return (
    <div className="hidden min-w-0 md:order-2 md:block">
      <ProjectName projectId={projectId} title={title} className="block truncate" />
    </div>
  );
}

/**
 * "completed 3h ago" or "closed 1d ago" (exact time on hover), provenance when inferred, then "ran 35m" when the run
 * span is known.
 */
function CompletedMeta({
  outcome,
  at,
  via,
  runStartedAt,
  runEndedAt,
}: {
  outcome: "completed" | "closed";
  at: string;
  via: string | null;
  runStartedAt: string | null;
  runEndedAt: string | null;
}) {
  const ran = duration(runStartedAt, runEndedAt);
  return (
    <>
      <span title={`${outcome === "completed" ? "Completed" : "Closed"} ${dateTime(at)}`} className="tabular">
        {outcome} {relativeTime(at)}
        {via === null ? null : ` ${via}`}
      </span>
      {ran === null ? null : (
        <span title={`Ran ${dateTime(runStartedAt)} to ${dateTime(runEndedAt)}`} className="tabular">
          ran {ran}
        </span>
      )}
    </>
  );
}

interface RowChip {
  to: string;
  label: string;
  title: string;
  icon: ReactNode;
}

/**
 * The row's one chip: finished rows lead with "archived" / "tree completed" / "tree closed"; then "needs #3 #5" while
 * blocked on its needs, else the schedule that spawned it, else the agent session that created it.
 */
function rowChip(task: Task): RowChip | null {
  const closed = taskClosedLabel(task);
  if (closed !== null)
    return task.archivedAt !== null || task.treeId === null
      ? { to: `/tasks/${task.id}`, label: closed, title: `Archived ${dateTime(task.archivedAt ?? "")}`, icon: null }
      : { to: `/trees/${task.treeId}`, label: closed, title: `In ${closed}: ${task.treeTitle ?? task.treeId}`, icon: <IconTree /> };
  const [firstNeed] = task.needs;
  if (isWaiting(task) && firstNeed !== undefined)
    return {
      to: `/tasks/${firstNeed}`,
      label: `needs ${task.needs.map((id) => `#${id}`).join(" ")}`,
      title: `Ready after user completion of ${waitTarget(task)}`,
      icon: <IconChainLink />,
    };
  if (task.scheduleId !== null)
    return {
      to: `/schedules/${task.scheduleId}`,
      label: "schedule",
      title: `Started by schedule: ${task.scheduleTitle ?? `#${task.scheduleId}`}`,
      icon: <IconRepeat />,
    };
  if (task.originSession)
    return {
      to: `/tasks/${task.id}`,
      label: "by agent",
      title: `Created by session ${task.originSessionTitle ?? task.originSession.externalSessionId}`,
      icon: <IconChainLink />,
    };
  return null;
}

/**
 * Waiting tasks get no Start here (Start now, which unlinks, lives on task detail).
 */
/**
 * Task row grid (laptop columns: chip, project, title block, actions with copy), shared with its skeleton. The title
 * block is three lines on both sizes: laptop title, run line, then when, row chip, flags and tree; phone title, state
 * with project and a tree glyph, then the run line. Phone puts the row's one action beside them (beside the reply
 * line under them, when the row has one).
 */
function taskRowGrid(showProject: boolean): string {
  return cx(
    "relative grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2.5 gap-y-1.5 px-3 py-row max-md:gap-y-1 max-md:py-2 md:gap-x-3.5",
    showProject ? "md:grid-cols-[118px_150px_minmax(0,1fr)_auto]" : "md:grid-cols-[118px_minmax(0,1fr)_auto]",
  );
}

const TITLE_WIDTHS = ["w-3/5", "w-2/5", "w-1/2", "w-2/3", "w-1/3"];

/** Loading rows in the task row grid: chip, project, title over meta and last word, an action. */
export function TaskRowsSkeleton({ count = 3, showProject = false }: { count?: number; showProject?: boolean }) {
  return (
    <RowList>
      {Array.from({ length: count }, (_, i) => (
        <Row key={i} bare>
          <div className={cx(taskRowGrid(showProject), needEdgeClass(false))}>
            <div className="order-2 justify-self-end max-md:hidden md:order-1 md:justify-self-start">
              <SkeletonBar className="h-[22px] w-20" />
            </div>
            {showProject ? (
              <div className="hidden md:order-2 md:block">
                <SkeletonBar className="h-3 w-16" />
              </div>
            ) : null}
            <div className="order-1 flex min-w-0 flex-col gap-1.5 py-0.5 md:order-2">
              <SkeletonBar className={cx("h-4", TITLE_WIDTHS[i % TITLE_WIDTHS.length])} />
              <SkeletonBar className="h-3 w-56 max-w-full" />
              <SkeletonBar className="h-3 w-4/5" />
            </div>
            <div className="order-2 flex justify-end md:order-4 md:col-span-1">
              <SkeletonBar className="h-control-sm w-16 md:w-24" />
            </div>
          </div>
        </Row>
      ))}
    </RowList>
  );
}

export function TaskRow({
  task,
  showProject = false,
  showTree = false,
  hideStart = false,
}: {
  task: Task;
  showProject?: boolean;
  showTree?: boolean;
  /** The Start lives elsewhere (a chain head's Start chain). */
  hideStart?: boolean;
}) {
  const { start, block } = useStartTask(task);
  const release = useReleaseTask(task);
  const agentRun = isAgentRun(task);
  const since = task.launchedAt ?? task.createdAt;
  const showStart = !hideStart && canStart(task) && !isWaiting(task);
  const chip = rowChip(task);
  // A closed tree's row chip already links it.
  const treeLink = showTree && task.treeId !== null && taskClosedLabel(task) === null ? task.treeId : null;
  const needsInput = task.state === "needs_input";
  const destination = useSessionDestination()(task);
  // Stage no longer follows a session an agent run took over: no door to it from the row.
  const appLink = sessionUnfollowed(task) ? null : destination;
  const { kindName, descriptor } = useHarnesses();
  // Completed here a moment ago: the row stays in place with a completed chip and Undo (Dashboard linger).
  const justCompleted = useCompletionLinger().lingering.has(task.id);
  const autoMeta = autoCompletedMeta(task.completionProvenance, descriptor(task.harness));
  // A completed task's session that went on after completion: neutral meta, never a second status.
  const activity = sessionActivityMeta(task);
  const review = !justCompleted && task.acceptanceId === null && task.closedAt === null && task.state === "done";
  // Completed or closed: when, and who did it (the provenance line).
  const outcome = task.status === "completed" || task.status === "closed" ? task.status : null;
  const outcomeTime = outcomeAt(task);
  const provenance = outcomeProvenance(task);
  const quick = useQuickComplete(task);
  const undo = useUndoComplete(task);
  const confirming = review ? quick.confirm : null;
  const rowError = review ? quick.error : justCompleted ? undo.error : null;
  // A request Stage can answer leads the row; the harness's own Open steps back to secondary and the resume command goes
  // (task detail keeps it). Otherwise a waiting row's resume command is a line under the title.
  const { requests } = useSessionRequests({ taskId: task.id, connectionId: task.connectionId, needsInput, agentRun });
  const answer = useRowRequest(task.id, requests);
  const session = rowSessionAction(appLink, task, { needsInput: needsInput && answer.action === null, hidden: justCompleted || confirming !== null });
  const open = session?.kind === "open" ? session : null;
  const resume = session?.kind === "resume" ? session.command : null;
  const hasActions = justCompleted || review || showStart || agentRun || open !== null || answer.action !== null;
  // Phone keeps the row's primary action only: a secondary Open in {harness} waits on task detail.
  const phoneOpen = open !== null && open.primary;
  const phoneActions = justCompleted || review || showStart || agentRun || phoneOpen || answer.action !== null;
  // An agent-run row previews its latest note (its progress) in place of a session reply.
  const notes = task.agentRun !== null;
  const preview = notes ? agentNotePreview(task) : task.lastWordPreview;
  // Phone's reply line: the approval summary, else the reply while it needs input, else an agent run's latest note.
  const phoneRequest = answer.action?.kind === "inline";
  const phonePreview = preview !== null && (needsInput || (notes && task.acceptanceId === null));
  const phoneLine = phoneRequest || phonePreview;
  // Full-width lines under the title start at the title column.
  const underTitle = showProject ? "md:col-span-2 md:col-start-3" : "md:col-span-2 md:col-start-2";
  const state = useNodeState(task);
  const sep = <span aria-hidden>{" · "}</span>;
  // Phone: a task blocked on its needs says what it waits on in place of its state and age.
  const [firstNeed] = task.needs;
  const blockedOn = outcome === null && isWaiting(task) && firstNeed !== undefined ? `blocked on #${firstNeed}${task.needs.length > 1 ? ` +${task.needs.length - 1}` : ""}` : null;
  const treeTitle = treeLink === null ? "" : `In tree: ${task.treeTitle ?? treeLink}. Open it with this task selected`;

  return (
    <div
      className={cx("group/row", taskRowGrid(showProject), needEdgeClass(needsInput))}
    >
      <div className="order-2 flex flex-col items-start gap-0.5 justify-self-end max-md:hidden md:order-1 md:justify-self-start">
        <NodeChip task={task} />
        <StatusTag tag={state.tag} />
      </div>

      {showProject ? <ProjectCell projectId={task.projectId} title={task.projectTitle} /> : null}

      <div className={cx("order-1 min-w-0 md:order-2", phoneLine && "max-md:col-span-2")}>
        <div className="max-md:truncate">
          <IdTag id={task.id} title={`Task #${task.id}`} className="mr-1.5" />
          <TextLink
            to={needsInput ? taskSessionPath(task.id) : taskPath(task.id)}
            className={cx("text-body font-medium break-words max-md:after:absolute max-md:after:inset-0", task.status === "closed" && "text-muted")}
          >
            {task.title}
          </TextLink>
        </div>
        {/* Phone line two, cut at the end: state and time (or what blocks it), project, a tree glyph for members. */}
        <p className="truncate font-mono text-meta text-muted tabular md:hidden">
          <StateLead tone={state.tone} hollow={state.hollow} live={state.live}>
            {outcome !== null && outcomeTime !== null ? (
              <span title={dateTime(outcomeTime)}>
                {outcome} {relativeTime(outcomeTime)}
              </span>
            ) : blockedOn !== null ? (
              <span title={`Ready after user completion of ${waitTarget(task)}`}>{blockedOn}</span>
            ) : (
              <span title={dateTime(since)}>
                {state.label} {age(since)}
              </span>
            )}
          </StateLead>
          {state.tag === null || blockedOn !== null ? null : (
            <>
              {sep}
              <StatusTag tag={state.tag} />
            </>
          )}
          {sep}
          <TextLink to={`/projects/${task.projectId}`} variant="rest" className="relative z-[2] text-fg">
            {task.projectTitle}
          </TextLink>
          {treeLink === null ? null : (
            <>
              {sep}
              <TextLink
                to={treeTaskPath(treeLink, task.id)}
                variant="rest"
                title={treeTitle}
                aria-label={treeTitle}
                className="relative z-[2] inline-block align-[-2px] text-fg before:absolute before:-inset-2"
              >
                <IconTree />
              </TextLink>
            </>
          )}
        </p>
        {/* Phone line three, laptop line two: how and where it runs (a scoped laptop list leads with the project). */}
        <p className="mt-0.5 truncate font-mono text-meta text-muted">
          {showProject ? null : (
            <span className="max-md:hidden">
              <TextLink to={`/projects/${task.projectId}`} variant="rest" className="relative z-[2] text-fg">
                {task.projectTitle}
              </TextLink>
              {sep}
            </span>
          )}
          <TaskRunLine task={task} />
        </p>
        {/* Laptop line three, cut at the end: when, the row chip, flags, then the tree with the rest of the width. */}
        <div className="mt-0.5 flex min-w-0 items-center gap-x-2.5 overflow-hidden font-mono text-meta whitespace-nowrap text-muted max-md:hidden">
          {outcome !== null && outcomeTime !== null ? (
            <CompletedMeta outcome={outcome} at={outcomeTime} via={outcome === "completed" ? autoMeta : null} runStartedAt={task.runStartedAt} runEndedAt={task.runEndedAt} />
          ) : (
            <RelTime at={since} className="tabular" />
          )}
          {chip === null ? null : (
            <TextLink to={chip.to} variant="rest" title={chip.title} className="inline-flex items-center gap-1 text-fg tabular">
              {chip.icon}
              {chip.label}
            </TextLink>
          )}
          <OutcomeProvenance line={provenance} />
          {activity === null ? null : <span title="The session continued after completion. The accepted result stays.">{activity}</span>}
          {heldForReview(task) ? <ReviewRequiredMark /> : null}
          {task.runBy === "agent" && outcome === null ? (
            <span title={task.treeId === null ? "Run by agent: Stage never starts it on its own" : "Its tree is run by agent: Stage never starts it on its own"}>run by agent</span>
          ) : null}
          {treeLink === null ? null : (
            <TextLink to={treeTaskPath(treeLink, task.id)} variant="rest" title={treeTitle} className="inline-flex min-w-0 items-center gap-1 text-fg">
              <IconTree />
              <span className="min-w-0 truncate">{task.treeTitle ?? `tree ${treeLink}`}</span>
            </TextLink>
          )}
        </div>
        <AgentRunLine task={task} className="mt-0.5 max-md:hidden" />
        <RowRequestLine action={answer.action} className="mt-1 max-md:hidden" />
        <LastWordLine state={task.state} preview={preview} anyState={notes && task.acceptanceId === null} className="mt-1 hidden md:block" />
      </div>

      {phoneLine ? (
        <div className="order-3 min-w-0 md:hidden">
          {phoneRequest ? (
            <RowRequestLine action={answer.action} />
          ) : (
            <LastWordLine state={task.state} preview={preview} anyState />
          )}
        </div>
      ) : null}

      <div
        className={cx(
          "relative z-[2] order-4 col-span-2 flex-wrap items-center gap-1.5 md:col-span-1 md:flex md:justify-end",
          hasActions ? "flex" : "hidden",
          // Phone: beside the title block, or beside the reply line under it; a pending Complete takes the full row.
          confirming !== null ? "max-md:justify-end" : cx("max-md:col-span-1 max-md:justify-end", !phoneLine && "max-md:order-2"),
          !phoneActions && "max-md:hidden",
        )}
      >
        {justCompleted ? (
          <>
            <Chip tone="ok">completed</Chip>
            <Button small variant="ghost" busy={undo.isPending} onClick={() => undo.mutate()}>
              Undo
            </Button>
          </>
        ) : confirming !== null ? (
          <>
            <Meta className="tabular">{confirming.starts}</Meta>
            <Button small variant="primary" busy={quick.busy} onClick={confirming.submit}>
              Complete
            </Button>
            <Button small variant="ghost" disabled={quick.busy} onClick={confirming.cancel}>
              Cancel
            </Button>
          </>
        ) : review ? (
          <>
            <Button small variant="primary" busy={quick.busy} onClick={quick.start}>
              Complete
            </Button>
            <span className="contents max-md:hidden">
              <CompletionButton task={task} review />
            </span>
          </>
        ) : null}
        {showStart ? (
          <BlockedReason reason={block?.reason} machine={block?.machine}>
            <Button small variant="primary" busy={start.isPending} disabled={block !== null} onClick={() => start.mutate()}>
              {task.state !== "backlog" ? "Restart" : "Start"}
            </Button>
          </BlockedReason>
        ) : null}
        {agentRun ? (
          // Phone: an agent run waiting on the user leads with its answer; Release waits on task detail.
          <Button small busy={release.isPending} title={releaseTitle(task)} onClick={() => release.mutate()} {...(answer.action === null ? {} : { className: "max-md:hidden" })}>
            Release
          </Button>
        ) : null}
        <RowRequestControls action={answer.action} taskId={task.id} busy={answer.busy} onRespond={answer.onRespond} />
        {open === null ? null : (
          <SessionActionButton
            action={open}
            name={kindName(task.harness)}
            small
            variant={open.primary ? "primary" : "secondary"}
            iconOnly={!open.primary}
            connectionId={task.connectionId}
            {...(phoneOpen ? {} : { className: "max-md:hidden" })}
          />
        )}
        <RowCopyLink subject={{ kind: "task", id: task.id }} />
      </div>

      {resume === null ? null : <ResumeCommand command={resume} connectionId={task.connectionId} className={cx("order-5 col-span-2 max-md:hidden", underTitle)} />}

      {/* Phone: why Start is disabled, under the row so the reason never squeezes the title. */}
      {showStart && block !== null ? <Hint className="order-5 col-span-2 md:hidden"><MachineText text={block.reason} machine={block.machine} /></Hint> : null}

      {task.lastError === null ? null : (
        <InlineError truncate className={cx("order-5 col-span-2", underTitle)}>
          {task.lastError}
        </InlineError>
      )}
      {(start.error ?? release.error) === null ? null : (
        <div className={cx("order-6 col-span-2", underTitle)}>
          <ErrorText error={start.error ?? release.error} />
        </div>
      )}
      {answer.error === null ? null : (
        <div className={cx("order-6 col-span-2", underTitle)}>
          <ErrorText error={answer.error} />
        </div>
      )}
      {rowError === null ? null : (
        <div className={cx("order-6 col-span-2", underTitle)}>
          <ErrorText error={rowError} />
        </div>
      )}
    </div>
  );
}

/** Completed group: tasks and trees in one list (already ordered by completion time). */
export function CompletedRows({ items, emptyText, showProject = true }: { items: CompletedItem[]; emptyText: string; showProject?: boolean }) {
  if (items.length === 0) return <EmptyState inset>{emptyText}</EmptyState>;
  return (
    <RowList>
      {items.map((item) => (
        <Row key={item.kind === "task" ? `task-${item.task.id}` : `tree-${item.tree.id}`} bare>
          {item.kind === "task" ? (
            <TaskRow task={item.task} showProject={showProject} />
          ) : (
            <TreeRow tree={item.tree} />
          )}
        </Row>
      ))}
    </RowList>
  );
}

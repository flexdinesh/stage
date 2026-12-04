import type { ReactNode } from "react";
import { Link } from "react-router";
import { useHarnesses, useSessionRequests } from "../api/queries.ts";
import { rowSessionAction } from "../lib/harnesses.ts";
import type { Task } from "../api/types.ts";
import { dateTime, duration, relativeTime } from "../lib/format.ts";
import type { CompletedItem } from "../lib/completed.ts";
import { canStart, heldForReview, isWaiting, sessionActivityMeta, waitTarget } from "../lib/tasks.ts";
import { ReviewRequiredMark } from "./StateBadge.tsx";
import { TaskRunLine } from "./TaskRunLine.tsx";
import { taskClosedLabel, treeTaskPath } from "../lib/trees.ts";
import { IconChainLink, IconRepeat, IconTree } from "./icons.tsx";
import { CompletionButton } from "./Completion.tsx";
import { useCompletionLinger, useQuickComplete, useUndoComplete } from "./QuickComplete.tsx";
import { LastWordLine } from "./LastWord.tsx";
import { taskPath, taskSessionPath } from "../lib/taskSession.ts";
import { autoCompletedMeta } from "../lib/completion.ts";
import { BlockedReason, useStartTask } from "./LaunchGate.tsx";
import { NodeChip } from "./trees/TreeNode.tsx";
import { Button, Chip, EmptyState, ErrorText, IdTag, InlineError, Meta, RelTime, Row, RowList, SkeletonBar, TextLink, cx, needEdgeClass } from "./ui.tsx";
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

/** "completed 3h ago" (exact time on hover), provenance when inferred, then "ran 35m" when the run span is known. */
function CompletedMeta({
  completedAt,
  via,
  runStartedAt,
  runEndedAt,
}: {
  completedAt: string;
  via: string | null;
  runStartedAt: string | null;
  runEndedAt: string | null;
}) {
  const ran = duration(runStartedAt, runEndedAt);
  return (
    <>
      <span title={`Completed ${dateTime(completedAt)}`} className="tabular">
        completed {relativeTime(completedAt)}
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
 * The row's one chip: closed rows lead with "archived" / "tree done" / "tree archived"; then "needs #3 #5" while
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
/** Task row grid (laptop columns: chip, project, title, actions, copy), shared with its skeleton. */
function taskRowGrid(showProject: boolean): string {
  return cx(
    "grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2.5 gap-y-1.5 px-3 py-row md:gap-x-3.5",
    showProject ? "md:grid-cols-[118px_150px_minmax(0,1fr)_auto_auto]" : "md:grid-cols-[118px_minmax(0,1fr)_auto_auto]",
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
            <div className="order-2 justify-self-end md:order-1 md:justify-self-start">
              <SkeletonBar className="h-[22px] w-20" />
            </div>
            {showProject ? (
              <div className="hidden md:order-2 md:block">
                <SkeletonBar className="h-3 w-16" />
              </div>
            ) : null}
            <div className="order-1 flex min-w-0 flex-col gap-1.5 py-0.5 md:order-2">
              {showProject ? <SkeletonBar className="h-3 w-16 md:hidden" /> : null}
              <SkeletonBar className={cx("h-4", TITLE_WIDTHS[i % TITLE_WIDTHS.length])} />
              <SkeletonBar className="h-3 w-56 max-w-full" />
              <SkeletonBar className="hidden h-3 w-4/5 md:block" />
            </div>
            <div className="order-4 col-span-2 flex md:col-span-1 md:justify-end">
              <SkeletonBar className="h-control-sm w-24" />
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
  const review = !justCompleted && task.acceptanceId === null && task.state === "done";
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
  // An agent-run row previews its latest note (its progress) in place of a session reply.
  const notes = task.agentRun !== null;
  const preview = notes ? agentNotePreview(task) : task.lastWordPreview;
  // Full-width lines under the title start at the title column.
  const underTitle = showProject ? "md:col-span-3 md:col-start-3" : "md:col-span-3 md:col-start-2";

  return (
    <div
      className={cx("group/row", taskRowGrid(showProject), needEdgeClass(needsInput))}
    >
      <div className="order-2 justify-self-end md:order-1 md:justify-self-start">
        <NodeChip task={task} />
      </div>

      {showProject ? <ProjectCell projectId={task.projectId} title={task.projectTitle} /> : null}

      <div className="order-1 min-w-0 md:order-2">
        {showProject ? (
          <ProjectName projectId={task.projectId} title={task.projectTitle} className="mb-0.5 block break-words md:hidden" />
        ) : null}
        <IdTag id={task.id} title={`Task #${task.id}`} className="mr-1.5" />
        <TextLink to={needsInput ? taskSessionPath(task.id) : taskPath(task.id)} className="text-body font-medium break-words">
          {task.title}
        </TextLink>
        <div className="mt-0.5 flex flex-wrap gap-x-2.5 gap-y-0.5 font-mono text-meta text-muted">
          {showProject ? null : (
            <TextLink to={`/projects/${task.projectId}`} variant="muted">
              {task.projectTitle}
            </TextLink>
          )}
          <TaskRunLine task={task} />
          {task.completedAt !== null ? (
            <CompletedMeta completedAt={task.completedAt} via={autoMeta} runStartedAt={task.runStartedAt} runEndedAt={task.runEndedAt} />
          ) : (
            <RelTime at={since} className="tabular" />
          )}
          {activity === null ? null : <span title="The session continued after completion. The accepted result stays.">{activity}</span>}
          {heldForReview(task) ? <ReviewRequiredMark /> : null}
          {treeLink === null ? null : (
            <TextLink
              to={treeTaskPath(treeLink, task.id)}
              variant="rest"
              title={`In tree: ${task.treeTitle ?? treeLink}. Open it with this task selected`}
              className="inline-flex min-w-0 items-center gap-1 text-fg"
            >
              <IconTree />
              <span className="max-w-[26ch] truncate">{task.treeTitle ?? `tree ${treeLink}`}</span>
            </TextLink>
          )}
          {task.runBy === "agent" && task.acceptanceId === null ? (
            <span title={task.treeId === null ? "Run by agent: Stage never starts it on its own" : "Its tree is run by agent: Stage never starts it on its own"}>run by agent</span>
          ) : null}
          {chip === null ? null : (
            <TextLink to={chip.to} variant="muted" title={chip.title} className="inline-flex items-center gap-1 tabular md:hidden">
              {chip.icon}
              <span className="max-w-[24ch] truncate">{chip.label}</span>
            </TextLink>
          )}
        </div>
        <AgentRunLine task={task} className="mt-0.5" />
        <RowRequestLine action={answer.action} className="mt-1" />
        <LastWordLine state={task.state} preview={preview} anyState={notes && task.acceptanceId === null} className="mt-1 hidden md:block" />
      </div>

      <LastWordLine state={task.state} preview={preview} anyState={notes && task.acceptanceId === null} className="order-3 col-span-2 md:hidden" />

      <div className="hidden md:order-3 md:block">
        {chip === null ? null : (
          <Link to={chip.to} title={chip.title} className="hover:opacity-80">
            <Chip tone="plain" className="max-w-[22ch] tabular">
              {chip.icon}
              <span className="min-w-0 truncate">{chip.label}</span>
            </Chip>
          </Link>
        )}
      </div>

      <div className={cx("order-4 col-span-2 flex-wrap items-center gap-1.5 md:col-span-1 md:flex md:justify-end", hasActions ? "flex" : "hidden")}>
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
            <CompletionButton task={task} review />
          </>
        ) : null}
        {showStart ? (
          <BlockedReason reason={block?.reason} showOnPhone>
            <Button small variant="primary" busy={start.isPending} disabled={block !== null} onClick={() => start.mutate()}>
              {task.state !== "backlog" ? "Restart" : "Start"}
            </Button>
          </BlockedReason>
        ) : null}
        {agentRun ? (
          <Button small busy={release.isPending} title={releaseTitle(task)} onClick={() => release.mutate()}>
            Release
          </Button>
        ) : null}
        <RowRequestControls action={answer.action} taskId={task.id} busy={answer.busy} onRespond={answer.onRespond} />
        {open === null ? null : (
          <SessionActionButton action={open} name={kindName(task.harness)} small variant={open.primary ? "primary" : "secondary"} connectionId={task.connectionId} />
        )}
        <RowCopyLink subject={{ kind: "task", id: task.id, title: task.title }} />
      </div>

      {resume === null ? null : <ResumeCommand command={resume} connectionId={task.connectionId} className={cx("order-5 col-span-2", underTitle)} />}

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

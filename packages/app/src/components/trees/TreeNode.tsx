import { type ReactNode } from "react";
import { useHarnesses } from "../../api/queries.ts";
import type { Task } from "../../api/types.ts";
import { canStart, heldForReview, statusChips } from "../../lib/tasks.ts";
import { dateTime, duration } from "../../lib/format.ts";
import { inState } from "../../lib/trees.ts";
import { ReviewRequiredMark, statusChipView } from "../StateBadge.tsx";
import { AppButton, Button, Chip, IdTag, InlineError, Meta, TextButton, TextLink, cx, errorText, needEdgeClass } from "../ui.tsx";
import { CompletionButton } from "../Completion.tsx";
import { TaskRunLine } from "../TaskRunLine.tsx";
import { BlockedReason, useReadyBlocked, useStartTask } from "../LaunchGate.tsx";
import { useSessionDestination } from "../../lib/hostState.ts";
import { canFinishElsewhere, canHandToAgent, isAgentRun, releaseTitle, sessionUnfollowed } from "../../lib/agentRun.ts";
import { AgentRunLine, FinishedElsewhereButton, HandToAgentButton, useReleaseTask } from "../AgentRun.tsx";

const ids = (list: readonly number[]) => list.map((id) => `#${id}`).join(", ");

/**
 * The task's status chips (see `statusChips`). `className` styles an open task's chip (a completed one ignores it);
 * `groupClassName` lays out two chips (side by side by default).
 */
export function NodeChip({
  task,
  className,
  groupClassName,
}: {
  task: Pick<Task, "state" | "readiness" | "acceptanceId" | "connectionId" | "workspaceId">;
  className?: string | undefined;
  groupClassName?: string | undefined;
}) {
  // A ready task its connection cannot launch reads backlog.
  const blocked = useReadyBlocked(task);
  const chips = statusChips(task, { blocked }).map((c) => {
    const { label, tone } = statusChipView(c);
    return (
      <Chip key={c} tone={tone} dot className={task.acceptanceId === null ? className : undefined}>
        {label}
      </Chip>
    );
  });
  return chips.length === 1 ? <>{chips}</> : <span className={cx("inline-flex flex-wrap gap-1", groupClassName)}>{chips}</span>;
}

/** Needs that keep a task blocked (not accepted yet), and those among them that failed. */
export function pendingNeeds(task: Pick<Task, "needs">, byId: ReadonlyMap<number, Task>): { pending: number[]; failed: number[] } {
  const pending = task.needs.filter((id) => byId.get(id)?.acceptanceId == null);
  const failed = pending.filter((id) => {
    const s = byId.get(id)?.state;
    return s === "failed" || s === "interrupted" || s === "cancelled";
  });
  return { pending, failed };
}

/**
 * The node's one action: Release while agent-run > Open in T3 while it needs input > Review (a finished run to
 * complete; off with `review={false}` beside a State picker) > Start (ready; a blocked task cannot start) > Retry
 * (failed) > Open in T3 (not for a session an agent run took over). A done or archived tree offers no Start or Retry.
 * `secondary` (side panel) adds Hand to agent beside Start and Finished elsewhere.
 */
export function NodeAction({ task, className, review = true, secondary = false }: { task: Task; pending: readonly number[]; className?: string; review?: boolean; secondary?: boolean }) {
  const { kindName } = useHarnesses();
  const { start, block } = useStartTask(task);
  const release = useReleaseTask(task);
  const cls = cx("relative z-[2]", className);
  const error = errorText(start.error ?? release.error);
  const startable = canStart(task) && (task.treeStatus === null || task.treeStatus === "open");
  const destination = useSessionDestination()(task);
  const appLink = sessionUnfollowed(task) ? null : destination;
  let action: ReactNode = null;
  if (isAgentRun(task)) {
    action = (
      <Button small busy={release.isPending} title={releaseTitle(task)} onClick={() => release.mutate()} className={cls}>
        Release
      </Button>
    );
  } else if (task.state === "needs_input") {
    action =
      appLink === null ? null : (
        <AppButton small variant="primary" href={appLink} className={cls}>
          Open in {kindName(task.harness)}
        </AppButton>
      );
  } else if (review && task.acceptanceId === null && task.state === "done") {
    action = <CompletionButton task={task} review />;
  } else if (startable) {
    action = (
      <BlockedReason reason={block?.reason} className={cls} showOnPhone>
        <Button
          small
          variant={task.state === "backlog" ? "primary" : "secondary"}
          busy={start.isPending}
          disabled={block !== null}
          onClick={() => start.mutate()}
          className={cls}
        >
          {task.state === "backlog" ? "Start" : "Retry"}
        </Button>
      </BlockedReason>
    );
  } else if (appLink !== null) {
    action = (
      <AppButton small href={appLink} className={cls}>
        Open in {kindName(task.harness)}
      </AppButton>
    );
  }
  const extras = secondary && (canHandToAgent(task) || canFinishElsewhere(task)) ? (
    <>
      <HandToAgentButton task={task} small className={cls} />
      <FinishedElsewhereButton task={task} small className={cls} />
    </>
  ) : null;
  if (action === null && extras === null && error === null) return null;
  return (
    <div className="flex min-w-0 flex-col items-start gap-1">
      {extras === null ? action : <div className="flex flex-wrap items-center gap-1.5">{action}{extras}</div>}
      {error === null ? null : (
        <InlineError truncate className="relative z-[2] w-full">
          {error}
        </InlineError>
      )}
    </div>
  );
}

/**
 * One member as a graph list row: level (first row of a level only; wide list), state chips (stacked), `#id` and title
 * with project and run line (harness, model, choices) beneath, needs (failed ones red), time in state, one action. The
 * layout follows the list's width (`@container/tree` in TreeView), not the viewport, so the side panel narrowing it
 * never breaks a row: wide lists sit on the list's subgrid; narrow ones wrap like phone rows. Needs input takes the
 * yellow edge; the selected row an inset Ink outline. The title selects the row on lg+ (side panel) and opens the task
 * below lg.
 */
export function TreeNode({
  task,
  byId,
  level,
  firstOfLevel,
  endsLevel,
  selected,
  onSelect,
}: {
  task: Task;
  byId: ReadonlyMap<number, Task>;
  /** 0-based level. */
  level: number;
  firstOfLevel: boolean;
  /** The next row starts another level (stronger rule under this one). */
  endsLevel: boolean;
  selected: boolean;
  onSelect: (id: number) => void;
}) {
  const { pending, failed } = pendingNeeds(task, byId);
  const blocked = useReadyBlocked(task);
  const when = inState(task, undefined, { blocked });
  const ran = task.state === "done" ? duration(task.runStartedAt, task.runEndedAt) : null;
  const titleCls = "truncate text-ui font-medium after:absolute after:inset-0";
  const label = `#${task.id} ${task.title} · Project: ${task.projectTitle}`;
  return (
    <li
      data-node={task.id}
      className={cx(
        "relative flex flex-wrap items-center gap-x-2 gap-y-1.5 border-b px-3 py-2 last:border-b-0 @3xl/tree:col-span-6 @3xl/tree:grid @3xl/tree:min-h-[52px] @3xl/tree:grid-cols-subgrid @3xl/tree:gap-0 @3xl/tree:px-0 @3xl/tree:py-1.5",
        endsLevel ? "border-line-strong" : "border-line",
        needEdgeClass(task.state === "needs_input"),
        selected && "outline outline-1 -outline-offset-2 outline-fg",
      )}
    >
      <Meta small className="tabular @max-3xl/tree:hidden @3xl/tree:pl-3">{firstOfLevel ? `L${level + 1}` : null}</Meta>
      <span className="order-3 @3xl/tree:order-none @3xl/tree:px-2">
        {/* Two chips stack, so they never widen the State column for every row. */}
        <NodeChip
          task={task}
          className={task.state === "backlog" ? "border-dashed" : undefined}
          groupClassName="@3xl/tree:flex-col @3xl/tree:items-start"
        />
      </span>
      <span className="order-1 flex min-w-0 basis-full flex-col gap-0.5 @3xl/tree:order-none @3xl/tree:basis-auto @3xl/tree:px-2">
        <span className="flex min-w-0 items-baseline gap-1.5">
          <IdTag id={task.id} />
          <TextButton aria-label={label} aria-pressed={selected} onClick={() => onSelect(task.id)} className={cx(titleCls, "max-lg:hidden")}>
            {task.title}
          </TextButton>
          <TextLink to={`/tasks/${task.id}`} aria-label={label} className={cx(titleCls, "min-w-0 text-left lg:hidden")}>
            {task.title}
          </TextLink>
        </span>
        {/*
          One line with an ellipsis on a wide list (each part keeps its tooltip), wrapped on a narrow one. A wide row's
          height must not depend on the list's width: WebKit keeps a subgrid row's old height when the side panel
          narrows the list, so a line that wrapped there spilled past the row.
        */}
        <span className="block min-w-0 font-mono text-meta text-fg [overflow-wrap:anywhere] @3xl/tree:truncate">
          {task.projectTitle}{" "}
          <span aria-hidden className="text-muted">
            /
          </span>{" "}
          <TaskRunLine task={task} />
        </span>
        <AgentRunLine task={task} className="@3xl/tree:*:truncate" />
      </span>
      <Meta
        className="order-4 tabular @3xl/tree:order-none @3xl/tree:truncate @3xl/tree:px-2"
        {...(task.needs.length === 0 ? {} : { title: `needs ${ids(task.needs)}${failed.length > 0 ? ` · blocked by failed ${ids(failed)}` : ""}` })}
      >
        {task.needs.length === 0 ? (
          <span className="@max-3xl/tree:hidden">root</span>
        ) : (
          <>
            <span className="@3xl/tree:hidden">needs </span>
            {task.needs.map((id, i) => (
              <span key={id} className={cx(failed.includes(id) && "text-bad")}>
                {i === 0 ? "" : " "}#{id}
              </span>
            ))}
          </>
        )}
      </Meta>
      <span
        className={cx(
          "order-5 font-mono text-meta tabular @3xl/tree:order-none @3xl/tree:px-2 @3xl/tree:text-right",
          task.state === "needs_input" ? "text-need-fg" : "text-fg",
        )}
        title={`${dateTime(when.at)}${ran === null ? "" : ` · ran ${ran}`}`}
      >
        {when.text}
        {heldForReview(task) ? <ReviewRequiredMark className="block" /> : null}
      </span>
      <span className="order-6 ml-auto flex justify-end @3xl/tree:order-none @3xl/tree:ml-0 @3xl/tree:pr-3 @3xl/tree:pl-2">
        <NodeAction task={task} pending={pending} />
      </span>
    </li>
  );
}

import { type ReactNode } from "react";
import { Link } from "react-router";
import { useHarnesses, useSessionRequests } from "../../api/queries.ts";
import type { Task } from "../../api/types.ts";
import { autoStartProblem, launchProblem, waitsForMachine } from "../../lib/launch.ts";
import { canResume, canStart, heldForReview, isHalted, isLive, isPaused, notStarted, outcomeProvenance, statusChip, statusTag, type StatusChip } from "../../lib/tasks.ts";
import { dateTime, duration } from "../../lib/format.ts";
import { inState, memberLeadText } from "../../lib/trees.ts";
import { OutcomeProvenance, ReviewRequiredMark, StatusTag, statusChipView } from "../StateBadge.tsx";
import { IconOpen } from "../icons.tsx";
import { KindTitleLine, underKindClass } from "../KindMark.tsx";
import { AppButton, AppIconButton, Button, Chip, Hint, IdTag, InlineError, Marker, Meta, TextButton, TextLink, buttonClass, cx, errorText, rowHoverClass, rowLiftClass, rowTargetClass, rowTipClass, toneClass, type ChipTone } from "../ui.tsx";
import { CompletionButton } from "../Completion.tsx";
import { ProjectLabel } from "../ProjectLabel.tsx";
import { TaskRunTarget } from "../RunTarget.tsx";
import { BlockedReason, useLaunchGate, useReadyBlocked, useStartTask } from "../LaunchGate.tsx";
import { useSessionDestination } from "../../lib/hostState.ts";
import { isAgentRun, releaseTitle, sessionUnfollowed } from "../../lib/agentRun.ts";
import { canInteractLive, canReadLive } from "../../lib/liveAccess.ts";
import { requestsPath } from "../../lib/taskSession.ts";
import { useActiveTeam } from "../access/SessionContext.ts";
import { AgentRunLine, useReleaseTask } from "../AgentRun.tsx";
import { ResumeTaskButton } from "../Pause.tsx";
import { AnswerElsewhere } from "../SessionAction.tsx";

const ids = (list: readonly number[]) => list.map((id) => `#${id}`).join(", ");

/** `#3 #5`, a failed need in red. */
function NeedIds({ needs, failed }: { needs: readonly number[]; failed: readonly number[] }) {
  return needs.map((id, i) => (
    <span key={id} className={cx(failed.includes(id) && "text-bad")}>
      {i === 0 ? "" : " "}#{id}
    </span>
  ));
}

type ChipTask = Pick<Task, "status" | "state" | "readiness" | "closedNeeds" | "connectionId" | "workspaceId" | "pause" | "treePaused" | "needs" | "runBy" | "runDiscardedAt">;

/**
 * The task's status chip, its label and tone, whether it has not started (a hollow marker), whether it runs now (a
 * live marker), whether it is paused (two bars), and the tag beside it (`statusTag`).
 */
export function useNodeState(task: ChipTask): {
  chip: StatusChip;
  label: string;
  tone: ChipTone;
  hollow: boolean;
  live: boolean;
  halted: boolean;
  blocked: boolean;
  tag: string | null;
} {
  // A ready task its connection cannot launch carries no "ready" tag.
  const blocked = useReadyBlocked(task);
  const chip = statusChip(task);
  return { chip, ...statusChipView(chip), hollow: notStarted(chip), live: isLive(chip), halted: isHalted(chip), blocked, tag: statusTag(task, { blocked }) };
}

/**
 * A phone row's state in place of its chip: the square marker (hollow while not started, `live` while it runs, `halted` while paused) and the
 * text in the state's text color, leading the row's meta line. The marker centers in a machine icon's width and gap, so
 * the state's text starts where the machine name on the run line below does. `ink`: ready to start, in ink on list rows.
 */
export function StateLead({ tone, hollow, live, halted = false, ink = false, children }: { tone: ChipTone; hollow: boolean; live: boolean; halted?: boolean; ink?: boolean; children: ReactNode }) {
  return (
    <span className={cx(toneClass(tone), "whitespace-nowrap text-(--cf)")}>
      <span className="mr-1 inline-flex w-[13px] justify-center align-[1px]">
        <Marker tone={tone} size="md" hollow={hollow} live={live} halted={halted} />
      </span>
      {ink ? <span className="text-fg">{children}</span> : children}
    </span>
  );
}

/**
 * The task's status chip (see `statusChip`). `className` styles an open task's chip (a finished one ignores it).
 * `tag` adds the tag beside it (see `statusTag`).
 */
export function NodeChip({ task, className, tag = false }: { task: ChipTask; className?: string | undefined; tag?: boolean }) {
  const state = useNodeState(task);
  const chip = (
    <Chip tone={state.tone} dot live={state.live} halted={state.halted} className={state.chip === "completed" || state.chip === "closed" ? undefined : className}>
      {state.label}
    </Chip>
  );
  if (!tag || state.tag === null) return chip;
  return (
    <span className="inline-flex flex-wrap items-center gap-x-1.5 gap-y-0.5">
      {chip}
      <StatusTag tag={state.tag} />
    </span>
  );
}

/** Needs that keep a task blocked (not accepted yet), and those among them that failed. */
export function pendingNeeds(task: Pick<Task, "needs">, byId: ReadonlyMap<number, Task>): { pending: number[]; failed: number[] } {
  const pending = task.needs.filter((id) => byId.get(id)?.acceptanceId == null);
  // A closed need never releases its dependents: it reads red like a failed one.
  const failed = pending.filter((id) => {
    const need = byId.get(id);
    return need !== undefined && (need.closedAt !== null || need.status === "failed");
  });
  return { pending, failed };
}

/** Whether the node's one action is Start or Retry: not an agent run, not waiting on the user or a review, open tree. */
function offersStart(task: Task, review: boolean): boolean {
  if (isAgentRun(task) || task.state === "needs_input" || task.closedAt !== null) return false;
  if (isPaused(task) || (review && task.acceptanceId === null && task.state === "done")) return false;
  return canStart(task) && (task.treeStatus === null || task.treeStatus === "open");
}

/**
 * The node's one action: Release while agent-run > Open in T3 while it needs input (off T3's machine: Answer when Stage
 * can answer it, else where to) > Resume (paused; its tree's Resume continues it in a paused tree) > Review (a finished run to complete; off with `review={false}` beside a State picker) >
 * Start (ready; a blocked task cannot start) > Retry (failed) > Open in T3 (not for a session an agent run took over). A
 * completed or closed tree offers no Start or Retry. In the side panel its State picker reports work finished elsewhere;
 * Copy for agent sits in Who runs it.
 */
export function NodeAction({
  task,
  className,
  review = true,
  reasonOnPhone = true,
  onReview,
}: {
  task: Task;
  pending: readonly number[];
  className?: string;
  review?: boolean;
  /** Review opened the Complete drawer. */
  onReview?: (() => void) | undefined;
  /** False leaves a disabled Start's reason to the caller below 768px (a narrow tree row prints it under the row). */
  reasonOnPhone?: boolean;
}) {
  const { kindName } = useHarnesses();
  const { start, begin, block } = useStartTask(task);
  const release = useReleaseTask(task);
  const cls = cx(rowLiftClass, className);
  const error = errorText(start.error ?? release.error);
  const startable = offersStart(task, review);
  const destination = useSessionDestination()(task);
  // Teams v1 (#908): no door to a run's session for anyone but its initiator.
  const teams = useActiveTeam() !== null;
  const live = canReadLive(task, teams);
  const appLink = sessionUnfollowed(task) || !live ? null : destination;
  let action: ReactNode = null;
  if (isAgentRun(task)) {
    action = (
      <Button small busy={release.isPending} title={releaseTitle(task)} onClick={() => release.mutate()} className={cls}>
        Release
      </Button>
    );
  } else if (task.state === "needs_input") {
    action =
      appLink !== null ? (
        <AppButton small variant="primary" href={appLink} className={cls}>
          Open in {kindName(task.harness)}
        </AppButton>
      ) : sessionUnfollowed(task) || !live ? null : (
        <NodeAnswer task={task} interact={canInteractLive(task, teams)} className={cls} />
      );
  } else if (isPaused(task)) {
    action = canResume(task) && canInteractLive(task, teams) ? <ResumeTaskButton task={task} small className={cls} /> : null;
  } else if (review && task.acceptanceId === null && task.closedAt === null && task.state === "done") {
    action = <CompletionButton task={task} review onOpen={onReview} />;
  } else if (startable) {
    action = (
      <BlockedReason reason={block?.reason} machine={block?.machine} className={cls} showOnPhone={reasonOnPhone && launchProblem(block) !== null}>
        <Button
          small
          variant={task.state === "backlog" ? "primary" : "secondary"}
          busy={start.isPending}
          disabled={block !== null}
          onClick={begin}
          className={cls}
        >
          {task.state === "backlog" ? "Start" : "Retry"}
        </Button>
      </BlockedReason>
    );
  } else if (appLink !== null) {
    action = <AppIconButton small href={appLink} label={`Open in ${kindName(task.harness)}`} icon={IconOpen} className={cls} />;
  }
  if (action === null && error === null) return null;
  return (
    <div className="flex min-w-0 flex-col items-start gap-1">
      {action}
      {error === null ? null : (
        <InlineError truncate className={cx(rowLiftClass, "w-full")}>
          {error}
        </InlineError>
      )}
    </div>
  );
}

/** A waiting node this device can't open: Answer on its Session tab when Stage can answer it, else where to. */
function NodeAnswer({ task, interact, className }: { task: Task; interact: boolean; className: string }) {
  const { requests, ready } = useSessionRequests({ taskId: interact ? task.id : null, connectionId: task.connectionId, needsInput: true, agentRun: false });
  if (!ready) return null;
  if (requests.length === 0) return <AnswerElsewhere connectionId={task.connectionId} machineClassName="@max-5xl/tree:hidden" className={className} />;
  return (
    <Link to={requestsPath(task.id)} className={cx(buttonClass("primary", true), className)}>
      {requests.length > 1 ? `Answer ${requests.length}` : "Answer"}
    </Link>
  );
}

/** A narrow row under its tree's row: the 12px row padding and the 22px indent, so its kind mark sits under the tree's title. */
export const nestedRowClass = "@max-3xl/tree:pl-8.5";

/**
 * One member as a graph list row: level (first row of a level only; wide list), state chips (stacked), `#id` and title
 * with project and run line (harness, model, choices) beneath, needs (failed ones red), time in state, one action. The
 * layout follows the list's width (`@container/tree` in TreeView), not the viewport, so the side panel narrowing it
 * never breaks a row: wide lists sit on the list's subgrid; narrow ones print two lines (title, then the state lead,
 * needs while blocked, project when `showProject`, run line) with the action right. Needs input turns the kind mark
 * yellow; the selected row an inset Ink outline. The title selects the row on lg+ (side panel) and opens the task below
 * lg; its hit area covers the row. Review (`onReview`) selects the row too, behind its Complete drawer.
 */
export function TreeNode({
  task,
  byId,
  level,
  firstOfLevel,
  endsLevel,
  selected,
  onSelect,
  onReview,
  showProject = true,
  nested = false,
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
  /** The row's Review opened its Complete drawer. */
  onReview?: ((id: number) => void) | undefined;
  /** Narrow rows name the project (a tree with members in several projects); wide rows always do. */
  showProject?: boolean;
  /** Under its tree's row in a list (see TreeView). */
  nested?: boolean;
}) {
  const { pending, failed } = pendingNeeds(task, byId);
  const state = useNodeState(task);
  const when = inState(task, undefined, { blocked: state.blocked });
  const gate = useLaunchGate();
  // A disabled Start's reason, printed under a narrow row rather than squeezing its title.
  const block = gate(task);
  const startReason = offersStart(task, true) ? (launchProblem(block)?.reason ?? null) : null;
  const autoStart = autoStartProblem(task, block);
  const ran = task.state === "done" ? duration(task.runStartedAt, task.runEndedAt) : null;
  // A closed member's title reads muted, never struck through.
  const titleCls = cx("truncate text-ui font-medium", task.status === "closed" && "text-muted");
  const label = `#${task.id} ${task.title} · Project: ${task.projectTitle}`;
  const whenTitle = `${dateTime(when.at)}${ran === null ? "" : ` · ran ${ran}`}`;
  const needsTitle = task.needs.length === 0 ? {} : { title: `needs ${ids(task.needs)}${failed.length > 0 ? ` · blocked by failed or closed ${ids(failed)}` : ""}` };
  const provenance = outcomeProvenance(task);
  const sep = (
    <span aria-hidden className="text-muted">
      {" · "}
    </span>
  );
  return (
    <li
      data-node={task.id}
      className={cx(
        "relative flex flex-wrap items-center gap-x-2 border-b px-3 py-2 last:border-b-0 @3xl/tree:col-span-6 @3xl/tree:grid @3xl/tree:min-h-[52px] @3xl/tree:grid-cols-subgrid @3xl/tree:gap-0 @3xl/tree:px-0 @3xl/tree:py-1.5",
        endsLevel ? "border-line-strong" : "border-line",
        rowHoverClass,
        nested && nestedRowClass,
        selected && "outline outline-1 -outline-offset-2 outline-fg",
      )}
    >
      <Meta small className="tabular @max-3xl/tree:hidden @3xl/tree:pl-3">{firstOfLevel ? `L${level + 1}` : null}</Meta>
      <span className={cx(rowTipClass, "flex flex-col items-start gap-0.5 @max-3xl/tree:hidden @3xl/tree:px-2")}>
        <NodeChip task={task} className={task.status === "backlog" ? "border-dashed border-line-strong" : undefined} />
        <StatusTag tag={state.tag} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5 @3xl/tree:px-2">
        <KindTitleLine kind="task" need={task.state === "needs_input"} className="flex items-baseline gap-1.5">
          <IdTag id={task.id} />
          <TextButton aria-label={label} aria-pressed={selected} onClick={() => onSelect(task.id)} data-row-target="" className={cx(titleCls, rowTargetClass, "max-lg:hidden")}>
            {task.title}
          </TextButton>
          <TextLink to={`/tasks/${task.id}`} aria-label={label} variant="row" className={cx(titleCls, "min-w-0 text-left lg:hidden")}>
            {task.title}
          </TextLink>
        </KindTitleLine>
        {/*
          One line with an ellipsis (each part keeps its tooltip). A wide row's height must not depend on the list's
          width: WebKit keeps a subgrid row's old height when the side panel narrows the list, so a line that wrapped
          there spilled past the row.
        */}
        <span className={cx(underKindClass, "block min-w-0 truncate font-mono text-meta text-fg")}>
          <span className="tabular @3xl/tree:hidden">
            <span title={whenTitle} className={rowTipClass}>
              <StateLead tone={state.tone} hollow={state.hollow} live={state.live} halted={state.halted}>
                {memberLeadText(state.chip, state.tag, when.text)}
              </StateLead>
            </span>
            {state.tag === "blocked" && task.needs.length > 0 ? (
              <>
                {sep}
                <span {...needsTitle} className={cx(rowTipClass, "text-muted")}>
                  needs <NeedIds needs={task.needs} failed={failed} />
                </span>
              </>
            ) : null}
            {state.tag !== null && (state.halted || task.pause != null) ? (
              <>
                {sep}
                <StatusTag tag={state.tag} />
              </>
            ) : null}
            {heldForReview(task) ? (
              <>
                {sep}
                <ReviewRequiredMark className={rowTipClass} />
              </>
            ) : null}
            {sep}
          </span>
          <span className={showProject ? undefined : "@max-3xl/tree:hidden"}>
            <ProjectLabel projects={[{ id: task.projectId, title: task.projectTitle }]} linkClassName={rowLiftClass} />
            {sep}
          </span>
          <TaskRunTarget task={task} className={rowTipClass} />
        </span>
        <AgentRunLine task={task} className={cx(rowLiftClass, underKindClass, "*:truncate @max-3xl/tree:hidden")} />
        <OutcomeProvenance line={provenance} className={cx(rowTipClass, underKindClass, "truncate")} />
        {autoStart === null ? null : waitsForMachine(task)
          ? <Meta className={cx(rowTipClass, underKindClass, "truncate")} title={autoStart}>{autoStart}</Meta>
          : <InlineError truncate className={cx(rowTipClass, underKindClass)}>{autoStart}</InlineError>}
      </span>
      <Meta className={cx(task.needs.length === 0 ? undefined : rowTipClass, "tabular @max-3xl/tree:hidden @3xl/tree:truncate @3xl/tree:px-2")} {...needsTitle}>
        {task.needs.length === 0 ? "root" : <NeedIds needs={task.needs} failed={failed} />}
      </Meta>
      <span
        className={cx(rowTipClass, "font-mono text-meta tabular @max-3xl/tree:hidden @3xl/tree:px-2 @3xl/tree:text-right", task.state === "needs_input" ? "text-need-fg" : "text-fg")}
        title={whenTitle}
      >
        {when.text}
        {heldForReview(task) ? <ReviewRequiredMark className="block" /> : null}
      </span>
      <span className="flex shrink-0 justify-end @3xl/tree:pr-3 @3xl/tree:pl-2">
        <NodeAction task={task} pending={pending} reasonOnPhone={false} onReview={onReview === undefined ? undefined : () => onReview(task.id)} />
      </span>
      {startReason === null ? null : <Hint className={cx(underKindClass, "mt-1 basis-full md:hidden @3xl/tree:hidden")}>{startReason}</Hint>}
    </li>
  );
}

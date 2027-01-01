import { Link } from "react-router";
import { useHarnesses, useSessionRequests } from "../api/queries.ts";
import { autoStartProblem, lastErrorText, launchProblem, waitsForMachine } from "../lib/launch.ts";
import { rowSessionAction } from "../lib/harnesses.ts";
import type { Task } from "../api/types.ts";
import { age, dateTime, duration } from "../lib/format.ts";
import { CLOSED_NEED_TITLE, canResume, canStart, closedNeedsText, heldForReview, isPaused, isWaiting, outcomeAt, outcomeProvenance, sessionActivityMeta, waitTarget } from "../lib/tasks.ts";
import { OutcomeProvenance, ReviewRequiredMark, StatusTag } from "./StateBadge.tsx";
import { ProjectLabel } from "./ProjectLabel.tsx";
import { TaskRunTarget } from "./RunTarget.tsx";
import { taskClosedLabel, treeTaskPath } from "../lib/trees.ts";
import { IconTree } from "./icons.tsx";
import { CompletionButton } from "./Completion.tsx";
import { useCompletionLinger, useQuickComplete, useUndoComplete } from "./QuickComplete.tsx";
import { LastWordLine } from "./LastWord.tsx";
import { useActiveTeam } from "./access/SessionContext.ts";
import { canInteractLive, canReadLive, rowPreview } from "../lib/liveAccess.ts";
import { reviewPath, taskPath, taskSessionPath } from "../lib/taskSession.ts";
import { autoCompletedMeta } from "../lib/completion.ts";
import { BlockedReason, useStartTask } from "./LaunchGate.tsx";
import { MachineText } from "./MachineText.tsx";
import { StateLead, useNodeState } from "./trees/TreeNode.tsx";
import { Button, EmptyState, ErrorText, Hint, InlineError, Meta, Row, RowList, TextLink, buttonClass, cx, rowLiftClass, rowTipClass, type ChipTone } from "./ui.tsx";
import { useSessionDestination } from "../lib/hostState.ts";
import { AnswerElsewhere, ResumeCommand, SessionActionButton } from "./SessionAction.tsx";
import { RowRequestControls, RowRequestLine, useRowRequest } from "./Requests.tsx";
import { RowCopyLink } from "./StageLinks.tsx";
import { ResumeTaskButton } from "./Pause.tsx";
import { WorkRow, slotClass, type RowItem } from "./WorkRow.tsx";
import { AgentRunLine, useReleaseTask } from "./AgentRun.tsx";
import { agentNotePreview, isAgentRun, releaseTitle, sessionUnfollowed } from "../lib/agentRun.ts";
import { PRIVATE_TITLE, privateWord } from "../lib/visibility.ts";

/** Standalone bordered task list. Inside a `Panel flush`, use `TaskRows` instead. */
export function TaskList({ tasks, emptyText = "No tasks." }: { tasks: Task[]; emptyText?: string }) {
  if (tasks.length === 0) return <EmptyState>{emptyText}</EmptyState>;
  return (
    <div className="overflow-clip rounded-panel border border-line bg-surface">
      <TaskRows tasks={tasks} emptyText={emptyText} />
    </div>
  );
}

/** Hairline-separated rows with no outer border (for `Panel flush`). Empty renders a padded hint line. */
export function TaskRows({
  tasks,
  emptyText = "No tasks.",
  showTree = false,
}: {
  tasks: Task[];
  emptyText?: string;
  /** Tree members name their tree in the meta line, linking it with the task selected. */
  showTree?: boolean;
}) {
  if (tasks.length === 0) return <EmptyState inset>{emptyText}</EmptyState>;
  return (
    <RowList>
      {tasks.map((t) => (
        <Row key={t.id} bare>
          <TaskRow task={t} showTree={showTree} />
        </Row>
      ))}
    </RowList>
  );
}

/** Where a task came from, on its place line: the schedule that spawned it, else the agent session that created it. */
function originItem(task: Task): RowItem {
  if (task.scheduleId !== null)
    return {
      key: "origin",
      wide: true,
      node: (
        <TextLink to={`/schedules/${task.scheduleId}`} variant="muted" title={`Started by schedule: ${task.scheduleTitle ?? `#${task.scheduleId}`}`} className={rowLiftClass}>
          from schedule
        </TextLink>
      ),
    };
  if (task.originSession)
    return {
      key: "origin",
      wide: true,
      node: <span title={`Created by session ${task.originSessionTitle ?? task.originSession.externalSessionId}`} className={rowTipClass}>by agent</span>,
    };
  return null;
}

/** The finished label a row adds to its state: "archived", or its tree's outcome, linked to the tree. */
function closedItem(task: Task): RowItem {
  const label = taskClosedLabel(task);
  if (label === null) return null;
  return {
    key: "finished",
    // Phone keeps "archived": the All view is the only place to find archived unfinished work.
    wide: task.archivedAt === null,
    node: task.archivedAt !== null || task.treeId === null ? (
      <span title={`Archived ${dateTime(task.archivedAt ?? "")}`} className={rowTipClass}>{label}</span>
    ) : (
      <TextLink to={`/trees/${task.treeId}`} variant="muted" title={`In ${label}: ${task.treeTitle ?? task.treeId}`} className={rowLiftClass}>{label}</TextLink>
    ),
  };
}

/** A task in a list, on the shared work row. Waiting tasks get no Start here (Start now, which unlinks, lives on task detail). */
export function TaskRow({
  task,
  showTree = false,
  hideStart = false,
}: {
  task: Task;
  showTree?: boolean;
  /** The Start lives elsewhere (a chain head's Start chain). */
  hideStart?: boolean;
}) {
  const { start, begin, block } = useStartTask(task);
  const problem = launchProblem(block);
  const autoStart = autoStartProblem(task, block);
  const release = useReleaseTask(task);
  const agentRun = isAgentRun(task);
  const since = task.launchedAt ?? task.createdAt;
  const teams = useActiveTeam() !== null;
  const paused = isPaused(task);
  const resumable = canResume(task) && canInteractLive(task, teams);
  const showStart = !hideStart && !paused && canStart(task) && !isWaiting(task);
  // A finished tree's label (`closedItem`) already links it.
  const treeLink = showTree && task.treeId !== null && taskClosedLabel(task) === null ? task.treeId : null;
  const privateReview = canInteractLive(task, teams) ? task.reviewId : undefined;
  const needsInput = task.state === "needs_input";
  const destination = useSessionDestination()(task);
  // Teams v1 (#908): only the run's initiator reads or answers its session from a row; an agent run's questions follow the task.
  const live = agentRun || canReadLive(task, teams);
  // Stage no longer follows a session an agent run took over: no door to it from the row.
  const appLink = sessionUnfollowed(task) || !live ? null : destination;
  const { kindName, descriptor } = useHarnesses();
  // Completed here a moment ago: the row stays in place, reading completed, with Undo (Dashboard linger).
  const justCompleted = useCompletionLinger().lingering.has(task.id);
  const autoMeta = autoCompletedMeta(task.completionProvenance, descriptor(task.harness));
  // A completed task's session that went on after completion: neutral meta, never a second status.
  const activity = sessionActivityMeta(task);
  const review = !justCompleted && !paused && task.acceptanceId === null && task.closedAt === null && task.state === "done";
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
  const { requests, ready } = useSessionRequests({ taskId: agentRun || canInteractLive(task, teams) ? task.id : null, connectionId: task.connectionId, needsInput, agentRun });
  const answer = useRowRequest(task.id, requests);
  const session = rowSessionAction(appLink, task, { needsInput: needsInput && answer.action === null, hidden: justCompleted || confirming !== null });
  const open = session?.kind === "open" ? session : null;
  const resume = session?.kind === "resume" ? session.command : null;
  // Neither Stage nor this device can answer it: the row says where to.
  const elsewhere = needsInput && ready && answer.action === null && session === null && !justCompleted && !agentRun && live && !sessionUnfollowed(task);
  // Phone keeps the row's primary action only: a secondary Open in {harness} waits on task detail.
  const phoneOpen = open !== null && open.primary;
  const phoneActions = !!privateReview || justCompleted || review || showStart || resumable || agentRun || phoneOpen || answer.action !== null;
  // An agent-run row previews its latest note (its progress) in place of a session reply.
  const notes = task.agentRun !== null;
  const preview = notes ? agentNotePreview(task) : rowPreview(task, teams);
  // Phone's reply line: the approval summary, else the reply while it needs input, else an agent run's latest note.
  const phoneRequest = answer.action?.kind === "inline";
  const phonePreview = preview !== null && (needsInput || (notes && task.acceptanceId === null));
  const state = useNodeState(task);
  // What a task is blocked on: the needs it waits for.
  const [firstNeed] = task.needs;
  const blockedOn = outcome === null && isWaiting(task) && firstNeed !== undefined ? firstNeed : null;
  const ran = outcome !== null || review || task.status === "failed" ? duration(task.runStartedAt, task.runEndedAt) : null;
  // Unstarted work leads with what it can do: "ready" or "blocked" says more than "backlog".
  const unstarted = state.chip === "backlog";
  const lead: { label: string; tone: ChipTone; hollow: boolean; live: boolean; halted?: boolean } = justCompleted
    ? { label: "completed", tone: "ok", hollow: false, live: false }
    : unstarted && (blockedOn !== null || task.closedNeeds.length > 0) ? { ...state, label: "blocked" }
    : unstarted && state.tag !== null ? { ...state, label: state.tag, hollow: state.tag !== "ready" }
    : state;
  const tag = unstarted ? null : state.tag;
  const at = outcome !== null && outcomeTime !== null ? outcomeTime : since;
  const treeTitle = treeLink === null ? "" : `In tree: ${task.treeTitle ?? treeLink}. Open it with this task selected`;
  const privateMark = privateWord(task, teams);

  const place: RowItem[] = [
    // Private leads the project: the line is cut at its end, and the project name is what can give way.
    privateMark === null ? null : { key: "private", node: <span title={PRIVATE_TITLE} className={rowTipClass}>{privateMark}</span> },
    { key: "project", node: <ProjectLabel projects={[{ id: task.projectId, title: task.projectTitle }]} linkClassName={rowLiftClass} /> },
    treeLink === null ? null : {
      key: "tree",
      node: (
        <TextLink to={treeTaskPath(treeLink, task.id)} variant="muted" title={treeTitle} className={rowLiftClass}>
          <span className="mr-1 inline-flex align-[-1.5px]"><IconTree size={12} /></span>
          {task.treeTitle ?? `tree ${treeLink}`}
        </TextLink>
      ),
    },
    originItem(task),
  ];

  const details: RowItem[] = [
    tag === null ? null : { key: "tag", node: <StatusTag tag={tag} /> },
    unstarted && task.closedNeeds.length > 0 ? {
      key: "needs",
      node: <span title={CLOSED_NEED_TITLE} className={rowTipClass}>{closedNeedsText(task.closedNeeds)}</span>,
    } : blockedOn === null ? null : {
      key: "needs",
      node: (
        <TextLink to={`/tasks/${blockedOn}`} variant="muted" title={`Ready after user completion of ${waitTarget(task)}`} className={rowTipClass}>
          on #{blockedOn}
          {task.needs.length > 1 ? ` +${task.needs.length - 1}` : null}
        </TextLink>
      ),
    },
    ran === null ? null : { key: "ran", node: <span title={`Ran ${dateTime(task.runStartedAt)} to ${dateTime(task.runEndedAt)}`} className={rowTipClass}>ran {ran}</span> },
    closedItem(task),
    outcome !== "completed" || autoMeta === null ? null : { key: "auto", wide: true, node: autoMeta },
    // "tree closed" already says how a task closed with its tree went.
    provenance === null || (task.closedWithTree && taskClosedLabel(task) !== null) ? null : { key: "provenance", wide: true, node: <OutcomeProvenance line={provenance} className={rowTipClass} /> },
    activity === null ? null : { key: "activity", wide: true, node: <span title="The session continued after completion. The accepted result stays." className={rowTipClass}>{activity}</span> },
    heldForReview(task) ? { key: "review", wide: true, node: <ReviewRequiredMark className={rowTipClass} /> } : null,
    task.runBy === "agent" && outcome === null ? {
      key: "runBy",
      wide: true,
      node: <span className={rowTipClass} title={task.treeId === null ? "Run by agent: Stage never starts it on its own" : "Its tree is run by agent: Stage never starts it on its own"}>run by agent</span>,
    } : null,
  ];

  // An answer or the harness's own Open leads an agent run's Release, which then waits on task detail on phone.
  const openLeads = open !== null && open.primary && answer.action === null && !review;
  const releaseLeads = agentRun && answer.action === null && !openLeads;
  const releaseButton = agentRun ? (
    <Button small busy={release.isPending} title={releaseTitle(task)} onClick={() => release.mutate()} className={releaseLeads ? slotClass : "max-md:hidden"}>
      Release
    </Button>
  ) : null;
  // One main action, most pressing first; whatever else the row offers goes left of it.
  const main = justCompleted ? (
    <Button small variant="ghost" busy={undo.isPending} onClick={() => undo.mutate()} className={slotClass}>
      Undo
    </Button>
  ) : confirming !== null ? (
    // Cancel takes the slot: a second press where Complete was never starts the dependents.
    <Button small variant="ghost" disabled={quick.busy} onClick={confirming.cancel} className={slotClass}>
      Cancel
    </Button>
  ) : review ? (
    <Button small variant="primary" busy={quick.busy} onClick={quick.start} className={slotClass}>
      Complete
    </Button>
  ) : privateReview ? (
    <Link to={reviewPath(task.id, privateReview)} className={cx(buttonClass("primary", true), slotClass)}>Review</Link>
  ) : answer.action !== null ? (
    <RowRequestControls action={answer.action} taskId={task.id} busy={answer.busy} onRespond={answer.onRespond} slotClass={slotClass} />
  ) : openLeads ? (
    <SessionActionButton action={open} name={kindName(task.harness)} small brief variant="primary" connectionId={task.connectionId} className={slotClass} />
  ) : releaseLeads ? releaseButton : resumable && !justCompleted ? (
    <ResumeTaskButton task={task} small className={slotClass} />
  ) : showStart ? (
    <BlockedReason reason={block?.reason} machine={block?.machine}>
      <Button small variant="primary" busy={start.isPending} disabled={block !== null} onClick={begin} className={slotClass}>
        {task.state !== "backlog" ? "Restart" : "Start"}
      </Button>
    </BlockedReason>
  ) : null;

  return (
    <WorkRow
      kind="task"
      id={task.id}
      need={needsInput || !!privateReview}
      place={place}
      age={justCompleted ? null : age(at)}
      ageTitle={dateTime(at)}
      title={
        <TextLink
          to={privateReview ? reviewPath(task.id, privateReview) : needsInput ? taskSessionPath(task.id) : taskPath(task.id)}
          variant="row"
          className={cx("text-body font-medium break-words", task.status === "closed" && "text-muted")}
        >
          {task.title}
        </TextLink>
      }
      status={<StateLead tone={lead.tone} hollow={lead.hollow} live={lead.live} halted={lead.halted === true} ink={lead.label === "ready"}>{lead.label}</StateLead>}
      details={justCompleted ? [] : details}
      run={<TaskRunTarget task={task} lead className={rowTipClass} />}
      phoneAction={phoneActions}
      secondary={
        <>
          <RowCopyLink subject={{ kind: "task", id: task.id }} />
          {open === null || openLeads ? null : (
            <SessionActionButton action={open} name={kindName(task.harness)} small iconOnly variant="ghost" connectionId={task.connectionId} className="max-md:hidden" />
          )}
          {confirming === null ? null : (
            <>
              <Meta className="tabular">{confirming.starts}</Meta>
              <Button small variant="primary" busy={quick.busy} onClick={confirming.submit}>
                Complete
              </Button>
            </>
          )}
          {review && confirming === null ? <span className="contents max-md:hidden"><CompletionButton task={task} review /></span> : null}
          {releaseLeads ? null : releaseButton}
        </>
      }
      main={main}
    >
      <AgentRunLine task={task} className={cx(rowLiftClass, "max-md:hidden")} />
      <RowRequestLine action={answer.action} className={rowTipClass} />
      {/* Phone shows one of the two: the approval, else the reply while it needs input, else an agent run's latest note. */}
      <LastWordLine state={task.state} preview={preview} anyState={notes && task.acceptanceId === null} className={cx(rowTipClass, (phoneRequest || !phonePreview) && "max-md:hidden")} />
      {resume === null ? null : <ResumeCommand command={resume} connectionId={task.connectionId} className={cx(rowLiftClass, "max-md:hidden")} />}
      {elsewhere ? <AnswerElsewhere connectionId={task.connectionId} className={rowTipClass} /> : null}
      {showStart && problem !== null ? <Hint className={rowTipClass}><MachineText text={problem.reason} machine={problem.machine} /></Hint> : null}
      {autoStart === null || !waitsForMachine(task) ? null : <Meta title={autoStart} className={cx(rowTipClass, "truncate")}>{autoStart}</Meta>}
      {[waitsForMachine(task) ? null : autoStart, lastErrorText(task)].map((text, i) => text === null ? null : (
        <InlineError key={i} truncate className={rowTipClass}>
          {text}
        </InlineError>
      ))}
      {[start.error ?? release.error, answer.error, rowError].map((error, i) => error === null ? null : (
        <div key={i} className={rowLiftClass}>
          <ErrorText error={error} />
        </div>
      ))}
    </WorkRow>
  );
}

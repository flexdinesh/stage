import { useMutation } from "@tanstack/react-query";
import { useEffect, useState, type ComponentProps } from "react";
import { Link, Outlet, useMatch, useNavigate, useOutletContext } from "react-router";
import { useApi, usePlatform } from "../platform/context.tsx";
import { isNotFound, useConnectionCapabilities, useHarnesses, useInvalidateWork, useNotes, useTask } from "../api/queries.ts";
import type { NoteSummary, TaskDetail, TaskEvent } from "../api/types.ts";
import { CopyLink, CopyLinkItem } from "../components/StageLinks.tsx";
import { ProjectLabel } from "../components/ProjectLabel.tsx";
import { HandoffRecord } from "../components/Handoff.tsx";
import { IconArchive, IconArrowRight, IconCopy, IconNotes, IconPencil, IconPlus, IconTaskKind, IconTrash, IconTree } from "../components/icons.tsx";
import { ProjectIcon } from "../components/ProjectIcon.tsx";
import { JournalPanel } from "../components/Journal.tsx";
import { TaskNotesPanel } from "../components/Notes.tsx";
import { AcceptedResult } from "../components/Completion.tsx";
import { useReleaseTask } from "../components/AgentRun.tsx";
import { TaskPauseButtons, TaskPauseNotice, usePauseTask } from "../components/Pause.tsx";
import { TaskCopyForAgent, TaskWhoRuns, agentLeads } from "../components/WhoRuns.tsx";
import { autoStartProblem, launchProblem } from "../lib/launch.ts";
import { agentRunView, canHandToAgent, isAgentRun, releaseTitle } from "../lib/agentRun.ts";
import { ActorCause, ActorLabel } from "../components/ActorLabel.tsx";
import { BlockedReason, LaunchBlockAlert, useStartTask } from "../components/LaunchGate.tsx";
import { LaunchRecovery } from "../components/LaunchRecovery.tsx";
import { useWorkspaceRepair } from "../components/WorkspaceRepair.tsx";
import { taskWorkspaceLocation } from "../lib/taskForm.ts";
import { StateControl } from "../components/StateControl.tsx";
import { PromptPanel } from "../components/PromptPanel.tsx";
import { TaskStateBadge, taskStateLabel } from "../components/StateBadge.tsx";
import { ImageStrip } from "../components/Images.tsx";
import { NoTreePanel, TreeBar, TreePanel } from "../components/trees/TreePanel.tsx";
import { HeaderTitleSkeleton } from "../components/PageSkeletons.tsx";
import { SessionDraftProvider } from "../components/session/SessionDraft.tsx";
import { TaskFormModal } from "../components/TaskForm.tsx";
import {
  Alert, Button, Chip, ConfirmDialog, Detail, Details, EmptyState, ErrorText, IdTag, Marker, Meta, PageHeader,
  Panel, PhoneActionBar, PhoneMenuItem, PhonePageMenu, QueryState, RelTime, Row, Skeleton, SkeletonBar, TabNav, TextLink, buttonClass, cx,
} from "../components/ui.tsx";
import { dateTime } from "../lib/format.ts";
import { pendingHandoffNote } from "../lib/handoff.ts";
import { newNotePath } from "../lib/notes.ts";
import { useIdParam } from "../lib/params.ts";
import { useMarkNotificationGroupsRead } from "../components/Notifications.tsx";
import { REVIEW_LABELS, canPause, canStart, isPaused, isActive, isFullyEditable } from "../lib/tasks.ts";
import { parseAttempt, requestsPath, reviewLink, taskPath, taskSessionPath } from "../lib/taskSession.ts";
import { treeTaskPath } from "../lib/trees.ts";
import { isRetired, retiredHint, retiredNotice } from "../lib/harnesses.ts";
import { configParts } from "../lib/capabilities.ts";
import { ReplacedChip } from "../components/HarnessName.tsx";
import { ConnectionLabel, HarnessMark } from "../components/HarnessMark.tsx";
import { HarnessConnectionState, NoHarness } from "../components/ConnectionState.tsx";
import { useConnectionMachines } from "../components/MachineLabel.tsx";
import { NotFoundPage, RecordNotFound } from "./NotFoundPage.tsx";
import { AutomationPauseAlert } from "../components/AutomationPause.tsx";
import { PRIVATE_TITLE, privateWord } from "../lib/visibility.ts";
import { useActiveTeam } from "../components/access/SessionContext.ts";
import { canInteractLive, WAITING_ELSEWHERE } from "../lib/liveAccess.ts";
import { resultPanel } from "../lib/result.ts";
import { ResultPanel } from "../components/Result.tsx";
import { showsWork } from "../lib/workDetails.ts";
import { WorkPanel } from "../components/WorkDetails.tsx";

export function TaskDetailPage() {
  const id = useIdParam();
  return id === null ? <NotFoundPage /> : <TaskDetailView key={id} id={id} />;
}

function TaskDetailView({ id }: { id: number }) {
  const task = useTask(id);
  const sessionTab = useMatch("/tasks/:id/session/*") !== null;
  const attempt = parseAttempt(useMatch("/tasks/:id/session/:attempt")?.params.attempt);
  const { notifications } = usePlatform();
  const markViewed = useMarkNotificationGroupsRead();
  useEffect(() => {
    if (sessionTab) return;
    void notifications?.closeShown(`task-${id}`);
    void notifications?.closeShown(`task-${id}-message`);
    markViewed([`task:${id}`]);
  }, [notifications, id, markViewed, sessionTab]);

  // Deleted, or no longer visible (Teams v1 answers hidden work like absent work): never keep its cached content.
  if (isNotFound(task.error)) {
    return <RecordNotFound title="Task not found" meta={`task ${id}`} text="This task was deleted, or you can't see it." back={{ to: "/tasks", label: "Back to tasks" }} />;
  }
  return (
    <QueryState isPending={task.isPending} error={task.error} hasData={task.data !== undefined} skeleton={<TaskDetailSkeleton session={sessionTab} />}>
      {task.data === undefined ? null : <TaskDetailLayout task={task.data} sessionTab={sessionTab} attempt={attempt} />}
    </QueryState>
  );
}

function AnswerLink({ taskId, className }: { taskId: number; className?: string }) {
  return (
    <TextLink to={requestsPath(taskId)} className={cx("inline-flex min-h-control items-center gap-1 text-small font-medium", className)}>
      Answer <IconArrowRight size={12} />
    </TextLink>
  );
}

function TaskDetailLayout({ task, sessionTab, attempt }: { task: TaskDetail; sessionTab: boolean; attempt: number | undefined | null }) {
  const { kindName } = useHarnesses();
  const harness = kindName(task.harness);
  const archived = task.archivedAt !== null;
  const retired = isRetired(task);
  const waiting = task.state === "needs_input";
  // An agent-run task's Session tab is its Agent view, the claim open or reported: Stage follows no harness session for it.
  const agentRun = isAgentRun(task);
  const agentView = agentRunView(task);
  const currentSession = sessionTab && (attempt === undefined || task.sessions.some((session) => session.current && session.attempt === attempt));
  // Teams v1: only the run's initiator answers its harness session; an agent run's questions follow the task (#900).
  const teams = useActiveTeam() !== null;
  const privateMark = privateWord(task, teams);
  const answerable = agentRun || canInteractLive(task, teams);
  const review = !agentView && answerable ? reviewLink(task) : undefined;

  const tabs: ComponentProps<typeof TabNav> = {
    label: "Task detail",
    items: [
      { to: taskPath(task.id), label: "Task", end: true },
      {
        to: taskSessionPath(task.id),
        label: agentView ? "Agent" : task.harness === null ? "Session" : `${harness} session`,
        icon: agentView ? undefined : <HarnessMark kind={task.harness} size={14} label={false} />,
        marker: waiting || review ? <><Marker tone="need" /><span className="sr-only">Needs input</span></> : undefined,
      },
    ],
  };

  return (
    <SessionDraftProvider taskId={task.id}>
      <PageHeader
        title={task.title}
        number={task.id}
        tabs={tabs}
        titleAction={<CopyLink subject={{ kind: "task", id: task.id }} />}
        trail={[
          { label: task.projectTitle, to: `/projects/${task.projectId}`, icon: <ProjectIcon id={task.projectId} title={task.projectTitle} /> },
          ...(task.tree === null ? [] : [{ label: task.tree.title, to: treeTaskPath(task.tree.id, task.id), icon: <IconTree size={12} /> }]),
          { label: `task ${task.id}`, icon: <IconTaskKind size={12} /> },
        ]}
        {...(task.scheduleId === null && privateMark === null
          ? {}
          : {
              meta: (
                <>
                  {privateMark === null ? null : <span title={PRIVATE_TITLE}>{privateMark}</span>}
                  {privateMark === null || task.scheduleId === null ? null : " · "}
                  {task.scheduleId === null ? null : (
                    <>
                      {"from "}
                      <TextLink to={`/schedules/${task.scheduleId}`} className="text-fg">
                        {task.scheduleTitle ?? `schedule #${task.scheduleId}`}
                      </TextLink>
                    </>
                  )}
                </>
              ),
            })}
      />
      {archived || retired ? (
        <div className="-mt-1 mb-3 flex flex-wrap gap-1.5">
          {archived ? <Chip title={`Archived ${dateTime(task.archivedAt ?? "")}`}>archived</Chip> : null}
          <ReplacedChip task={task} />
        </div>
      ) : null}
      <div className="flex flex-col gap-3.5">
        {review ? (
          <Alert tone="need" actions={<TextLink to={review} className="inline-flex min-h-control items-center gap-1 text-small font-medium">Review <IconArrowRight size={12} /></TextLink>}>
            {task.reviewId === undefined ? "A command needs you." : "Private request needs input."}
          </Alert>
        ) : null}
        {waiting ? (
          <Alert tone="need" actions={currentSession || !answerable ? undefined : <AnswerLink taskId={task.id} className={sessionTab ? "" : "max-lg:hidden"} />}>
            {agentRun ? "Agent needs input." : task.harness === null ? "Needs input." : `${harness} needs input.`}
            {answerable ? null : <> {WAITING_ELSEWHERE}</>}
          </Alert>
        ) : null}
        <TabNav {...tabs} className="max-lg:hidden" />
        {/* The Task tab's menu holds the task's actions. */}
        {sessionTab ? <PhonePageMenu label="Task actions">{() => <CopyLinkItem subject={{ kind: "task", id: task.id }} />}</PhonePageMenu> : null}
        {retired ? <Alert tone="plain">{retiredNotice(task, harness)}</Alert> : null}
        <Outlet context={task} />
      </div>
    </SessionDraftProvider>
  );
}

/** Mono text lines as bars (prompt, replies). */
function LineBars({ widths }: { widths: readonly string[] }) {
  return (
    <div className="flex flex-col gap-2.5 py-1">
      {widths.map((w, i) => (
        <SkeletonBar key={i} className={cx("h-3", w)} />
      ))}
    </div>
  );
}

function StatePanelSkeleton({ className }: { className: string }) {
  return (
    <Panel title="State" className={className}>
      <div className="flex flex-col gap-2.5">
        <SkeletonBar className="h-control w-full" />
        <SkeletonBar className="h-3 w-40" />
      </div>
    </Panel>
  );
}

/** Keep the shared heading and tab bar in place while the selected view loads. */
export function TaskDetailSkeleton({ session }: { session: boolean }) {
  return (
    <Skeleton label="Loading task">
      <div className="mb-4 max-lg:mb-2 flex flex-wrap items-end justify-between gap-3">
        <div className="flex min-w-0 flex-col gap-2.5 py-0.5">
          <HeaderTitleSkeleton className="w-72" />
          <SkeletonBar className="h-3 w-36 lg:hidden" />
        </div>
        <SkeletonBar className="h-control-sm w-32 max-lg:hidden" />
      </div>
      {/* Below 1024px the tabs run under the title. */}
      <div className="-mx-3 mb-4 flex h-11 items-center border-b border-line-strong lg:hidden">
        <span className="flex flex-1 justify-center"><SkeletonBar className="h-2.5 w-10" /></span>
        <span className="flex flex-1 justify-center"><SkeletonBar className="h-2.5 w-28" /></span>
      </div>
      <div className="flex flex-col gap-3.5">
        <div className="flex gap-0.5 max-lg:hidden">
          <SkeletonBar className="h-control w-24" />
          <SkeletonBar className="h-control w-44" />
        </div>
        {session ? (
          <>
            <Panel title={<SkeletonBar onPanel className="h-2.5 w-36" />} actions={<SkeletonBar onPanel className="h-control-sm w-24" />}>
              <LineBars widths={["w-1/3", "w-24"]} />
            </Panel>
            <div className="grid gap-3.5 lg:grid-cols-[minmax(0,1fr)_340px]">
              <Panel title="Message"><SkeletonBar className="h-20 w-full" /></Panel>
              <Panel title="Session details"><LineBars widths={["w-3/4", "w-1/2"]} /></Panel>
            </div>
          </>
        ) : (
          <>
            <div className="flex flex-wrap items-center gap-2 max-lg:hidden">
              <SkeletonBar className="h-control w-24" />
              <SkeletonBar className="h-control w-24" />
              <SkeletonBar className="h-control w-14" />
              <SkeletonBar className="ml-auto h-control w-20" />
            </div>
            <StatePanelSkeleton className="lg:hidden" />
            <div className="grid grid-cols-1 gap-3.5 lg:grid-cols-[minmax(0,1fr)_340px]">
              <div className="flex min-w-0 flex-col gap-3.5">
                <Panel title="Prompt">
                  <LineBars widths={["w-full", "w-11/12", "w-full", "w-4/5", "w-2/3"]} />
                </Panel>
                <Panel title={<SkeletonBar onPanel className="h-2.5 w-28" />}>
                  <LineBars widths={["w-5/6", "w-full", "w-1/2"]} />
                </Panel>
              </div>
              <div className="flex min-w-0 flex-col gap-3.5">
                <StatePanelSkeleton className="max-lg:hidden" />
                <Panel title="Tree">
                  <LineBars widths={["w-full", "w-3/5"]} />
                </Panel>
                <Panel title={<SkeletonBar onPanel className="h-2.5 w-24" />}>
                  <div className="flex flex-col gap-3 py-0.5">
                    {["w-20", "w-16", "w-32", "w-12"].map((w) => (
                      <div key={w} className="flex items-center gap-4">
                        <SkeletonBar className="h-3 w-14" />
                        <SkeletonBar className={cx("h-3", w)} />
                      </div>
                    ))}
                  </div>
                </Panel>
              </div>
            </div>
          </>
        )}
      </div>
    </Skeleton>
  );
}

/** "10:42:03" today, "Nov 3 10:42" otherwise. */
function stamp(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const time = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });
  if (d.toDateString() === new Date().toDateString()) return time;
  const day = d.toLocaleDateString([], { month: "short", day: "numeric" });
  return `${day} ${time.slice(0, 5)}`;
}

export function TaskRoute() {
  const task = useOutletContext<TaskDetail>();
  const api = useApi();
  const { kindName } = useHarnesses();
  const navigate = useNavigate();
  const invalidate = useInvalidateWork();
  const [form, setForm] = useState<"edit" | "duplicate" | null>(null);
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const { start, begin, block: launchBlock } = useStartTask(task);
  const caps = useConnectionCapabilities(task.connectionId, task.state === "backlog" && !!task.workspaceId,
    task.workspaceId ? { workspaceId: task.workspaceId } : undefined);
  const repair = useWorkspaceRepair(task, caps.data, start.reset);
  const release = useReleaseTask(task);
  const remove = useMutation({
    mutationFn: () => api.deleteTask(task.id),
    onSuccess: async () => {
      await navigate("/");
      await invalidate();
    },
  });
  const archive = useMutation({
    mutationFn: (archived: boolean) => (archived ? api.archiveTask(task.id) : api.unarchiveTask(task.id)),
    onSettled: invalidate,
  });
  const archived = task.archivedAt !== null;
  const askDelete = () => {
    remove.reset();
    setConfirmingDelete(true);
  };

  const waiting = task.state === "needs_input";
  const retired = isRetired(task);
  const startable = !repair?.changed && canStart({ ...task, connectionActive: true });
  const block = startable && !retired ? launchBlock : null;
  const problem = launchProblem(block);
  const autoStart = autoStartProblem(task, launchBlock);
  const lockedHint = retired ? retiredHint(kindName(task.harness)) : block?.reason;
  const agentRun = isAgentRun(task);
  const closedHint = task.closedAt === null ? null : "Reopen it first: a closed task accepts no changes.";
  const stopFirst = agentRun ? "Release or report the task first" : "Pause the task first";
  const actionError = (repair?.changed || task.state === "launching" ? null : start.error) ?? release.error ?? archive.error;
  const teams = useActiveTeam() !== null;
  const answerable = agentRun || canInteractLive(task, teams);
  // The choice of who runs it sets the main action.
  const forAgent = agentLeads(task);
  const pausing = usePauseTask(task);
  const interactive = canInteractLive(task, teams);
  const paused = isPaused(task);
  const bar = agentRun || startable || forAgent || (interactive && (canPause(task) || paused)) || (waiting && answerable);
  const result = resultPanel(task);
  // Same cache as the layout's read: a failed refresh offers Retry rather than a stale empty result.
  const read = useTask(task.id);
  const noteList = useNotes({ task: task.id }).data?.notes;
  const notes = noteList ?? [];
  const newNote = newNotePath({ projectId: task.projectId, taskId: task.id });

  return (
    <section aria-label="Task">
      <div className="flex flex-col gap-3.5">
        {task.tree === null ? null : <TreeBar task={task} tree={task.tree} />}
        {task.state === "launching" ? <LaunchRecovery task={task} /> : repair?.notice}
        {problem === null ? null : <LaunchBlockAlert block={problem} tone="plain" />}
        {autoStart === null || repair?.changed ? null : <Alert tone="plain"><span className="wrap-anywhere">{autoStart}</span></Alert>}
        <AutomationPauseAlert subject="task" automation={task.automation} resume={(revision) => api.resumeTaskAutomation(task.id, revision)} />

        <PhonePageMenu label="Task actions">
          {(close) => (
            <>
              <PhoneMenuItem icon={IconPencil} close={close} reason={closedHint} onSelect={() => setForm("edit")}>Edit</PhoneMenuItem>
              <PhoneMenuItem icon={IconCopy} close={close} onSelect={() => setForm("duplicate")}>Duplicate</PhoneMenuItem>
              <PhoneMenuItem icon={IconNotes} close={close} onSelect={() => void navigate(newNote)}>Add note</PhoneMenuItem>
              <CopyLinkItem subject={{ kind: "task", id: task.id }} />
              {archived || task.treeId === null ? (
                <PhoneMenuItem icon={IconArchive} close={close} reason={!archived && isActive(task) ? stopFirst : null} onSelect={() => archive.mutate(!archived)}>
                  {archived ? "Unarchive" : "Archive"}
                </PhoneMenuItem>
              ) : null}
              {task.deletable ? (
                <PhoneMenuItem danger icon={IconTrash} close={close} reason={isActive(task) ? stopFirst : null} onSelect={askDelete}>Delete</PhoneMenuItem>
              ) : null}
            </>
          )}
        </PhonePageMenu>
        <div className="flex flex-wrap items-center gap-2 max-lg:contents">
          {bar ? (
            <PhoneActionBar>
              {agentRun ? (
                <Button busy={release.isPending} title={releaseTitle(task)} onClick={() => release.mutate()}>
                  Release
                </Button>
              ) : null}
              {interactive ? <TaskPauseButtons state={pausing} /> : null}
              {startable ? (
                <BlockedReason reason={lockedHint}>
                  <Button
                    variant={forAgent || paused ? "secondary" : "primary"}
                    busy={start.isPending}
                    disabled={retired || block !== null}
                    onClick={begin}
                  >
                    {task.state !== "backlog" ? "Restart" : "Start"}
                  </Button>
                </BlockedReason>
              ) : null}
              {forAgent ? <TaskCopyForAgent task={task} /> : null}
              {waiting && answerable ? <Link to={requestsPath(task.id)} className={cx(buttonClass("primary"), "lg:hidden")}>Answer</Link> : null}
            </PhoneActionBar>
          ) : null}
          <div className="contents max-lg:hidden">
            <Button onClick={() => setForm("duplicate")}>
              Duplicate
            </Button>
            {/* A closed task accepts no edits (409 finished) until it is reopened. */}
            <Button disabled={task.closedAt !== null} title={closedHint ?? undefined} onClick={() => setForm("edit")}>
              Edit
            </Button>
            {/* The Notes panel, once there is one, has its own. */}
            {noteList?.length === 0 ? <Link to={newNote} className={buttonClass("secondary")}>Add note</Link> : null}
            {/* Archive (standalone tasks; a member closes with its tree), then Delete far right, only before it ever started. */}
            {archived ? (
              <Button className="ml-auto" busy={archive.isPending} onClick={() => archive.mutate(false)}>
                Unarchive
              </Button>
            ) : task.treeId === null ? (
              <Button
                className="ml-auto"
                disabled={isActive(task)}
                title={isActive(task) ? stopFirst : "Hide it from the Dashboard and lists; activity on it unarchives it"}
                busy={archive.isPending}
                onClick={() => archive.mutate(true)}
              >
                Archive
              </Button>
            ) : null}
            {task.deletable ? (
              <Button
                variant="danger"
                className={cx(!archived && task.treeId !== null && "ml-auto")}
                disabled={isActive(task)}
                title={isActive(task) ? stopFirst : undefined}
                onClick={askDelete}
              >
                Delete
              </Button>
            ) : null}
          </div>
        </div>
        {interactive ? <TaskPauseNotice task={task} state={pausing} /> : null}
        {confirmingDelete && task.deletable ? (
          <ConfirmDialog
            title="Delete this task?"
            subject={
              <>
                <IdTag id={task.id} />
                <span className="line-clamp-2 min-w-0 flex-1 font-medium">{task.title}</span>
                <ProjectLabel projects={[{ id: task.projectId, title: task.projectTitle }]} link={false} className="max-w-[40%] shrink-0 font-mono text-meta text-muted" />
              </>
            }
            confirmLabel="Delete task"
            confirmIcon={IconTrash}
            busy={remove.isPending}
            error={remove.error}
            onConfirm={() => remove.mutate()}
            onCancel={() => setConfirmingDelete(false)}
          >
            <p>
              {task.attachments.length === 0 ? "Its prompt is deleted too." : "Its prompt and images are deleted too."} It never started, so no session is affected. This can&apos;t be undone.
            </p>
          </ConfirmDialog>
        ) : null}

        <TaskWhoRuns task={task} />
        <StatePanel task={task} notes={notes} className="lg:hidden" />
        <ErrorText error={actionError} />
        <div className="grid grid-cols-1 gap-3.5 lg:grid-cols-[minmax(0,1fr)_340px]">
          <div className="flex min-w-0 flex-col gap-3.5">
            <PromptPanel text={task.prompt}>
              {pendingHandoffNote(task) === null ? null : (
                <p className="font-mono text-meta text-muted">{pendingHandoffNote(task)}</p>
              )}
              <ImageStrip attachments={task.attachments} label="Prompt images" />
              {task.currentHandoffs.map((h) => (
                <HandoffRecord key={`${h.attempt}:${h.sourceTaskId ?? h.session?.externalSessionId}`} handoff={h} />
              ))}
            </PromptPanel>
            {result === null ? null : <ResultPanel result={task.result} error={read.error} onRetry={() => void read.refetch()} />}
            {showsWork(task) ? <WorkPanel task={task} className="lg:hidden" /> : null}
            {task.acceptances.map((acceptance) => <AcceptedResult key={acceptance.id} acceptance={acceptance} current={acceptance.id === task.acceptanceId} harness={task.harness} />)}
            <TaskNotesPanel notes={notes} action={<Link to={newNote} className={buttonClass("ghost", true)}><IconPlus size={12} /> Add note</Link>} />
            <JournalPanel owner={{ taskId: task.id }} projectId={task.projectId} />
            <TimelinePanel events={task.events} />
          </div>
          <div className="flex min-w-0 flex-col gap-3.5">
            <StatePanel task={task} notes={notes} className="max-lg:hidden" />
            {showsWork(task) ? <WorkPanel task={task} className="max-lg:hidden" /> : null}
            {task.tree === null ? <NoTreePanel task={task} /> : <TreePanel task={task} tree={task.tree} />}
            <ConfigPanel task={task} onChooseHarness={() => setForm("edit")} />
          </div>
        </div>
      </div>

      {form === "edit" ? <TaskFormModal task={task} onClose={() => setForm(null)} /> : null}
      {form === "duplicate" ? <TaskFormModal duplicate={task} onClose={() => setForm(null)} onSaved={(saved) => {
        if (saved.kind === "task") void navigate(`/tasks/${saved.task.id}`);
      }} /> : null}
    </section>
  );
}

/** The task's State picker: first in the side column on lg+, under the action row on phones (one shows per breakpoint). */
function StatePanel({ task, notes, className }: { task: TaskDetail; notes: readonly NoteSummary[]; className: string }) {
  const left = notes.reduce((sum, n) => sum + n.unticked, 0);
  return (
    <Panel title="State" className={className}>
      <StateControl task={task} reply={task.finalReply?.text} />
      {left === 0 || task.completedAt !== null || task.closedAt !== null ? null : (
        <p className="mt-2 text-small text-muted">{left} left for you in Notes. You can still complete the task.</p>
      )}
    </Panel>
  );
}

const WORKSPACE_SOURCE = { pinned: "pinned at launch", chosen: "selected", primary: "primary" };

/** `onChooseHarness`: opens Edit, whose Machine field takes focus first. */
function ConfigPanel({ task, onChooseHarness }: { task: TaskDetail; onChooseHarness: () => void }) {
  const workspace = task.workspace;
  const creation = task.events.find((event) => event.fromState === null);
  const caps = useConnectionCapabilities(task.connectionId, true, task.workspaceId ? { workspaceId: task.workspaceId } : undefined);
  const launch = configParts(task.executionConfig, caps.data);
  const [machine] = useConnectionMachines()(task.connectionId === null ? [] : [task.connectionId]);
  const location = workspace == null
    ? (task.bindingId == null ? null : `Binding #${task.bindingId}`)
    : taskWorkspaceLocation(workspace);
  return (
    <Panel title="Config">
      <Details>
        <Detail label="Harness">
          {task.connectionId === null ? (
            <NoHarness onChoose={isFullyEditable(task) ? onChooseHarness : null} />
          ) : (
            <HarnessConnectionState connectionId={task.connectionId}>
              {task.harness === null ? null : <ConnectionLabel kind={task.harness} machine={machine} label={task.connectionLabel} />}
              {isRetired(task) ? <span className="text-muted"> (replaced)</span> : null}
            </HarnessConnectionState>
          )}
        </Detail>
        {location === null ? null : (
          <Detail label="Workspace">
            <span className="wrap-anywhere">{location}</span>
            {workspace == null ? null : <span className="text-muted"> · {WORKSPACE_SOURCE[workspace.source]}</span>}
          </Detail>
        )}
        {launch.map((part) => (
          <Detail key={part.label} label={part.label}>
            <span className="wrap-anywhere">{part.value}</span>
          </Detail>
        ))}
        <RunByDetail task={task} />
        <Detail label="Review">
          {REVIEW_LABELS[task.effectiveReview]}
          {task.review === null && task.treeId !== null ? <span className="text-muted"> · from its tree</span> : null}
        </Detail>
        {task.needs.length === 0 ? null : (
          <Detail label="Needs">
            <span className="flex flex-wrap gap-x-2">
              {task.needs.map((n) => (
                <TextLink key={n} to={`/tasks/${n}`}>
                  #{n}
                </TextLink>
              ))}
            </span>
          </Detail>
        )}
        {task.originSession === null ? null : (
          <Detail label="Origin session">
            <span className="wrap-anywhere">{task.originSessionTitle ?? task.originSession.externalSessionId}</span>
          </Detail>
        )}
        {task.scheduleId === null ? null : (
          <Detail label="Schedule">
            <TextLink to={`/schedules/${task.scheduleId}`}>{task.scheduleTitle ?? `#${task.scheduleId}`}</TextLink>
          </Detail>
        )}
        <Detail label="Attempts">{task.launchAttempt}</Detail>
        <Detail label="Created">
          <RelTime at={task.createdAt} /> · <ActorLabel work={creation ?? {}} />
        </Detail>
        <Detail label="Launched">
          <RelTime at={task.launchedAt} />
        </Detail>
        <Detail label="Finished">
          <RelTime at={task.finishedAt} />
        </Detail>
        <Detail label="Completed">
          <RelTime at={task.completedAt} />
        </Detail>
        {task.closedAt === null ? null : (
          <Detail label="Closed">
            <RelTime at={task.closedAt} />
          </Detail>
        )}
      </Details>
    </Panel>
  );
}

/** Who runs the task, read-only; left out while Who runs this task shows it (a standalone backlog task). A member follows its tree. */
function RunByDetail({ task }: { task: TaskDetail }) {
  if (task.treeId === null && task.state === "backlog" && canHandToAgent(task)) return null;
  return (
    <Detail label="Run by">
      {task.runBy === "agent" ? "Agent" : "Stage"}
      {task.treeId === null ? null : <span className="text-muted"> · from its tree</span>}
    </Detail>
  );
}

function TimelinePanel({ events }: { events: TaskEvent[] }) {
  return (
    <Panel title="Timeline" meta={`${events.length} event${events.length === 1 ? "" : "s"}`} flush>
      {events.length === 0 ? (
        <EmptyState inset>No events yet. State changes appear here once the task moves.</EmptyState>
      ) : (
        <ol>
          {events.map((e) => (
            <Row key={e.id} className="grid grid-cols-[auto_1fr] items-center gap-x-3 sm:grid-cols-[88px_1fr]">
              <Meta className="tabular" title={dateTime(e.at)}>
                {stamp(e.at)}
              </Meta>
              <span className="flex min-w-0 flex-wrap items-center gap-1.5">
                {e.fromState === null || e.fromState === e.toState ? null : (
                  <Meta className="inline-flex items-center gap-1.5">
                    {taskStateLabel(e.fromState)}
                    <IconArrowRight size={12} label="to" />
                  </Meta>
                )}
                <TaskStateBadge state={e.toState} />
                {e.detail === "" ? null : (
                  <Meta className="min-w-0 break-words">{e.detail}</Meta>
                )}
                <Meta><ActorLabel work={e} /></Meta>
                <Meta className="empty:hidden"><ActorCause work={e} taskId={e.taskId} /></Meta>
              </span>
            </Row>
          ))}
        </ol>
      )}
    </Panel>
  );
}

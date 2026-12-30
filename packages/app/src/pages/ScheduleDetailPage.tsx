import { useMutation } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useNavigate } from "react-router";
import { useApi, usePlatform } from "../platform/context.tsx";
import { useMarkNotificationGroupsRead } from "../components/Notifications.tsx";
import { isNotFound, useHarnesses, useInvalidateWork, useSchedule, useSchedulePreview } from "../api/queries.ts";
import type { ScheduleDetail, ScheduleRun } from "../api/types.ts";
import { CopyLink, RefText, CopyLinkItem } from "../components/StageLinks.tsx";
import { ActorLabel } from "../components/ActorLabel.tsx";
import { HarnessConnectionState, NoHarness } from "../components/ConnectionState.tsx";
import { ConnectionLabel } from "../components/HarnessMark.tsx";
import { IconPencil, IconTrash } from "../components/icons.tsx";
import { ProjectIcon } from "../components/ProjectIcon.tsx";
import { ProjectLabel } from "../components/ProjectLabel.tsx";
import { useConnectionMachines } from "../components/MachineLabel.tsx";
import { BlockedReason, useLaunchGate } from "../components/LaunchGate.tsx";
import { autoStartProblem, lastErrorText } from "../lib/launch.ts";
import { ImageStrip } from "../components/Images.tsx";
import { ScheduleSkeleton } from "../components/PageSkeletons.tsx";
import { NextRun, ScheduleChip, useRunNow } from "../components/ScheduleList.tsx";
import { AutomationPauseAlert } from "../components/AutomationPause.tsx";
import { NodeChip } from "../components/trees/TreeNode.tsx";
import { TaskFormModal } from "../components/TaskForm.tsx";
import {
  Alert,
  Button,
  Chip,
  CopyButton,
  Detail,
  Details,
  EmptyState,
  ErrorText,
  IdTag,
  InlineError,
  PageHeader,
  Panel,
  QueryState,
  RelTime,
  Row,
  RowList,
  TextLink,
  cx,
  ConfirmDialog,
  PhoneMenuItem,
  PhonePageMenu,
  PhoneActionBar,
} from "../components/ui.tsx";
import { configModelText, dateTime, executionModes } from "../lib/format.ts";
import { useIdParam } from "../lib/params.ts";
import { CHECKING_RUN_ACCESS, cronSummary, scheduleDestinationBlock, wallTime } from "../lib/schedules.ts";
import { privateWord } from "../lib/visibility.ts";
import { useActiveTeam } from "../components/access/SessionContext.ts";
import { NotFoundPage, RecordNotFound } from "./NotFoundPage.tsx";

export function ScheduleDetailPage() {
  const id = useIdParam();
  // Keyed: another schedule's edit, delete confirm and run result never carry over.
  return id === null ? <NotFoundPage /> : <ScheduleDetailView key={id} id={id} />;
}

function ScheduleDetailView({ id }: { id: number }) {
  const schedule = useSchedule(id);
  // Viewing the schedule clears its system notification here and marks its group read.
  const { notifications } = usePlatform();
  const markViewed = useMarkNotificationGroupsRead();
  useEffect(() => {
    void notifications?.closeShown(`schedule-${id}`);
    markViewed([`schedule:${id}`]);
  }, [notifications, id, markViewed]);
  if (isNotFound(schedule.error)) {
    return <RecordNotFound title="Schedule not found" meta={`schedule ${id}`} text="This schedule was deleted or does not exist." back={{ to: "/schedules", label: "Back to schedules" }} />;
  }
  return (
    <QueryState isPending={schedule.isPending} error={schedule.error} hasData={schedule.data !== undefined} skeleton={<ScheduleSkeleton />}>
      {schedule.data === undefined ? null : <ScheduleBody schedule={schedule.data} />}
    </QueryState>
  );
}

function ScheduleBody({ schedule: s }: { schedule: ScheduleDetail }) {
  const api = useApi();
  const navigate = useNavigate();
  const invalidate = useInvalidateWork();
  const [editing, setEditing] = useState(false);
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const { run, block: runBlock } = useRunNow(s);
  const teams = useActiveTeam() !== null;
  const pause = useMutation({ mutationFn: () => api.updateSchedule(s.id, { paused: !s.paused }), onSettled: invalidate });
  const remove = useMutation({
    mutationFn: () => api.deleteSchedule(s.id),
    onSuccess: async () => {
      await navigate("/schedules");
      await invalidate();
    },
  });
  const actionError = run.error ?? pause.error;
  const askDelete = () => {
    remove.reset();
    setConfirmingDelete(true);
  };
  const resumeBlock = s.paused ? (scheduleDestinationBlock(s, "resume") ?? undefined) : undefined;

  return (
    <div>
      <PageHeader
        title={s.title}
        trail={[{ label: s.projectTitle, to: `/projects/${s.projectId}`, icon: <ProjectIcon id={s.projectId} title={s.projectTitle} /> }, { label: `schedule ${s.id}` }]}
        meta={`${cronSummary(s.cron)} · ${s.tz}${s.runBy === "agent" ? " · run by agent" : ""}${privateWord(s, teams) === null ? "" : " · private"}`}
        titleAction={<CopyLink subject={{ kind: "schedule", id: s.id }} />}
      />
      <div className="-mt-1 mb-3 flex flex-wrap gap-1.5">
        <ScheduleChip paused={s.paused || s.automation?.state === "paused"} />
      </div>

      <div className="flex flex-col gap-3.5">
        {s.paused ? (
          <Alert tone="plain">Paused. No runs start until you resume; times missed while paused are skipped.</Alert>
        ) : null}
        {/* Access (Teams v1) reads as a line on every width, like task detail's launch block; no harness yet keeps its Config panel prompt. */}
        {runBlock === undefined || runBlock === CHECKING_RUN_ACCESS || scheduleDestinationBlock(s, "run") !== null ? null : <Alert tone="plain">{runBlock}</Alert>}
        <AutomationPauseAlert subject="schedule" automation={s.automation} resume={(revision) => api.resumeScheduleAutomation(s.id, revision)} />

        <PhonePageMenu label="Schedule actions">
          {(close) => (
            <>
              <PhoneMenuItem icon={IconPencil} close={close} onSelect={() => setEditing(true)}>Edit</PhoneMenuItem>
              <CopyLinkItem subject={{ kind: "schedule", id: s.id }} />
              <PhoneMenuItem danger icon={IconTrash} close={close} onSelect={askDelete}>Delete</PhoneMenuItem>
            </>
          )}
        </PhonePageMenu>
        <div className="flex flex-wrap items-center gap-2 max-lg:contents">
          <PhoneActionBar>
            <BlockedReason reason={runBlock}>
              <Button
                variant="primary"
                busy={run.isPending}
                disabled={runBlock !== undefined}
                onClick={() => run.mutate()}
                {...(runBlock === undefined ? { title: runNowTitle(s.runBy) } : {})}
              >
                Run now
              </Button>
            </BlockedReason>
            <BlockedReason reason={resumeBlock}>
              <Button busy={pause.isPending} disabled={resumeBlock !== undefined} onClick={() => pause.mutate()}>
                {s.paused ? "Resume" : "Pause"}
              </Button>
            </BlockedReason>
          </PhoneActionBar>
          <Button className="max-lg:hidden" onClick={() => setEditing(true)}>Edit</Button>
          <Button variant="danger" className="ml-auto max-lg:hidden" onClick={askDelete}>
            Delete
          </Button>
        </div>
        {confirmingDelete ? (
          <ConfirmDialog
            title="Delete this schedule?"
            subject={<span className="line-clamp-2 min-w-0 font-medium">{s.title}</span>}
            confirmLabel="Delete schedule"
            confirmIcon={IconTrash}
            busy={remove.isPending}
            error={remove.error}
            onConfirm={() => remove.mutate()}
            onCancel={() => setConfirmingDelete(false)}
          >
            <p>No more runs start. Tasks it already started are kept.</p>
          </ConfirmDialog>
        ) : null}

        <ErrorText error={actionError} />
        {run.data === undefined ? null : run.data.runBy === "agent" && run.data.state === "backlog" ? (
          <Alert tone="plain">
            <TextLink to={`/tasks/${run.data.id}`}>Task #{run.data.id}</TextLink> is ready for an agent to claim.
          </Alert>
        ) : (
          <Alert tone="plain">
            Started{" "}
            <TextLink to={`/tasks/${run.data.id}`}>task #{run.data.id}</TextLink>
            .
          </Alert>
        )}

        <div className="grid grid-cols-1 gap-3.5 lg:grid-cols-[minmax(0,1fr)_340px]">
          <div className="flex min-w-0 flex-col gap-3.5">
            <RunsPanel schedule={s} />
          </div>
          <div className="flex min-w-0 flex-col gap-3.5">
            <WhenPanel schedule={s} />
            <ConfigPanel schedule={s} onChooseHarness={() => setEditing(true)} />
            <Panel title="Prompt" actions={<CopyButton text={s.prompt} label="Copy" />}>
              <div className="flex flex-col gap-3">
                <pre className="max-h-80 overflow-auto font-mono text-small leading-relaxed whitespace-pre-wrap"><RefText text={s.prompt} /></pre>
                <ImageStrip attachments={s.attachments} label="Prompt images" />
              </div>
            </Panel>
            {s.notes === "" ? null : (
              <Panel title="Journal entry">
                <p className="text-small whitespace-pre-wrap">{s.notes}</p>
              </Panel>
            )}
          </div>
        </div>
      </div>

      {editing ? <TaskFormModal schedule={s} onClose={() => setEditing(false)} /> : null}
    </div>
  );
}

/** Run now's hover text: what a run does for who runs the schedule's tasks. */
const runNowTitle = (runBy: ScheduleDetail["runBy"]) =>
  runBy === "agent" ? "Spawn a task for an agent to claim now; the regular schedule is unchanged" : "Start a run now; the regular schedule is unchanged";

function WhenPanel({ schedule: s }: { schedule: ScheduleDetail }) {
  // Either pause (manual, or Teams v1 automation awaiting authorization) has no next fires.
  const stopped = s.paused || s.automation?.state === "paused";
  const preview = useSchedulePreview(stopped ? null : { cron: s.cron, tz: s.tz });
  const next = preview.data?.next ?? [];
  return (
    <Panel title="When" meta={<NextRun schedule={s} />}>
      <Details>
        <Detail label="Repeat">{cronSummary(s.cron)}</Detail>
        <Detail label="Cron">{s.cron}</Detail>
        <Detail label="Zone">{s.tz}</Detail>
        <Detail label="Next">
          {stopped ? (
            "paused"
          ) : next.length === 0 ? (
            preview.isError ? (
              <InlineError>unavailable</InlineError>
            ) : (
              "-"
            )
          ) : (
            <ol className="flex flex-col tabular">
              {next.map((iso) => (
                <li key={iso} title={dateTime(iso)}>
                  {wallTime(iso, s.tz, { zone: true })}
                </li>
              ))}
            </ol>
          )}
        </Detail>
        <Detail label="Last run">
          {s.lastRunAt === null ? "never" : <RelTime at={s.lastRunAt} />}
        </Detail>
      </Details>
    </Panel>
  );
}

/** `onChooseHarness`: opens Edit, whose Connection field takes focus first. */
function ConfigPanel({ schedule: s, onChooseHarness }: { schedule: ScheduleDetail; onChooseHarness: () => void }) {
  const harnesses = useHarnesses();
  const [machine] = useConnectionMachines()(s.connectionId === null ? [] : [s.connectionId]);
  const kind = harnesses.harness(s.connectionId);
  return (
    <Panel title="Config">
      <Details>
        <Detail label="Project">
          <ProjectLabel projects={[{ id: s.projectId, title: s.projectTitle }]} wrap />
        </Detail>
        <Detail label="Run by">{s.runBy === "agent" ? "Agent" : "Stage"}</Detail>
        <Detail label="Harness">
          {s.connectionId === null && s.runBy === "agent" ? (
            <span className="text-muted">None needed: an agent runs each task</span>
          ) : s.connectionId === null ? (
            <NoHarness onChoose={onChooseHarness} />
          ) : (
            <HarnessConnectionState connectionId={s.connectionId}>
              {kind === null ? harnesses.name(s.connectionId) : <ConnectionLabel kind={kind} machine={machine} label={harnesses.label(s.connectionId)} />}
              {harnesses.retired(s.connectionId) ? <span className="text-muted"> (replaced)</span> : null}
              {harnesses.unconfigured(s.connectionId) ? <span className="text-muted"> (disconnected)</span> : null}
            </HarnessConnectionState>
          )}
        </Detail>
        <Detail label="Model">{configModelText(s.executionConfig)}</Detail>
        <Detail label="Permission">{executionModes(s).permission || "Harness default"}</Detail>
        <Detail label="Mode">{executionModes(s).mode || "Harness default"}</Detail>
        <Detail label="Created">
          <RelTime at={s.createdAt} />
        </Detail>
      </Details>
    </Panel>
  );
}

function RunsPanel({ schedule: s }: { schedule: ScheduleDetail }) {
  return (
    <Panel title="Runs" meta={<span className="tabular">{s.runs.length}</span>} flush>
      {s.runs.length === 0 ? (
        <EmptyState inset>
          {s.paused
            ? "No runs yet. Resume the schedule or use Run now."
            : `No runs yet. The first one ${s.runBy === "agent" ? "spawns" : "starts"} ${s.nextRunAt === null ? "on the next fire" : wallTime(s.nextRunAt, s.tz, { zone: true })}.`}
        </EmptyState>
      ) : (
        <RowList>
          {s.runs.map((r) => (
            <Row key={r.id} bare>
              <RunRow run={r} tz={s.tz} />
            </Row>
          ))}
        </RowList>
      )}
    </Panel>
  );
}

function OutcomeChip({ run }: { run: ScheduleRun }) {
  if (run.task !== null && (run.outcome === "started" || run.outcome === "ready" || run.outcome === "manual")) return <NodeChip task={run.task} />;
  switch (run.outcome) {
    case "skipped":
      return (
        <Chip tone="idle" dot>
          skipped
        </Chip>
      );
    case "missed":
      return (
        <Chip tone="bad" dot>
          missed
        </Chip>
      );
    case "manual":
      return <Chip>run now</Chip>;
    case "started":
      return <Chip>started</Chip>;
    case "ready":
      return <Chip>ready</Chip>;
  }
}

const OUTCOME_TEXT: Record<ScheduleRun["outcome"], string> = {
  started: "Started on schedule",
  ready: "Ready for an agent",
  manual: "Run now",
  skipped: "Skipped: previous run still active",
  missed: "Missed: server was down",
};

function RunRow({ run: r, tz }: { run: ScheduleRun; tz: string }) {
  const gate = useLaunchGate();
  const problem = r.task === null ? null : autoStartProblem(r.task, gate(r.task)) ?? lastErrorText(r.task);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2.5 gap-y-1 px-3 py-row md:grid-cols-[118px_minmax(0,1fr)] md:gap-x-3.5">
      <div className="order-2 justify-self-end md:order-1 md:justify-self-start">
        <OutcomeChip run={r} />
      </div>
      <div className="order-1 min-w-0 md:order-2">
        {r.taskId === null ? (
          <span className={cx("text-body", r.outcome === "missed" ? "text-fg" : "text-muted")}>{OUTCOME_TEXT[r.outcome]}</span>
        ) : (
          <>
            <IdTag id={r.taskId} className="mr-1.5" />
            <TextLink to={`/tasks/${r.taskId}`} className="text-body font-medium break-words">
              {r.task?.title ?? `Task #${r.taskId}`}
            </TextLink>
          </>
        )}
        <div className="mt-0.5 flex flex-wrap gap-x-2.5 gap-y-0.5 font-mono text-meta text-muted">
          <span title={dateTime(r.fireAt)} className="tabular">
            {r.outcome === "manual" ? "ran" : "fire"} {wallTime(r.fireAt, tz)}
          </span>
          <RelTime at={r.at} className="tabular" />
          <ActorLabel work={r} />
          {r.detail === "" ? null : <span>{r.detail}</span>}
          {problem === null ? null : (
            <InlineError truncate className="min-w-0">
              {problem}
            </InlineError>
          )}
        </div>
      </div>
    </div>
  );
}

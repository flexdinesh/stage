import { useMutation } from "@tanstack/react-query";
import { useApi } from "../platform/context.tsx";
import { useHarnesses, useInvalidateWork } from "../api/queries.ts";
import type { Schedule } from "../api/types.ts";
import { dateTime, relativeTime } from "../lib/format.ts";
import { CHECKING_RUN_ACCESS, cronSummary, lastRun, scheduleDestinationBlock, scheduleRunAccess, wallTime } from "../lib/schedules.ts";
import { automationPause } from "../lib/automation.ts";
import { startError } from "../lib/launch.ts";
import { PRIVATE_TITLE, privateWord } from "../lib/visibility.ts";
import { IconPause, IconPlay, IconRepeat } from "./icons.tsx";
import { ProjectLabel } from "./ProjectLabel.tsx";
import { BlockedReason, useAccessRefresh, useDestinationAccess } from "./LaunchGate.tsx";
import { useActiveTeam } from "./access/SessionContext.ts";
import { taskStateTone } from "./StateBadge.tsx";
import { TaskRunLine, iconlessLeadClass } from "./TaskRunLine.tsx";
import { StateLead } from "./trees/TreeNode.tsx";
import { WorkRow, WorkRowsSkeleton, slotClass, type RowItem } from "./WorkRow.tsx";
import { Button, Chip, EmptyState, ErrorText, Hint, IconButton, Row, RowList, TextLink, cx, rowLiftClass, rowTipClass, toneClass } from "./ui.tsx";

/**
 * Run now: why it is disabled (no harness yet, or on Teams v1 no access to a Stage schedule's destination), and the
 * mutation. A refusal is authoritative over a stale enabled button: it says so, refreshes access and never retries.
 */
export function useRunNow(s: Schedule) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const refreshAccess = useAccessRefresh();
  const access = useDestinationAccess();
  const block = scheduleDestinationBlock(s, "run") ?? scheduleRunAccess(s, access) ?? undefined;
  const run = useMutation({
    mutationFn: async () => {
      try {
        return await api.runSchedule(s.id);
      } catch (error) {
        throw startError(error);
      }
    },
    onError: refreshAccess,
    onSettled: invalidate,
  });
  return { run, block };
}

/** "paused" (idle) or a plain "repeat" chip: a schedule has no state of its own, its runs do. */
export function ScheduleChip({ paused }: { paused: boolean }) {
  return paused ? (
    <Chip tone="idle" dot>
      paused
    </Chip>
  ) : (
    <Chip tone="plain">
      <IconRepeat />
      repeat
    </Chip>
  );
}

/** The next fire's exact wall time in the schedule's zone, for a tooltip. */
const nextRunTitle = (at: string, tz: string) => `Next run ${wallTime(at, tz, { zone: true })} (${dateTime(at)} local)`;

/** "next in 3h" with the exact wall time in the schedule's zone on hover; "paused" while paused. */
export function NextRun({ schedule, className }: { schedule: Schedule; className?: string }) {
  if (schedule.paused || schedule.nextRunAt === null) return <span>paused</span>;
  return (
    <span title={nextRunTitle(schedule.nextRunAt, schedule.tz)} className={cx("tabular", className)}>
      next {relativeTime(schedule.nextRunAt)}
    </span>
  );
}

/** Hairline-separated schedule rows (for `Panel flush`). */
export function ScheduleRows({
  schedules,
  emptyText = "No schedules.",
  actions = "full",
}: {
  schedules: Schedule[];
  emptyText?: string;
  actions?: "full" | "run";
}) {
  if (schedules.length === 0) return <EmptyState inset>{emptyText}</EmptyState>;
  return (
    <RowList>
      {schedules.map((s) => (
        <Row key={s.id} bare>
          <ScheduleRow schedule={s} actions={actions} />
        </Row>
      ))}
    </RowList>
  );
}

/** Loading schedule rows. */
export function ScheduleRowsSkeleton({ count = 3 }: { count?: number }) {
  return <WorkRowsSkeleton count={count} label="Loading schedules" />;
}

/** Where a schedule's runs go, as a task's run line; an agent picks its runs up when it names no connection. */
function ScheduleRunLine({ schedule: s }: { schedule: Schedule }) {
  const harnesses = useHarnesses();
  if (s.connectionId === null && s.runBy === "agent") return <span className={iconlessLeadClass}>run by agent</span>;
  if (s.connectionId !== null && !harnesses.loaded) return null;
  const connection = harnesses.connection(s.connectionId);
  return (
    <TaskRunLine
      lead
      task={{
        state: "backlog",
        harness: harnesses.harness(s.connectionId),
        connectionId: s.connectionId,
        connectionActive: connection?.active ?? true,
        connectionLabel: connection?.label ?? "",
        executionConfig: s.executionConfig ?? null,
      }}
      className={rowTipClass}
    />
  );
}

/**
 * A schedule in a list, on the shared work row: active or paused, when it runs and how its last run went, then where
 * its runs go. A healthy last run is wide-only meta; a failed one, or one that holds the next fire back, always shows.
 */
export function ScheduleRow({ schedule: s, actions = "full" }: { schedule: Schedule; actions?: "full" | "run" }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const { run, block: runBlock } = useRunNow(s);
  const pause = useMutation({ mutationFn: () => api.updateSchedule(s.id, { paused: !s.paused }), onSettled: invalidate });
  const error = run.error ?? pause.error;
  // Teams v1: fires paused for authorization, apart from the manual pause (the detail page explains and resumes).
  const held = automationPause(s.automation, "schedule");
  const paused = s.paused || held !== null;
  const privateMark = privateWord(s, useActiveTeam() !== null);
  const resumeBlock = s.paused ? (scheduleDestinationBlock(s, "resume") ?? undefined) : undefined;
  const view = s.lastTaskId === null || s.lastTaskState === null ? null : lastRun(s.lastTaskId, s.lastTaskState, s.runBy);
  const flag = view?.kind === "flag" && s.lastTaskState !== null ? { state: s.lastTaskState, skip: view.skip } : null;
  const quietWord = view?.kind === "quiet" ? view.word : null;
  const nextRunAt = paused ? null : s.nextRunAt;

  const details: RowItem[] = [
    held === null ? null : { key: "held", node: <span title={held.reason} className={rowTipClass}>{held.short}</span> },
    { key: "cron", node: <span title={`${cronSummary(s.cron)}, ${s.tz} time`} className={rowTipClass}>{cronSummary(s.cron)}</span> },
    s.runBy === "agent" && s.connectionId !== null ? { key: "runBy", wide: true, node: <span className={rowTipClass} title="Each run spawns a task for an agent to claim; Stage launches nothing">run by agent</span> } : null,
    s.lastTaskId === null ? null : {
      key: "last",
      wide: flag === null,
      node: (
        <TextLink to={`/tasks/${s.lastTaskId}`} variant="muted" title={`Last run: task #${s.lastTaskId}`} className={rowLiftClass}>
          last #{s.lastTaskId}
          {flag === null ? (quietWord === null ? null : ` ${quietWord}`) : <span className={cx(toneClass(taskStateTone(flag.state)), "text-(--cf)")}> {flag.state.replace("_", " ")}</span>}
        </TextLink>
      ),
    },
  ];

  return (
    <WorkRow
      kind="schedule"
      place={[
        privateMark === null ? null : { key: "private", node: <span className={rowTipClass} title={PRIVATE_TITLE}>{privateMark}</span> },
        { key: "project", node: <ProjectLabel projects={[{ id: s.projectId, title: s.projectTitle }]} linkClassName={rowLiftClass} /> },
      ]}
      age={nextRunAt === null ? null : relativeTime(nextRunAt)}
      ageTitle={nextRunAt === null ? undefined : nextRunTitle(nextRunAt, s.tz)}
      title={
        <TextLink to={`/schedules/${s.id}`} variant="row" className="text-body font-medium break-words">
          {s.title}
        </TextLink>
      }
      status={<StateLead tone="idle" hollow={paused} live={false} ink={!paused}>{paused ? "paused" : "active"}</StateLead>}
      details={details}
      run={<ScheduleRunLine schedule={s} />}
      secondary={actions === "full" ? (
        <BlockedReason reason={resumeBlock}>
          <IconButton small variant="ghost" label={s.paused ? "Resume" : "Pause"} icon={s.paused ? IconPlay : IconPause} busy={pause.isPending} disabled={resumeBlock !== undefined} onClick={() => pause.mutate()} />
        </BlockedReason>
      ) : null}
      main={
        <BlockedReason reason={runBlock}>
          <Button
            small
            busy={run.isPending}
            disabled={runBlock !== undefined}
            onClick={() => run.mutate()}
            className={slotClass}
            {...(runBlock === undefined ? { title: s.runBy === "agent" ? "Spawn a task for an agent to claim now; the regular schedule is unchanged" : "Start a run now; the regular schedule is unchanged" } : {})}
          >
            Run now
          </Button>
        </BlockedReason>
      }
    >
      {flag === null || flag.skip === null || s.paused ? null : <p className={cx(toneClass(taskStateTone(flag.state)), "truncate font-mono text-meta text-(--cf)")}>{flag.skip}</p>}
      {runBlock === undefined || runBlock === CHECKING_RUN_ACCESS ? null : <Hint>{runBlock}</Hint>}
      {error === null ? null : (
        <div className={rowLiftClass}>
          <ErrorText error={error} />
        </div>
      )}
    </WorkRow>
  );
}

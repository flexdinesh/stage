import { useMutation } from "@tanstack/react-query";
import { Link } from "react-router";
import { useApi } from "../platform/context.tsx";
import { useInvalidateWork } from "../api/queries.ts";
import type { Schedule } from "../api/types.ts";
import { dateTime, relativeTime } from "../lib/format.ts";
import { cronSummary, lastRun, scheduleDestinationBlock, scheduleRunAccess, wallTime } from "../lib/schedules.ts";
import { automationPause } from "../lib/automation.ts";
import { startError } from "../lib/launch.ts";
import { PRIVATE_TITLE, privateWord } from "../lib/visibility.ts";
import { IconRepeat } from "./icons.tsx";
import { ProjectLabel } from "./ProjectLabel.tsx";
import { BlockedReason, useAccessRefresh, useDestinationAccess } from "./LaunchGate.tsx";
import { useActiveTeam } from "./access/SessionContext.ts";
import { TaskStateBadge, taskStateTone } from "./StateBadge.tsx";
import { Button, Chip, EmptyState, ErrorText, Row, RowList, Skeleton, SkeletonBar, TextLink, cx, needEdgeClass, rowHoverClass, rowLiftClass, rowTipClass, toneClass } from "./ui.tsx";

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

/** "next in 3h" with the exact wall time in the schedule's zone on hover; "paused" while paused. */
export function NextRun({ schedule, className }: { schedule: Schedule; className?: string }) {
  if (schedule.paused || schedule.nextRunAt === null) return <span>paused</span>;
  return (
    <span title={`Next run ${wallTime(schedule.nextRunAt, schedule.tz, { zone: true })} (${dateTime(schedule.nextRunAt)} local)`} className={cx("tabular", className)}>
      next {relativeTime(schedule.nextRunAt)}
    </span>
  );
}

/** Hairline-separated schedule rows (for `Panel flush`). */
export function ScheduleRows({
  schedules,
  emptyText = "No schedules.",
  showProject = false,
  actions = "full",
}: {
  schedules: Schedule[];
  emptyText?: string;
  showProject?: boolean;
  actions?: "full" | "run";
}) {
  if (schedules.length === 0) return <EmptyState inset>{emptyText}</EmptyState>;
  return (
    <RowList>
      {schedules.map((s) => (
        <Row key={s.id} bare>
          <ScheduleRow schedule={s} showProject={showProject} actions={actions} />
        </Row>
      ))}
    </RowList>
  );
}

function scheduleRowGrid(showProject: boolean): string {
  return cx(
    "grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2.5 gap-y-1.5 px-3 py-row md:gap-x-3.5",
    needEdgeClass(false),
    showProject ? "md:grid-cols-[118px_150px_minmax(0,1fr)_auto_auto]" : "md:grid-cols-[118px_minmax(0,1fr)_auto_auto]",
  );
}

const SCHEDULE_TITLE_WIDTHS = ["w-2/5", "w-1/2", "w-1/3"];

/** Loading schedule rows in the schedule grid: chip, project, title over meta, Run now and Pause. */
export function ScheduleRowsSkeleton({ count = 3, showProject = false }: { count?: number; showProject?: boolean }) {
  return (
    <Skeleton label="Loading schedules">
      <RowList>
        {Array.from({ length: count }, (_, i) => (
          <Row key={i} bare>
            <div className={scheduleRowGrid(showProject)}>
              <div className="order-2 justify-self-end md:order-1 md:justify-self-start">
                <SkeletonBar className="h-[22px] w-20" />
              </div>
              {showProject ? (
                <div className="hidden md:order-2 md:block">
                  <SkeletonBar className="h-3.5 w-20" />
                </div>
              ) : null}
              <div className="order-1 flex min-w-0 flex-col gap-1.5 py-0.5 md:order-2">
                {showProject ? <SkeletonBar className="h-3.5 w-20 md:hidden" /> : null}
                <SkeletonBar className={cx("h-4", SCHEDULE_TITLE_WIDTHS[i % SCHEDULE_TITLE_WIDTHS.length])} />
                <SkeletonBar className="h-3 w-72 max-w-full" />
              </div>
              <div className="order-4 col-span-2 flex gap-1.5 md:col-span-2 md:justify-end">
                <SkeletonBar className="h-control-sm w-20" />
                <SkeletonBar className="h-control-sm w-14" />
              </div>
            </div>
          </Row>
        ))}
      </RowList>
    </Skeleton>
  );
}

/** Same grid as TaskRow: chip column, optional project column, title + mono meta, last-run chip (failed or blocking runs only), actions. */
export function ScheduleRow({
  schedule: s,
  showProject = false,
  actions = "full",
}: {
  schedule: Schedule;
  showProject?: boolean;
  actions?: "full" | "run";
}) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const { run, block: runBlock } = useRunNow(s);
  const pause = useMutation({ mutationFn: () => api.updateSchedule(s.id, { paused: !s.paused }), onSettled: invalidate });
  const underTitle = showProject ? "md:col-span-3 md:col-start-3" : "md:col-span-3 md:col-start-2";
  const error = run.error ?? pause.error;
  // Teams v1: fires paused for authorization, apart from the manual pause (the detail page explains and resumes).
  const held = automationPause(s.automation, "schedule");
  const privateMark = privateWord(s, useActiveTeam() !== null);
  const resumeBlock = s.paused ? (scheduleDestinationBlock(s, "resume") ?? undefined) : undefined;
  // Healthy last runs read as plain meta; failed or fire-blocking ones get the chip (lastRun).
  const view = s.lastTaskId === null || s.lastTaskState === null ? null : lastRun(s.lastTaskId, s.lastTaskState, s.runBy);
  const flag = view?.kind === "flag" && s.lastTaskState !== null ? { state: s.lastTaskState, skip: view.skip } : null;
  const quietWord = view?.kind === "quiet" ? view.word : null;
  const project = [{ id: s.projectId, title: s.projectTitle }];

  return (
    <div className={cx("relative", scheduleRowGrid(showProject), rowHoverClass)}>
      <div className="order-2 justify-self-end md:order-1 md:justify-self-start">
        <ScheduleChip paused={s.paused || held !== null} />
      </div>

      {showProject ? (
        <div className="hidden min-w-0 font-mono text-detail md:order-2 md:block">
          <ProjectLabel projects={project} linkClassName={rowLiftClass} />
        </div>
      ) : null}

      <div className="order-1 min-w-0 md:order-2">
        {showProject ? (
          <div className="mb-0.5 font-mono text-detail md:hidden">
            <ProjectLabel projects={project} wrap linkClassName={rowLiftClass} />
          </div>
        ) : null}
        <TextLink to={`/schedules/${s.id}`} variant="row" className="text-body font-medium break-words">
          {s.title}
        </TextLink>
        <div className="mt-0.5 flex flex-wrap gap-x-2.5 gap-y-0.5 font-mono text-meta text-muted">
          {showProject ? null : <ProjectLabel projects={project} linkClassName={rowLiftClass} />}
          <span>{cronSummary(s.cron)}</span>
          <span>{s.tz}</span>
          {s.runBy === "agent" ? <span className={rowTipClass} title="Each run spawns a task for an agent to claim; Stage launches nothing">run by agent</span> : null}
          {privateMark === null ? null : <span className={rowTipClass} title={PRIVATE_TITLE}>{privateMark}</span>}
          {held === null ? null : <span className={rowTipClass} title={held.reason}>runs paused: {held.short}</span>}
          {held === null ? <NextRun schedule={s} className={rowTipClass} /> : null}
          {flag !== null && flag.skip !== null && !s.paused ? (
            <span className={cx(toneClass(taskStateTone(flag.state)), "text-[var(--cf)]")}>{flag.skip}</span>
          ) : null}
          {s.lastTaskId === null ? null : flag === null ? (
            <TextLink to={`/tasks/${s.lastTaskId}`} variant="muted" title={`Last run: task #${s.lastTaskId}`} className={cx(rowLiftClass, "tabular")}>
              last #{s.lastTaskId}
              {quietWord === null ? null : ` ${quietWord}`}
            </TextLink>
          ) : (
            <TextLink to={`/tasks/${s.lastTaskId}`} variant="muted" className={cx(rowLiftClass, "tabular md:hidden")}>
              last #{s.lastTaskId}{" "}
              <span className={cx(toneClass(taskStateTone(flag.state)), "text-[var(--cf)]")}>{flag.state.replace("_", " ")}</span>
            </TextLink>
          )}
        </div>
      </div>

      <div className="hidden md:order-3 md:block">
        {s.lastTaskId === null || flag === null ? null : (
          <Link
            to={`/tasks/${s.lastTaskId}`}
            title={`Last run: task #${s.lastTaskId}`}
            className={cx(rowLiftClass, "inline-flex items-center gap-1.5 font-mono text-meta text-muted tabular hover:text-fg")}
          >
            last #{s.lastTaskId}
            <TaskStateBadge state={flag.state} current />
          </Link>
        )}
      </div>

      <div className={cx(rowLiftClass, "order-4 col-span-2 flex flex-wrap items-center gap-1.5 md:col-span-1 md:justify-end")}>
        <BlockedReason reason={runBlock} showOnPhone>
          <Button
            small
            busy={run.isPending}
            disabled={runBlock !== undefined}
            onClick={() => run.mutate()}
            {...(runBlock === undefined ? { title: s.runBy === "agent" ? "Spawn a task for an agent to claim now; the regular schedule is unchanged" : "Start a run now; the regular schedule is unchanged" } : {})}
          >
            Run now
          </Button>
        </BlockedReason>
        {actions === "full" ? (
          <BlockedReason reason={resumeBlock}>
            <Button small variant="ghost" busy={pause.isPending} disabled={resumeBlock !== undefined} onClick={() => pause.mutate()}>
              {s.paused ? "Resume" : "Pause"}
            </Button>
          </BlockedReason>
        ) : null}
      </div>

      {error === null ? null : (
        <div className={cx(rowLiftClass, "order-6 col-span-2", underTitle)}>
          <ErrorText error={error} />
        </div>
      )}
    </div>
  );
}

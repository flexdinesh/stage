import { useState } from "react";
import { Link, useSearchParams } from "react-router";
import { useSchedules, useTaskPages, useTasks } from "../api/queries.ts";
import type { Task } from "../api/types.ts";
import { IconPlus } from "../components/icons.tsx";
import { useNewTask } from "../components/NewTask.tsx";
import { CompleteAllActions, CompleteAllFailures, CompletionLinger, useCompleteAll, useCompletionLinger } from "../components/QuickComplete.tsx";
import { useScope } from "../components/Scope.tsx";
import { GROUP_META, GroupPanel, GroupPanelSkeleton, ScheduledRows, StatStrip, useGroupFold } from "../components/TaskGroups.tsx";
import { WorkRowsSkeleton } from "../components/WorkRow.tsx";
import { TaskRows } from "../components/TaskList.tsx";
import { DayGroups } from "../components/DayGroups.tsx";
import { Button, EmptyState, LoadMoreRow, PageHeader, Panel, QueryState, Segmented, Skeleton, buttonClass } from "../components/ui.tsx";
import {
  GROUP_KEYS,
  awaitingReview,
  filterByTree,
  groupTasks,
  parseGroupKey,
  parseTreeFilter,
  type GroupKey,
  type TreeFilter,
} from "../lib/dashboard.ts";
import { pageCount, pageRows } from "../lib/pages.ts";
import { groupWorkspaceSummary } from "../lib/projectGroups.ts";
import { LIVE_STATES } from "../lib/scope.ts";
import { WORK_VIEWS, parseWorkView, recentlyCompletedStart } from "../lib/completed.ts";
import { outcomeAt } from "../lib/tasks.ts";

const TREE_FILTERS: { value: TreeFilter; label: string; short: string }[] = [
  { value: "any", label: "All tasks", short: "Any" },
  { value: "none", label: "Not in a tree", short: "No tree" },
];

/** Stat strip cells (Scheduled lists as a group but has no cell). */
const STAT_GROUPS: readonly GroupKey[] = GROUP_KEYS.filter((k) => k !== "scheduled");

const FOLD_KEY = "stage-tasks-groups";

export function TasksPage() {
  const [params, setParams] = useSearchParams();
  const view = parseWorkView(params.get("view"));
  const tree = parseTreeFilter(params.get("tree"));
  const scope = useScope();
  const newTask = useNewTask();
  const setParam = (key: string, value: string | null) =>
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        if (value === null) next.delete(key);
        else next.set(key, value);
        return next;
      },
      { replace: true },
    );

  return (
    <>
      <PageHeader
        title="Tasks"
        projectTitle={scope.project?.title}
        meta={scope.project === null ? "Tasks across projects" : groupWorkspaceSummary(scope.project)}
        tabRoot
        actions={
          <>
            {scope.project === null ? null : (
              <Link to={`/projects/${scope.project.id}`} className={buttonClass("secondary")}>
                Project settings
              </Link>
            )}
            <Button variant="primary" onClick={() => newTask(scope.projectId ?? undefined)} className="max-md:hidden">
              <IconPlus /> New task
            </Button>
          </>
        }
      />
      <div className="mb-3.5 flex flex-wrap items-center gap-x-3 gap-y-2 max-lg:mt-3.5">
        <Segmented label="Tasks to show" options={WORK_VIEWS} value={view} onChange={(v) => setParam("view", v === "open" ? null : v)} />
        <div className="ml-auto">
          <Segmented label="Tree membership" options={TREE_FILTERS} value={tree} onChange={(v) => setParam("tree", v === "any" ? null : v)} />
        </div>
      </div>
      <CompletionLinger>
        {view === "open" ? (
          <OpenTasks tree={tree} selected={parseGroupKey(params.get("state"))} onSelect={(k) => setParam("state", k)} />
        ) : (
          <PagedTasks key={view} view={view} tree={tree} />
        )}
      </CompletionLinger>
    </>
  );
}

/** Open work: every task (or only those outside trees) by state; tree members link their tree. */
function OpenTasks({ tree, selected, onSelect }: { tree: TreeFilter; selected: GroupKey | null; onSelect: (key: string | null) => void }) {
  const scope = useScope();
  const live = useTasks({ state: [...LIVE_STATES], completed: false, ...scope.query });
  // A row completed here lingers (completed chip, Undo) before leaving; the live query drops it, so this keeps it on hand.
  const [recentFrom] = useState(() => recentlyCompletedStart());
  const recent = useTasks({ completedFrom: recentFrom, ...scope.query });
  const due = useSchedules({ dueWithin: "24h", ...scope.query });
  const schedules = due.data?.schedules ?? [];
  const fold = useGroupFold(FOLD_KEY);
  const { lingering } = useCompletionLinger();

  const lingered = (recent.data?.tasks ?? []).filter((t) => lingering.has(t.id));
  const merged = [...new Map([...(live.data?.tasks ?? []), ...lingered].map((t) => [t.id, t])).values()];
  const all = filterByTree(merged, tree);
  const of = (key: GroupKey, tasks: readonly Task[]) => groupTasks(key, tasks, lingering);
  const completeAll = useCompleteAll(of("done", all).filter((t) => !lingering.has(t.id) && awaitingReview(t, lingering)));

  // Stale is a Dashboard group: here a stale claim stays under Running with its marker.
  const counts: Record<GroupKey, number> = { needs: 0, stale: 0, done: 0, ready: 0, pickup: 0, failed: 0, running: 0, paused: 0, backlog: 0, scheduled: 0 };
  for (const k of GROUP_KEYS) counts[k] = of(k, all).length + (k === "scheduled" ? schedules.length : 0);

  const groups = (selected === null ? GROUP_KEYS : [selected])
    .map((key) => ({ key, list: of(key, all) }))
    .filter(({ key, list }) => selected === key || list.length > 0 || (key === "scheduled" && schedules.length > 0));

  const body = (key: GroupKey, list: Task[]) => {
    if (key === "scheduled") return <ScheduledRows schedules={schedules} emptyText={GROUP_META.scheduled.empty} />;
    return (
      <>
        {key === "done" ? <CompleteAllFailures state={completeAll} /> : null}
        <TaskRows tasks={list} emptyText={GROUP_META[key].empty} showTree />
      </>
    );
  };

  return (
    <QueryState
      isPending={live.isPending}
      error={live.error}
      hasData={live.data !== undefined}
      stale={live.isPlaceholderData}
      skeleton={
        <>
          <StatStrip groups={STAT_GROUPS} meta={GROUP_META} counts={null} selected={selected} onToggle={(k) => onSelect(selected === k ? null : k)} />
          <Skeleton label="Loading tasks">
            <GroupPanelSkeleton />
          </Skeleton>
        </>
      }
    >
      <StatStrip
        groups={STAT_GROUPS}
        meta={GROUP_META}
        counts={counts}
        selected={selected}
        onToggle={(k) => onSelect(selected === k ? null : k)}
      />
      <div className="panel-stack">
        {groups.length === 0 ? (
          <EmptyState inset className="border border-line bg-surface">
            {tree === "none" && merged.length > 0
              ? "Every open task is in a tree. Trees lists them."
              : "No open tasks. Create one with New task, or let an agent plan a tree."}
          </EmptyState>
        ) : (
          groups.map(({ key, list }) => {
            const collapsed = selected !== key && fold.folded(key, list);
            return (
              <GroupPanel
                key={key}
                info={GROUP_META[key]}
                count={list.length + (key === "scheduled" ? schedules.length : 0)}
                collapsed={collapsed}
                {...(selected === key ? {} : { onToggle: () => fold.toggle(key, list) })}
                {...(key === "done" ? { actions: <CompleteAllActions state={completeAll} /> } : {})}
              >
                {body(key, list)}
              </GroupPanel>
            );
          })
        )}
      </div>
    </QueryState>
  );
}

/**
 * Completed: what ended (completed or closed, archived or not), newest first by day. All: every task, newest created
 * first. One panel, a page at a time.
 */
function PagedTasks({ view, tree }: { view: "completed" | "all"; tree: TreeFilter }) {
  const scope = useScope();
  const completed = view === "completed";
  const tasks = useTaskPages({
    ...(completed ? { finished: "true", sort: "completed" } : { finished: "all" }),
    ...(tree === "none" ? { tree: "none" } : {}),
    ...scope.query,
  });
  const pages = tasks.data?.pages ?? [];
  const listed = pageRows(pages.map((p) => p.tasks));
  const total = pages.at(-1)?.total ?? 0;
  const title = completed ? "Completed" : "Tasks";
  const empty =
    tree === "none"
      ? completed
        ? "Nothing completed outside trees."
        : "Nothing here outside trees. Trees lists tree members."
      : completed
        ? "Nothing completed yet. Completed and closed tasks land here, newest first."
        : "No tasks yet. Create one with New task.";
  return (
    <QueryState
      isPending={tasks.isPending}
      error={tasks.isFetchNextPageError ? null : tasks.error}
      hasData={tasks.data !== undefined}
      stale={tasks.isPlaceholderData}
      skeleton={
        <Panel flush title={title}>
          <Skeleton label="Loading tasks">
            <WorkRowsSkeleton />
          </Skeleton>
        </Panel>
      }
    >
      <Panel flush title={title} meta={<span className="tabular">{pageCount(listed.length, total)}</span>}>
        {completed ? (
          <DayGroups items={listed} at={outcomeAt} emptyText={empty}>
            {(rows) => <TaskRows tasks={rows} emptyText="" showTree />}
          </DayGroups>
        ) : (
          <TaskRows tasks={listed} emptyText={empty} showTree />
        )}
        {tasks.hasNextPage ? (
          <LoadMoreRow
            loaded={listed.length}
            total={total}
            pending={tasks.isFetchingNextPage}
            failed={tasks.isFetchNextPageError}
            onLoad={() => void tasks.fetchNextPage()}
          />
        ) : null}
      </Panel>
    </QueryState>
  );
}

import { useState } from "react";
import { Link, useSearchParams } from "react-router";
import { useSchedules, useTaskPages, useTasks } from "../api/queries.ts";
import type { Task } from "../api/types.ts";
import { IconPlus } from "../components/icons.tsx";
import { useNewTask } from "../components/NewTask.tsx";
import { CompleteAllActions, CompleteAllFailures, CompletionLinger, useCompleteAll, useCompletionLinger } from "../components/QuickComplete.tsx";
import { useScope } from "../components/Scope.tsx";
import { GROUP_META, GroupPanel, GroupPanelSkeleton, ScheduledRows, StatStrip, useGroupFold } from "../components/TaskGroups.tsx";
import { CompletedRows, TaskRows, TaskRowsSkeleton } from "../components/TaskList.tsx";
import { OlderCompleted } from "../components/OlderCompleted.tsx";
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
import { scopedPageName } from "../lib/history.ts";
import { pageCount, pageRows } from "../lib/pages.ts";
import { groupWorkspaceSummary } from "../lib/projectGroups.ts";
import { LIVE_STATES } from "../lib/scope.ts";
import { mergeCompleted, completedWindowStart } from "../lib/completed.ts";

/**
 * Open: work not archived and outside finished trees (with the last 7 days completed or closed); Finished: archived
 * tasks and members of completed or closed trees.
 */
type View = "open" | "finished" | "all";

const VIEWS: { value: View; label: string }[] = [
  { value: "open", label: "Open" },
  { value: "finished", label: "Finished" },
  { value: "all", label: "All" },
];

const TREE_FILTERS: { value: TreeFilter; label: string; short: string }[] = [
  { value: "any", label: "All tasks", short: "All" },
  { value: "none", label: "Not in a tree", short: "No tree" },
];

/** Stat strip cells (Scheduled lists as a group but has no cell). */
const STAT_GROUPS: readonly GroupKey[] = GROUP_KEYS.filter((k) => k !== "scheduled");

const FOLD_KEY = "stage-tasks-groups";

const parseView = (v: string | null): View => VIEWS.find((o) => o.value === v)?.value ?? "open";

export function TasksPage() {
  const [params, setParams] = useSearchParams();
  const view = parseView(params.get("view"));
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
        title={scope.project === null ? "Tasks" : <><span className="text-muted">{scope.project.title} / </span>Tasks</>}
        name={scopedPageName("Tasks", scope.project?.title ?? null)}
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
      <div className="mb-3.5 flex flex-wrap items-center gap-x-3 gap-y-2">
        <Segmented label="Tasks to show" options={VIEWS} value={view} onChange={(v) => setParam("view", v === "open" ? null : v)} />
        <div className="ml-auto">
          <Segmented label="Tree membership" options={TREE_FILTERS} value={tree} onChange={(v) => setParam("tree", v === "any" ? null : v)} />
        </div>
      </div>
      <CompletionLinger>
        {view === "open" ? (
          <OpenTasks tree={tree} selected={parseGroupKey(params.get("state"))} onSelect={(k) => setParam("state", k)} />
        ) : (
          <FinishedTasks view={view} tree={tree} />
        )}
      </CompletionLinger>
    </>
  );
}

/** Open work: every task (or only those outside trees) by state; tree members link their tree. */
function OpenTasks({ tree, selected, onSelect }: { tree: TreeFilter; selected: GroupKey | null; onSelect: (key: string | null) => void }) {
  const scope = useScope();
  const scoped = scope.projectId !== null;
  const [since] = useState(() => completedWindowStart());
  // Completed work comes from the window query (and Load older), never from the live one.
  const live = useTasks({ state: [...LIVE_STATES], completed: false, ...scope.query });
  const completed = useTasks({ completedFrom: since, ...scope.query });
  const due = useSchedules({ dueWithin: "24h", ...scope.query });
  const schedules = due.data?.schedules ?? [];
  const fold = useGroupFold(FOLD_KEY);
  const { lingering } = useCompletionLinger();

  const merged = [...new Map([...(live.data?.tasks ?? []), ...(completed.data?.tasks ?? [])].map((t) => [t.id, t])).values()];
  const all = filterByTree(merged, tree);
  const of = (key: GroupKey, tasks: readonly Task[]) => groupTasks(key, tasks, since, lingering);
  const completeAll = useCompleteAll(of("done", all).filter((t) => !lingering.has(t.id) && awaitingReview(t, lingering)));

  // Stale is a Dashboard group: here a stale claim stays under Running with its marker.
  const counts: Record<GroupKey, number> = { needs: 0, stale: 0, done: 0, ready: 0, pickup: 0, failed: 0, running: 0, backlog: 0, scheduled: 0, completed: 0 };
  for (const k of GROUP_KEYS) counts[k] = of(k, all).length + (k === "scheduled" ? schedules.length : 0);

  const groups = (selected === null ? GROUP_KEYS : [selected])
    .map((key) => ({ key, list: of(key, all) }))
    .filter(({ key, list }) => selected === key || list.length > 0 || (key === "scheduled" && schedules.length > 0));

  const body = (key: GroupKey, list: Task[]) => {
    if (key === "completed") {
      return (
        <>
          <CompletedRows items={mergeCompleted(list)} emptyText={GROUP_META.completed.empty} showProject={!scoped} />
          <OlderCompletedTasks since={since} tree={tree} showProject={!scoped} />
        </>
      );
    }
    if (key === "scheduled") return <ScheduledRows schedules={schedules} emptyText={GROUP_META.scheduled.empty} showProject={!scoped} />;
    return (
      <>
        {key === "done" ? <CompleteAllFailures state={completeAll} /> : null}
        <TaskRows tasks={list} emptyText={GROUP_META[key].empty} showProject={!scoped} showTree />
      </>
    );
  };

  return (
    <QueryState
      isPending={live.isPending || completed.isPending}
      error={live.error ?? completed.error}
      hasData={live.data !== undefined && completed.data !== undefined}
      stale={live.isPlaceholderData || completed.isPlaceholderData}
      skeleton={
        <>
          <StatStrip groups={STAT_GROUPS} meta={GROUP_META} counts={null} selected={selected} onToggle={(k) => onSelect(selected === k ? null : k)} />
          <Skeleton label="Loading tasks">
            <GroupPanelSkeleton showProject={!scoped} />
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
      <div className="flex flex-col gap-3.5">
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

/** Completed or closed before the window, newest first, a page at a time on request. */
function OlderCompletedTasks({ since, tree, showProject }: { since: string; tree: TreeFilter; showProject: boolean }) {
  const scope = useScope();
  const [requested, setRequested] = useState(false);
  const older = useTaskPages(
    { completed: true, completedBefore: since, sort: "completed", ...(tree === "none" ? { tree: "none" } : {}), ...scope.query },
    { enabled: requested },
  );
  const pages = older.data?.pages ?? [];
  const rows = pageRows(pages.map((p) => p.tasks));
  const loaded = requested && older.data !== undefined;
  return (
    <OlderCompleted
      since={since}
      loaded={loaded}
      count={rows.length}
      total={pages.at(-1)?.total ?? 0}
      more={older.hasNextPage}
      pending={loaded ? older.isFetchingNextPage : older.isFetching}
      failed={loaded ? older.isFetchNextPageError : older.isError}
      error={older.error}
      onLoad={() => (loaded ? void older.fetchNextPage() : requested ? void older.refetch() : setRequested(true))}
    >
      <CompletedRows items={mergeCompleted(rows)} emptyText="" showProject={showProject} />
    </OlderCompleted>
  );
}

/** Finished or all work: every task (or only those outside trees) in one panel, a page at a time. */
function FinishedTasks({ view, tree }: { view: "finished" | "all"; tree: TreeFilter }) {
  const scope = useScope();
  const scoped = scope.projectId !== null;
  const tasks = useTaskPages({ finished: view === "finished" ? "true" : "all", ...(tree === "none" ? { tree: "none" } : {}), ...scope.query });
  const pages = tasks.data?.pages ?? [];
  const listed = pageRows(pages.map((p) => p.tasks));
  const total = pages.at(-1)?.total ?? 0;
  const empty =
    tree === "none"
      ? "Nothing here outside trees. Trees lists tree members."
      : view === "finished"
        ? "Nothing finished. Archived tasks and tasks of completed or closed trees land here."
        : "No tasks yet. Create one with New task.";
  return (
    <QueryState
      isPending={tasks.isPending}
      error={tasks.isFetchNextPageError ? null : tasks.error}
      hasData={tasks.data !== undefined}
      stale={tasks.isPlaceholderData}
      skeleton={
        <Panel flush title="Tasks">
          <Skeleton label="Loading tasks">
            <TaskRowsSkeleton showProject={!scoped} />
          </Skeleton>
        </Panel>
      }
    >
      <Panel flush title="Tasks" meta={<span className="tabular">{pageCount(listed.length, total)}</span>}>
        <TaskRows tasks={listed} emptyText={empty} showProject={!scoped} showTree />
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

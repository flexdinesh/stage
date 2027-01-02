import { useState } from "react";
import { Link } from "react-router";
import { useNotes, useProjects, useSchedules, useHarnesses, useTasks, useTrees } from "../api/queries.ts";
import type { Task } from "../api/types.ts";
import { IconCheck } from "../components/icons.tsx";
import { OverloadNotices } from "../components/MachineLoad.tsx";
import { MachineText } from "../components/MachineText.tsx";
import { StepsForYou } from "../components/Notes.tsx";
import { useScope } from "../components/Scope.tsx";
import { GROUP_META, GroupPanel, GroupPanelSkeleton, StatCount, useGroupFold } from "../components/TaskGroups.tsx";
import { TaskRows } from "../components/TaskList.tsx";
import { TreeItem } from "../components/trees/TreeItem.tsx";
import { TreeRowsSkeleton } from "../components/trees/TreeRow.tsx";
import { useStatusItems } from "../components/StatusItems.ts";
import { CompleteAllActions, CompleteAllFailures, CompletionLinger, useCompleteAll, useCompletionLinger } from "../components/QuickComplete.tsx";
import { QUIET_GROUPS, awaitingReview, dashboardGroups, dashboardProblems, groupTasks, harnessNotice, needsYouCount, type GroupKey } from "../lib/dashboard.ts";
import { MACHINES_PATH, connectionSettingsPath } from "../lib/machinePages.ts";
import { groupWorkspaceSummary } from "../lib/projectGroups.ts";
import { recentlyCompletedStart } from "../lib/completed.ts";
import { LIVE_STATES } from "../lib/scope.ts";
import { Alert, AppButton, PageHeader, QueryState, RowList, SectionHeading, Skeleton, SkeletonLine, TextLink, buttonClass, type ChipTone } from "../components/ui.tsx";
import { useSessionDestination } from "../lib/hostState.ts";
import { useNow } from "../lib/now.ts";

/** Per-device collapsed groups (`GroupFold`). */
const FOLD_KEY = "stage-dashboard-groups";

function NeedsOpenLink({ tasks }: { tasks: Task[] }) {
  // App links open one session, so only a lone task (with no tree beside it) gets one.
  const destination = useSessionDestination();
  const { kindName } = useHarnesses();
  const href = tasks.length === 1 ? (tasks[0] === undefined ? null : destination(tasks[0])) : null;
  if (href === null || !tasks[0]) return null;
  return (
    <AppButton href={href} small variant="ghost">
      Open in {kindName(tasks[0].harness)}
    </AppButton>
  );
}

const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"}`;

type InFlightCell = { key: GroupKey; label: string; tone: ChipTone; count: number | null };

/**
 * Queued work that asks nothing, outside trees (a tree shows through its row): counts that open the Tasks view filtered
 * to them. A null count is loading.
 */
function InFlight({ cells }: { cells: InFlightCell[] }) {
  return (
    <section aria-labelledby="in-flight-heading" className="mt-6">
      <SectionHeading id="in-flight-heading" title="In flight" meta="no action needed" />
      <ul className="grid grid-cols-2 overflow-clip rounded-panel border border-line bg-surface">
        {cells.map((c) => (
          <li key={c.key} className="border-r border-line last:border-r-0">
            <Link
              to={`/tasks?state=${c.key}&tree=none`}
              className="flex flex-col gap-1 px-3 py-2.5 transition-colors duration-150 hover:bg-panel"
            >
              <StatCount tone={c.tone} count={c.count} />
              <span className="label-caps text-muted">{c.label}</span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}

/**
 * Below the page title: "Connect a harness" while none is set up, else one alert per connection problem
 * (every set-up connection on every machine, read on its machine), linking to Settings. Planning never
 * waits on a connection.
 */
function HarnessNotices() {
  const harnesses = useHarnesses();
  // The server's view (a set-up connection of any harness), as the status items use: a disconnected harness stays quiet.
  const notice = harnessNotice(harnesses.loaded ? harnesses.list : null);
  const { items } = useStatusItems();
  if (notice === "connect") {
    return (
      <Alert tone="need" className="mb-3.5 max-lg:mt-3.5">
        <TextLink variant="rest" to={MACHINES_PATH}>Connect a harness</TextLink> to start tasks.
      </Alert>
    );
  }
  const problems = dashboardProblems(items);
  if (problems.length === 0) return null;
  return (
    <div className="mb-3.5 flex flex-col gap-2 max-lg:mt-3.5">
      {problems.map((p) => (
        <Alert key={p.key} tone={p.tone}>
          <MachineText text={p.label} machine={p.machine} />. <TextLink variant="rest" to={connectionSettingsPath(Number(p.key))}>Fix in Machines</TextLink>
        </Alert>
      ))}
    </div>
  );
}

export function DashboardPage() {
  return (
    <CompletionLinger>
      <Dashboard />
    </CompletionLinger>
  );
}

function Dashboard() {
  const scope = useScope();
  const projects = useProjects();
  const tasks = useTasks({ state: [...LIVE_STATES], completed: false, ...scope.query });
  // Rows completed here linger in Awaiting review (completed chip, Undo) before leaving; the live query drops
  // completed tasks, so the recently completed keep them on hand.
  const [recentFrom] = useState(() => recentlyCompletedStart());
  const recent = useTasks({ completedFrom: recentFrom, ...scope.query });
  const trees = useTrees(scope.query);
  const dueSchedules = useSchedules({ dueWithin: "24h", ...scope.query });
  // Manual steps agents left on tasks; other notes stay on the Notes page. Read for every project: folding the section
  // under one project also records the others' steps.
  const notes = useNotes({ unticked: true });
  const allStepNotes = (notes.data?.notes ?? []).filter((n) => n.taskId !== null);
  const stepNotes = allStepNotes.filter((n) => scope.projectId === null || n.projectId === scope.projectId);
  const steps = stepNotes.reduce((sum, n) => sum + n.unticked, 0);
  const fold = useGroupFold(FOLD_KEY);
  const { lingering } = useCompletionLinger();
  const lingered = (recent.data?.tasks ?? []).filter((t) => lingering.has(t.id));
  // A claim turns stale between refetches: regroup each minute while any claim is open.
  const all = [...new Map([...(tasks.data?.tasks ?? []), ...lingered].map((t) => [t.id, t])).values()];
  const now = useNow(60_000, all.some((t) => t.agentRun?.active === true));
  // Tree members show only through their tree's row.
  const loose = all.filter((t) => t.treeId === null);
  const of = (key: GroupKey) => groupTasks(key, loose, lingering, now);
  const completeAll = useCompleteAll(loose.filter((t) => !lingering.has(t.id) && awaitingReview(t, lingering)));

  // The harness notice sits above the work, so both land together.
  const harnesses = useHarnesses();
  const noticed = harnesses.loaded || harnesses.error !== null;
  const pending = tasks.isPending || trees.isPending || notes.isPending || !noticed;
  const loaded = tasks.data !== undefined && trees.data !== undefined && noticed;
  const groups = dashboardGroups(all, trees.data?.trees ?? [], lingering, now);
  const owed = needsYouCount(groups);
  const projectCount = projects.data?.projects.length;
  const where =
    scope.project !== null
      ? groupWorkspaceSummary(scope.project)
      : projectCount === undefined
        ? null
        : `${projectCount} project${projectCount === 1 ? "" : "s"}`;
  const metaText = [loaded ? (owed > 0 ? `${owed} need${owed === 1 ? "s" : ""} you` : steps > 0 ? null : "nothing needs you") : null, loaded && steps > 0 ? `${plural(steps, "step")} for you` : null, where]
    .filter((s) => s !== null)
    .join(" · ");
  // Loading holds the meta line's height so the header does not grow when the counts land.
  const meta = loaded ? metaText : <SkeletonLine className="w-44" />;
  const inFlight = (ready: boolean): InFlightCell[] => [
    { key: "scheduled", label: "Scheduled · 24h", tone: "idle", count: ready ? (dueSchedules.data?.schedules.length ?? 0) : null },
    { key: "backlog", label: "Backlog", tone: "idle", count: ready ? of("backlog").length : null },
  ];

  const panel = ({ key, trees: groupTrees, tasks: list }: (typeof groups)[number]) => {
    // A collapsed Needs input reopens on a new question, a tree member's included.
    const treeIds = new Set(groupTrees.map((t) => t.id));
    const folding = [...list, ...all.filter((t) => t.state === "needs_input" && t.treeId !== null && treeIds.has(t.treeId))];
    const collapsed = fold.folded(key, folding);
    return (
      <GroupPanel
        key={key}
        info={GROUP_META[key]}
        count={groupTrees.length + list.length}
        meta={groupTrees.length === 0 || list.length === 0 ? undefined : `${plural(groupTrees.length, "tree")} · ${plural(list.length, "task")}`}
        collapsed={collapsed}
        onToggle={() => fold.toggle(key, folding)}
        {...(key === "needs" && groupTrees.length === 0 ? { actions: <NeedsOpenLink tasks={list} /> } : {})}
        {...(key === "done" ? { actions: <CompleteAllActions state={completeAll} /> } : {})}
      >
        {key === "done" ? <CompleteAllFailures state={completeAll} /> : null}
        {groupTrees.length === 0 ? null : (
          <RowList>
            {groupTrees.map((t) => (
              <TreeItem key={t.id} tree={t} />
            ))}
          </RowList>
        )}
        {list.length === 0 ? null : (
          <div className={groupTrees.length === 0 ? undefined : "border-t border-line"}>
            {/* Stale lists tree members on their own: each names its tree. */}
            <TaskRows tasks={list} emptyText={GROUP_META[key].empty} showTree={key === "stale"} />
          </div>
        )}
      </GroupPanel>
    );
  };

  return (
    <>
      <PageHeader
        title="Dashboard"
        projectTitle={scope.project?.title}
        tabRoot
        {...(meta === "" ? {} : { meta })}
        actions={scope.project === null ? undefined : (
          <Link to={`/projects/${scope.project.id}`} className={buttonClass("secondary")}>
            Project settings
          </Link>
        )}
      />
      {pending ? null : <><HarnessNotices /><OverloadNotices /></>}
      <QueryState
        isPending={pending}
        error={tasks.error ?? trees.error}
        hasData={loaded}
        stale={tasks.isPlaceholderData || trees.isPlaceholderData}
        skeleton={
          <>
            <Skeleton label="Loading dashboard">
              <div className="panel-stack">
                <GroupPanelSkeleton />
                <TreeRowsSkeleton count={2} />
              </div>
            </Skeleton>
            <InFlight cells={inFlight(false)} />
          </>
        }
      >
        {steps === 0 && groups.every((g) => QUIET_GROUPS.includes(g.key)) ? (
          <div className="page-panel mb-3.5 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-panel border border-line bg-surface px-4 py-5">
            <span className="text-ok">
              <IconCheck />
            </span>
            <div className="min-w-0 flex-1">
              <p className="text-title font-semibold">Nothing needs you{scope.project === null ? "" : ` in ${scope.project.title}`}.</p>
              <p className="mt-0.5 text-small text-muted">Questions, stale claims, finished runs to review, failures and ready starts land here.</p>
            </div>
            <Link to="/tasks" className={buttonClass("secondary")}>
              Browse tasks
            </Link>
          </div>
        ) : null}
        <div className="panel-stack">
          {/* Steps for you sits under Needs input, or leads when nothing does. */}
          {groups.filter((g) => g.key === "needs").map(panel)}
          <StepsForYou notes={stepNotes} all={allStepNotes} />
          {groups.filter((g) => g.key !== "needs").map(panel)}
        </div>
        <InFlight cells={inFlight(true)} />
      </QueryState>
    </>
  );
}

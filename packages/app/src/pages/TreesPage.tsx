import { Link, useSearchParams } from "react-router";
import { useTreePages, useTrees } from "../api/queries.ts";
import type { TreeSummary } from "../api/types.ts";
import { useScope } from "../components/Scope.tsx";
import { GroupPanel, StatStrip, type GroupMeta } from "../components/TaskGroups.tsx";
import { TreeItem } from "../components/trees/TreeItem.tsx";
import { TreeRowsSkeleton } from "../components/trees/TreeRow.tsx";
import { DayGroups } from "../components/DayGroups.tsx";
import { EmptyState, LoadMoreRow, PageHeader, Panel, QueryState, RowList, Segmented, buttonClass } from "../components/ui.tsx";
import { pageCount, pageRows } from "../lib/pages.ts";
import { groupWorkspaceSummary } from "../lib/projectGroups.ts";
import { WORK_VIEWS, parseWorkView } from "../lib/completed.ts";
import { OPEN_TREE_GROUPS, byTreeGroup, parseTreeGroup, treeGroup, type TreeGroupKey } from "../lib/trees.ts";

/** Stat strip cells and filtered panel titles; a tree counts under its most pressing next step. */
const TREE_GROUP_META: Record<TreeGroupKey, GroupMeta> = {
  needs: { title: "Needs input", stat: "Needs input", short: "need", tone: "need", waits: true, empty: "No tree is waiting on you." },
  done: { title: "Awaiting review", stat: "Review", short: "review", tone: "review", empty: "No tree has finished runs to review." },
  ready: { title: "Ready", stat: "Ready", short: "ready", tone: "idle", empty: "No tree has tasks ready to start." },
  failed: { title: "Failed", stat: "Failed", short: "fail", tone: "bad", empty: "No tree has failed, interrupted or cancelled tasks." },
  running: { title: "Running", stat: "Running", short: "run", tone: "run", live: true, empty: "No tree is running." },
  paused: { title: "Paused", stat: "Paused", short: "paused", tone: "idle", halted: true, empty: "No tree is paused." },
  waiting: { title: "Waiting", stat: "Waiting", short: "wait", tone: "idle", empty: "No tree is waiting on needs." },
  completed: { title: "Completed", stat: "Completed", short: "done", tone: "ok", empty: "No tree is completed." },
};

export function TreesPage() {
  const [params, setParams] = useSearchParams();
  const view = parseWorkView(params.get("view"));
  const scope = useScope();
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
        title="Trees"
        projectTitle={scope.project?.title}
        meta={scope.project === null ? "Plans of dependent tasks across projects" : groupWorkspaceSummary(scope.project)}
        tabRoot
        actions={scope.project === null ? undefined : (
          <Link to={`/projects/${scope.project.id}`} className={buttonClass("secondary")}>
            Project settings
          </Link>
        )}
      />
      <div className="mb-3.5 flex flex-wrap items-center gap-x-3 gap-y-2 max-lg:mt-3.5">
        <Segmented label="Trees to show" options={WORK_VIEWS} value={view} onChange={(v) => setParam("view", v === "open" ? null : v)} />
      </div>
      {view === "open" ? (
        <OpenTrees selected={parseTreeGroup(params.get("state"))} onSelect={(k) => setParam("state", k)} />
      ) : (
        <PagedTrees key={view} view={view} />
      )}
    </>
  );
}

/** Trees with work left, most pressing first; a stat cell filters to one group. */
function OpenTrees({ selected, onSelect }: { selected: TreeGroupKey | null; onSelect: (key: string | null) => void }) {
  const scope = useScope();
  const trees = useTrees(scope.query);
  const open = trees.data?.trees ?? [];
  const counts: Record<TreeGroupKey, number> = { needs: 0, done: 0, ready: 0, failed: 0, running: 0, paused: 0, waiting: 0, completed: 0 };
  for (const t of open) counts[treeGroup(t)]++;
  const active = byTreeGroup(open);

  return (
    <QueryState
      isPending={trees.isPending}
      error={trees.error}
      hasData={trees.data !== undefined}
      stale={trees.isPlaceholderData}
      skeleton={
        <>
          <StatStrip groups={OPEN_TREE_GROUPS} meta={TREE_GROUP_META} counts={null} selected={selected} onToggle={(k) => onSelect(selected === k ? null : k)} />
          <Panel flush title="Active">
            <TreeRowsSkeleton />
          </Panel>
        </>
      }
    >
      <StatStrip
        groups={OPEN_TREE_GROUPS}
        meta={TREE_GROUP_META}
        counts={counts}
        selected={selected}
        onToggle={(k) => onSelect(selected === k ? null : k)}
      />
      <div className="panel-stack">
        {selected === null ? (
          <Panel flush title="Active" meta={<span className="tabular">{active.length}</span>}>
            <TreeList trees={active} emptyText="No active trees. Use Add to tree from a task to create one." />
          </Panel>
        ) : (
          <GroupPanel info={TREE_GROUP_META[selected]} count={counts[selected]}>
            <TreeList trees={active.filter((t) => treeGroup(t) === selected)} emptyText={TREE_GROUP_META[selected].empty} />
          </GroupPanel>
        )}
      </div>
    </QueryState>
  );
}

/**
 * Completed: trees that ended (completed or closed, archived or not), newest first by day. All: every tree, newest
 * created first. One panel, a page at a time.
 */
function PagedTrees({ view }: { view: "completed" | "all" }) {
  const scope = useScope();
  const completed = view === "completed";
  const trees = useTreePages({ ...(completed ? { status: "finished", sort: "completed" } : { status: "all" }), ...scope.query });
  const pages = trees.data?.pages ?? [];
  const list = pageRows(pages.map((p) => p.trees));
  const total = pages.at(-1)?.total ?? 0;
  const title = completed ? "Completed" : "Trees";
  const empty = completed ? "Nothing completed yet. Completed and closed trees land here, newest first." : "No trees yet. Let an agent plan one.";
  return (
    <QueryState
      isPending={trees.isPending}
      error={trees.isFetchNextPageError ? null : trees.error}
      hasData={trees.data !== undefined}
      stale={trees.isPlaceholderData}
      skeleton={
        <Panel flush title={title}>
          <TreeRowsSkeleton />
        </Panel>
      }
    >
      <Panel flush title={title} meta={<span className="tabular">{pageCount(list.length, total)}</span>}>
        {completed ? (
          <DayGroups items={list} at={(t) => t.completedAt} emptyText={empty}>
            {(rows) => <TreeList trees={rows} emptyText="" />}
          </DayGroups>
        ) : (
          <TreeList trees={list} emptyText={empty} />
        )}
        {trees.hasNextPage ? (
          <LoadMoreRow
            loaded={list.length}
            total={total}
            pending={trees.isFetchingNextPage}
            failed={trees.isFetchNextPageError}
            onLoad={() => void trees.fetchNextPage()}
          />
        ) : null}
      </Panel>
    </QueryState>
  );
}

function TreeList({ trees, emptyText }: { trees: readonly TreeSummary[]; emptyText: string }) {
  if (trees.length === 0) return <EmptyState inset>{emptyText}</EmptyState>;
  return (
    <RowList>
      {trees.map((t) => (
        <TreeItem key={t.id} tree={t} />
      ))}
    </RowList>
  );
}

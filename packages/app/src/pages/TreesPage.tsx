import { useState } from "react";
import { Link, useSearchParams } from "react-router";
import { useTreePages, useTrees } from "../api/queries.ts";
import type { TreeSummary } from "../api/types.ts";
import { useScope } from "../components/Scope.tsx";
import { GroupPanel, StatStrip, useGroupFold, type GroupMeta } from "../components/TaskGroups.tsx";
import { TreeItem } from "../components/trees/TreeItem.tsx";
import { TreeRowsSkeleton } from "../components/trees/TreeRow.tsx";
import { OlderCompleted } from "../components/OlderCompleted.tsx";
import { EmptyState, LoadMoreRow, PageHeader, Panel, QueryState, RowList, Segmented, buttonClass } from "../components/ui.tsx";
import { scopedPageName } from "../lib/history.ts";
import { pageCount, pageRows } from "../lib/pages.ts";
import { groupWorkspaceSummary } from "../lib/projectGroups.ts";
import { completedWindowStart } from "../lib/completed.ts";
import { TREE_GROUP_KEYS, byTreeGroup, parseTreeGroup, treeGroup, type TreeGroupKey } from "../lib/trees.ts";

/** Open: trees with work left (with the last 7 days completed); Finished: completed, closed or archived trees. */
type View = "open" | "finished" | "all";

const VIEWS: { value: View; label: string }[] = [
  { value: "open", label: "Open" },
  { value: "finished", label: "Finished" },
  { value: "all", label: "All" },
];

const parseView = (v: string | null): View => VIEWS.find((o) => o.value === v)?.value ?? "open";

/** Stat strip cells and filtered panel titles; a tree counts under its most pressing next step. */
const TREE_GROUP_META: Record<TreeGroupKey, GroupMeta> = {
  needs: { title: "Needs input", stat: "Needs input", short: "need", tone: "need", empty: "No tree is waiting on you." },
  done: { title: "Awaiting review", stat: "Review", short: "review", tone: "done", empty: "No tree has finished runs to review." },
  ready: { title: "Ready", stat: "Ready", short: "ready", tone: "idle", empty: "No tree has tasks ready to start." },
  failed: { title: "Failed", stat: "Failed", short: "fail", tone: "bad", empty: "No tree has failed, interrupted or cancelled tasks." },
  running: { title: "Running", stat: "Running", short: "run", tone: "run", live: true, empty: "No tree is running." },
  waiting: { title: "Waiting", stat: "Waiting", short: "wait", tone: "idle", empty: "No tree is waiting on needs." },
  completed: { title: "Completed · last 7 days", stat: "Completed", short: "done", tone: "ok", empty: "No tree completed in the last 7 days." },
};

const FOLD_KEY = "stage-trees-groups";

export function TreesPage() {
  const [params, setParams] = useSearchParams();
  const view = parseView(params.get("view"));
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
        title={scope.project === null ? "Trees" : <><span className="text-muted">{scope.project.title} / </span>Trees</>}
        name={scopedPageName("Trees", scope.project?.title ?? null)}
        meta={scope.project === null ? "Plans of dependent tasks across projects" : groupWorkspaceSummary(scope.project)}
        tabRoot
        actions={scope.project === null ? undefined : (
          <Link to={`/projects/${scope.project.id}`} className={buttonClass("secondary")}>
            Project settings
          </Link>
        )}
      />
      <div className="mb-3.5 flex flex-wrap items-center gap-x-3 gap-y-2">
        <Segmented label="Trees to show" options={VIEWS} value={view} onChange={(v) => setParam("view", v === "open" ? null : v)} />
      </div>
      {view === "open" ? (
        <OpenTrees selected={parseTreeGroup(params.get("state"))} onSelect={(k) => setParam("state", k)} />
      ) : (
        <FinishedTrees view={view} />
      )}
    </>
  );
}

/** Open trees: Active (most pressing first) and Completed in the window; a stat cell filters to one group. */
function OpenTrees({ selected, onSelect }: { selected: TreeGroupKey | null; onSelect: (key: string | null) => void }) {
  const scope = useScope();
  const [since] = useState(() => completedWindowStart());
  // Trees with work left, plus trees completed inside the window.
  const trees = useTrees({ completedFrom: since, ...scope.query });
  const fold = useGroupFold(FOLD_KEY);

  const open = (trees.data?.trees ?? []).filter((t) => t.status === "open");
  const counts: Record<TreeGroupKey, number> = { needs: 0, done: 0, ready: 0, failed: 0, running: 0, waiting: 0, completed: 0 };
  for (const t of open) counts[treeGroup(t)]++;
  const active = byTreeGroup(open.filter((t) => treeGroup(t) !== "completed"));
  const completed = open.filter((t) => treeGroup(t) === "completed").toSorted((a, b) => (b.completedAt ?? "").localeCompare(a.completedAt ?? ""));
  const collapsed = fold.folded("completed", []);

  return (
    <QueryState
      isPending={trees.isPending}
      error={trees.error}
      hasData={trees.data !== undefined}
      stale={trees.isPlaceholderData}
      skeleton={
        <>
          <StatStrip groups={TREE_GROUP_KEYS} meta={TREE_GROUP_META} counts={null} selected={selected} onToggle={(k) => onSelect(selected === k ? null : k)} />
          <Panel flush title="Active">
            <TreeRowsSkeleton />
          </Panel>
        </>
      }
    >
      <StatStrip
        groups={TREE_GROUP_KEYS}
        meta={TREE_GROUP_META}
        counts={counts}
        selected={selected}
        onToggle={(k) => onSelect(selected === k ? null : k)}
      />
      <div className="flex flex-col gap-3.5">
        {selected === null ? (
          <>
            <Panel flush title="Active" meta={<span className="tabular">{active.length}</span>}>
              <TreeList trees={active} emptyText="No active trees. Use Add to tree from a task to create one." />
            </Panel>
            {completed.length === 0 ? null : (
              <GroupPanel
                info={TREE_GROUP_META.completed}
                count={completed.length}
                collapsed={collapsed}
                onToggle={() => fold.toggle("completed", [])}
              >
                <TreeList trees={completed} emptyText={TREE_GROUP_META.completed.empty} />
                <OlderCompletedTrees since={since} />
              </GroupPanel>
            )}
          </>
        ) : (
          <GroupPanel info={TREE_GROUP_META[selected]} count={counts[selected]}>
            <TreeList
              trees={selected === "completed" ? completed : active.filter((t) => treeGroup(t) === selected)}
              emptyText={TREE_GROUP_META[selected].empty}
            />
            {selected === "completed" ? <OlderCompletedTrees since={since} /> : null}
          </GroupPanel>
        )}
      </div>
    </QueryState>
  );
}

/** Open trees completed before the window, newest completion first, a page at a time on request. */
function OlderCompletedTrees({ since }: { since: string }) {
  const scope = useScope();
  const [requested, setRequested] = useState(false);
  const older = useTreePages({ status: "completed", completedBefore: since, sort: "completed", ...scope.query }, { enabled: requested });
  const pages = older.data?.pages ?? [];
  const rows = pageRows(pages.map((p) => p.trees));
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
      <TreeList trees={rows} emptyText="" />
    </OlderCompleted>
  );
}

/** Finished or all trees in one panel, newest created first (the API's order), a page at a time. */
function FinishedTrees({ view }: { view: "finished" | "all" }) {
  const scope = useScope();
  // Finished trees: completed, closed, archived, or every member completed or closed.
  const trees = useTreePages({ status: view, ...scope.query });
  const pages = trees.data?.pages ?? [];
  const list = pageRows(pages.map((p) => p.trees));
  const total = pages.at(-1)?.total ?? 0;
  const empty = view === "finished" ? "Nothing finished. Completed, closed and archived trees land here." : "No trees yet. Let an agent plan one.";
  return (
    <QueryState
      isPending={trees.isPending}
      error={trees.isFetchNextPageError ? null : trees.error}
      hasData={trees.data !== undefined}
      stale={trees.isPlaceholderData}
      skeleton={
        <Panel flush title="Trees">
          <TreeRowsSkeleton />
        </Panel>
      }
    >
      <Panel flush title="Trees" meta={<span className="tabular">{pageCount(list.length, total)}</span>}>
        <TreeList trees={list} emptyText={empty} />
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

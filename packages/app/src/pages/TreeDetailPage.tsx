import { useMutation } from "@tanstack/react-query";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { ApiError } from "../api/client.ts";
import { useInvalidateWork, useTree } from "../api/queries.ts";
import type { Review, TreeDetail } from "../api/types.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { useMarkNotificationGroupsRead } from "../components/Notifications.tsx";
import { IconBack, IconMore, IconPlus, IconProject, IconTree, IconArchive, IconCheck, IconClose, IconPencil, IconTrash, IconUndo } from "../components/icons.tsx";
import { useNewTask } from "../components/NewTask.tsx";
import { AddExistingTaskDrawer } from "../components/trees/AddExistingTaskDrawer.tsx";
import { BlockedReason, useStartReadyTasks } from "../components/LaunchGate.tsx";
import { TreeActivity } from "../components/trees/TreeActivity.tsx";
import { TreeSkeleton } from "../components/PageSkeletons.tsx";
import { CompactTreeCounts, TreeCountStrip, TreeStateBar } from "../components/trees/TreeCounts.tsx";
import { TreeSpread } from "../components/trees/TreeSpread.tsx";
import { TreeWhoRuns } from "../components/WhoRuns.tsx";
import { TreePauseNotice, treePauseButton, usePauseTree } from "../components/Pause.tsx";
import { TreeRunTarget, treeHasTargets } from "../components/RunTarget.tsx";
import { JournalPanel } from "../components/Journal.tsx";
import { TreeNodePanel } from "../components/trees/TreeNodePanel.tsx";
import { TreeGraph } from "../components/trees/TreeGraph.tsx";
import type { GraphZoom } from "../components/trees/useGraphZoom.ts";
import { TreeView } from "../components/trees/TreeView.tsx";
import { Alert, Button, Chip, ConfirmDialog, Detail, Details, EmptyState, ErrorText, Hint, IconButton, Input, Menu, MenuItem, MenuSeparator, Muted, PageHeader, Panel, PhoneMenuItem, PhonePageMenu, Segmented, buttonClass, cx, useMenu, type IconComponent } from "../components/ui.tsx";
import { useIdParam } from "../lib/params.ts";
import { dateTime, relativeTime, shortDate } from "../lib/format.ts";
import { finishedByLabel, REVIEW_LABELS, REVIEW_MEANING } from "../lib/tasks.ts";
import { closeBlocker, countMembers, pickedTask, runByLabel, treeClosed, treeCompleted, treeOutcomeChip, treePaused, treeProjectRefs, treeProjects, treeRollup, treeShortProject } from "../lib/trees.ts";
import { ProjectLabel } from "../components/ProjectLabel.tsx";
import { PRIVATE_TITLE, privateWord } from "../lib/visibility.ts";
import { ProjectIcon } from "../components/ProjectIcon.tsx";
import { useActiveTeam } from "../components/access/SessionContext.ts";
import type { TrailSegment } from "../components/navContext.ts";

/** A tree trail's project step: the project glyph and its one project (linked), else `2 projects`. */
function projectStep(tree: TreeDetail): TrailSegment {
  const refs = treeProjectRefs(tree);
  const [only] = refs;
  if (only === undefined) return { label: treeShortProject(tree) };
  if (refs.length !== 1 || only.id === null) return { label: treeShortProject(tree), icon: <IconProject /> };
  return { label: treeShortProject(tree), icon: <ProjectIcon id={only.id} title={only.title} />, to: `/projects/${only.id}` };
}
import { FinishTreeDrawer } from "../components/trees/FinishTree.tsx";
import { CopyLink, type LinkSubject, CopyLinkItem } from "../components/StageLinks.tsx";
import { NotFoundPage } from "./NotFoundPage.tsx";

// Beside its Review label under who runs it; phone cells shorten so the row stays one line.
const REVIEW_OPTIONS: { value: Review; label: string; short: string }[] = [
  { value: "optional", label: REVIEW_LABELS.optional, short: "Optional" },
  { value: "required", label: REVIEW_LABELS.required, short: "Required" },
];

type TreeTab = "tasks" | "notes" | "activity";

const VIEW_OPTIONS: { value: TreeTab; label: string }[] = [
  { value: "tasks", label: "Tasks" },
  { value: "notes", label: "Journal" },
  { value: "activity", label: "Activity" },
];

const treeTab = (value: string | null): TreeTab => (value === "notes" || value === "activity" ? value : "tasks");

const LAYOUT_OPTIONS: { value: "list" | "graph"; label: string }[] = [
  { value: "list", label: "List" },
  { value: "graph", label: "Graph" },
];

export function TreeDetailPage() {
  const id = useIdParam();
  return id === null ? <NotFoundPage /> : <TreeDetailView id={id} />;
}

function TreeDetailView({ id }: { id: number }) {
  const tree = useTree(id);
  // Viewing the tree clears its system notification here and marks its group read.
  const { notifications } = usePlatform();
  const markViewed = useMarkNotificationGroupsRead();
  useEffect(() => {
    void notifications?.closeShown(`tree-${id}`);
    markViewed([`tree:${id}`]);
  }, [notifications, id, markViewed]);
  if (tree.isPending) return <TreeSkeleton />;
  if (tree.error instanceof ApiError && tree.error.status === 404) return <TreeNotFound id={id} />;
  if (tree.data === undefined) return <ErrorText error={tree.error} />;
  return <><ErrorText error={tree.error} /><TreeBody key={id} tree={tree.data} /></>;
}

function TreeNotFound({ id }: { id: number }) {
  return (
    <>
      <PageHeader title="Tree not found" meta={`tree ${id}`} />
      <Muted className="mb-3">This tree was deleted or does not exist. Empty and dissolved trees remain under Finished in Trees.</Muted>
      <Link to="/trees" className={buttonClass("secondary")}>
        <IconBack /> Back to trees
      </Link>
    </>
  );
}

type Drawer = "existing" | "complete" | "close" | null;

type TreeAction = "rename" | "existing" | "complete" | "close" | "archive" | "dissolve" | "delete";

/** What can be done with the whole tree, in menu order, a rule after the first group. `reason` says why one is blocked. */
function treeActions(tree: TreeDetail): { item: TreeAction; label: string; icon: IconComponent; reason?: string | null; danger?: boolean }[] {
  const closed = treeClosed(tree);
  const reason = closeBlocker(tree.tasks);
  return [
    { item: "rename", label: "Rename", icon: IconPencil },
    ...(closed ? [] : [
      { item: "existing" as const, label: "Add existing task", icon: IconPlus },
      { item: "complete" as const, label: "Complete tree", icon: IconCheck, reason },
      { item: "close" as const, label: "Close tree", icon: IconClose, reason },
    ]),
    { item: "archive", label: tree.archivedAt === null ? "Archive tree" : "Unarchive tree", icon: IconArchive },
    ...(tree.tasks.length === 0 ? [] : [{ item: "dissolve" as const, label: "Dissolve tree", icon: IconUndo, danger: true }]),
    ...(tree.deletable ? [{ item: "delete" as const, label: "Delete tree", icon: IconTrash, danger: true }] : []),
  ];
}

const STRUCTURE: ReadonlySet<TreeAction> = new Set(["rename", "existing"]);

/**
 * Overflow menu (a More icon in the header tools, popover) of the tree's actions (`treeActions`): renaming and adding a
 * task, then what finishes or removes the tree. A finished tree drops the structural items (Reopen tree is in the header).
 */
function TreeMenu({ tree, onPick }: { tree: TreeDetail; onPick: (item: TreeAction) => void }) {
  const menu = useMenu();
  const actions = treeActions(tree);
  const item = ({ item: action, label, reason, danger }: (typeof actions)[number]) => (
    <MenuItem key={action} danger={danger === true} {...(reason === undefined ? {} : { reason })} onSelect={() => onPick(action)}>{label}</MenuItem>
  );
  return (
    <>
      <IconButton small variant="secondary" icon={IconMore} label="More tree actions" title="More" {...menu.triggerProps} />
      <Menu menu={menu} label="Tree actions" align="right" className="w-52">
        {actions.filter((a) => STRUCTURE.has(a.item)).map(item)}
        <MenuSeparator />
        {actions.filter((a) => !STRUCTURE.has(a.item)).map(item)}
      </Menu>
    </>
  );
}

function RenameForm({ tree, onDone }: { tree: TreeDetail; onDone: () => void }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const [title, setTitle] = useState(tree.title);
  const rename = useMutation({
    mutationFn: (next: string) => api.updateTree(tree.id, { title: next }),
    onSuccess: onDone,
    onSettled: invalidate,
  });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const next = title.trim();
    if (next === "" || next === tree.title) onDone();
    else rename.mutate(next);
  };
  return (
    <form onSubmit={submit} onKeyDown={(e) => e.key === "Escape" && onDone()} className="flex min-w-0 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <Input aria-label="Tree title" autoFocus value={title} onChange={(e) => setTitle(e.target.value)} className="min-w-0 flex-1 md:max-w-md" />
        <Button type="submit" variant="primary" busy={rename.isPending} disabled={title.trim() === ""}>
          Save
        </Button>
        <Button variant="ghost" onClick={onDone}>
          Cancel
        </Button>
      </div>
      <ErrorText error={rename.error} />
    </form>
  );
}

function TreeBody({ tree }: { tree: TreeDetail }) {
  // Same cache entry as the page's read: a failed refresh reaches the side panel's Result as Retry.
  const treeQuery = useTree(tree.id);
  const api = useApi();
  const navigate = useNavigate();
  const invalidate = useInvalidateWork();
  const newTask = useNewTask();
  const [params, setParams] = useSearchParams();
  // A journal entry link (`?entry=45`) opens the journal it anchors.
  const view = treeTab(params.get("view") ?? (params.has("entry") ? "notes" : null));
  const setView = (next: TreeTab) => {
    const updated = new URLSearchParams(params);
    if (next === "tasks") {
      updated.delete("view");
      updated.delete("entry");
    } else updated.set("view", next);
    setParams(updated);
  };
  const layout = params.get("layout") === "graph" ? "graph" : "list";
  const [graphZoom, setGraphZoom] = useState<GraphZoom>(1);
  const setLayout = (next: "list" | "graph") => {
    const updated = new URLSearchParams(params);
    if (next === "graph") updated.set("layout", "graph");
    else updated.delete("layout");
    setParams(updated);
  };
  // The selected member lives in `?task=` so task detail's Open tree returns to it.
  const picked = pickedTask(params.get("task"), tree.tasks);
  const setPicked = (next: number | null) => {
    const updated = new URLSearchParams(params);
    if (next === null) updated.delete("task");
    else updated.set("task", String(next));
    setParams(updated, { replace: true });
  };
  const [renaming, setRenaming] = useState(false);
  const [drawer, setDrawer] = useState<Drawer>(null);
  const [confirming, setConfirming] = useState<"dissolve" | "delete" | null>(null);
  const selected = tree.tasks.find((t) => t.id === picked) ?? null;
  const closed = treeClosed(tree);
  const outcome = treeOutcomeChip(tree, treeCompleted(tree.tasks));
  const paused = !closed && treePaused(tree);
  const progress = treeRollup(countMembers(tree.tasks), paused);
  const extraStates = progress.segments.filter(s => s.key === "needs_input" || s.key === "to_review" || s.key === "failed" || s.key === "paused" || s.key === "closed");
  const linkSubject: LinkSubject = { kind: "tree", id: tree.id };
  const flags = (
    <>
      {outcome === null ? null : <Chip tone={outcome.tone} dot>{outcome.label}</Chip>}
      {paused ? <Chip tone="idle" dot halted className="max-lg:hidden">paused</Chip> : null}
      {tree.archivedAt === null ? null : <Chip title={`Archived ${dateTime(tree.archivedAt)}`}>archived</Chip>}
    </>
  );

  const { start, begin, count: launchableCount, readyCount, reason: startBlock, machine: startBlockMachine, checking } = useStartReadyTasks(tree.id, tree.tasks);
  const pausing = usePauseTree(tree.id);
  const review = useMutation({ mutationFn: (next: Review) => api.updateTree(tree.id, { review: next }), onSettled: invalidate });
  const reopen = useMutation({ mutationFn: () => api.reopenTree(tree.id), onSettled: invalidate });
  const archive = useMutation({
    mutationFn: () => (tree.archivedAt === null ? api.archiveTree(tree.id) : api.unarchiveTree(tree.id)),
    onSettled: invalidate,
  });
  const leave = async () => {
    await navigate("/trees");
    await invalidate();
  };
  const dissolve = useMutation({
    mutationFn: () => api.dissolveTree(tree.id),
    onSuccess: async () => {
      setConfirming(null);
      setPicked(null);
      await invalidate();
    },
  });
  const remove = useMutation({ mutationFn: () => api.deleteTree(tree.id), onSuccess: leave });
  const startFailures = start.data?.errors ?? [];
  const privateMark = privateWord(tree, useActiveTeam() !== null);
  // Start ready rides with Stage in who runs it: primary when Stage runs the tree, "myself" when an agent does.
  // Nothing ready: no button, so the phone action bar does not hold a dead one.
  const startReady = (primary: boolean) => readyCount === 0 || paused ? null : (
    <BlockedReason reason={startBlock ?? undefined} machine={startBlockMachine} showOnPhone={!checking}>
      <Button
        variant={primary ? "primary" : "secondary"}
        busy={start.isPending}
        disabled={startBlock !== null}
        title={`Starts ${launchableCount} ready task${launchableCount === 1 ? "" : "s"}`}
        onClick={begin}
      >
        {primary ? "Start ready" : "Start ready myself"} <span className="font-mono tabular">{launchableCount}</span>
      </Button>
    </BlockedReason>
  );

  const addTask = () => {
    const anchor = selected ?? tree.tasks[0];
    newTask(anchor?.projectId, undefined, {
      treeId: tree.id,
      treeTitle: tree.title,
      needs: selected === null ? [] : [selected.id],
      runBy: tree.runBy,
      review: tree.review,
      ...(tree.visibility === undefined ? {} : { visibility: tree.visibility }),
    });
  };

  const onMenu = (item: TreeAction) => {
    if (item === "rename") setRenaming(true);
    else if (item === "archive") archive.mutate();
    else if (item === "dissolve" || item === "delete") {
      dissolve.reset();
      remove.reset();
      setConfirming(item);
    } else setDrawer(item);
  };

  const selectTask = (id: number) => setPicked(picked === id ? null : id);
  const renderTreePanel = (body: ReactNode, graphControls?: ReactNode) => (
    <Panel
      title="Tree"
      flush
      meta={
        <>
          <span className="max-lg:hidden">{layout === "graph" ? "steps run top to bottom · click a task to edit" : "click a task to edit"}</span>
          {/* Below lg the hint gives way to Add task on open trees. */}
          {closed ? <span className="lg:hidden">tap a task to open it</span> : null}
        </>
      }
      actions={
        <>
          {closed ? null : (
            <Button small onClick={addTask} title={selected === null ? "New parallel root. Select a task to add after it." : `New task that runs after #${selected.id}`}>
              <IconPlus size={14} />
              {selected === null ? "Add task" : `New task after #${selected.id}`}
            </Button>
          )}
          {graphControls}
          <Segmented label="Tree layout" small options={LAYOUT_OPTIONS} value={layout} onChange={setLayout} />
        </>
      }
    >
      {body}
    </Panel>
  );

  return (
    <>
      {renaming ? (
        <div className="mb-4">
          <RenameForm tree={tree} onDone={() => setRenaming(false)} />
        </div>
      ) : null}
      <PageHeader
        title={renaming ? <span className="sr-only">{tree.title}</span> : tree.title}
        name={tree.title}
        trail={[projectStep(tree), { label: `tree ${tree.id}`, icon: <IconTree size={12} /> }]}
        {...(privateMark === null ? {} : { meta: <span title={PRIVATE_TITLE}>{privateMark}</span> })}
        titleAction={
          <>
            {renaming ? null : <CopyLink subject={linkSubject} />}
            {flags}
          </>
        }
        tools={<TreeMenu tree={tree} onPick={onMenu} />}
        actions={
          closed ? (
            <Button busy={reopen.isPending} onClick={() => reopen.mutate()}>
              Reopen tree
            </Button>
          ) : undefined
        }
      />
      <PhonePageMenu label="Tree actions">
        {(close) => (
          <>
            <CopyLinkItem subject={linkSubject} />
            {treeActions(tree).map(({ item, label, icon, reason, danger }) => (
              <PhoneMenuItem key={item} icon={icon} danger={danger === true} reason={reason} close={close} onSelect={() => onMenu(item)}>{label}</PhoneMenuItem>
            ))}
          </>
        )}
      </PhonePageMenu>
      {outcome === null && tree.archivedAt === null ? null : <div className="-mt-1 mb-3 flex flex-wrap gap-1.5 lg:hidden">{flags}</div>}
      {/* The opaque full-size strip covers the sticky copy until it scrolls away. Both keep their natural heights. */}
      <div aria-hidden className="sticky top-(--phone-strip) z-10 h-0 lg:top-[var(--edge-band)]">
        <div className="border-b border-line-strong bg-bg py-2"><CompactTreeCounts counts={progress.counts} /></div>
      </div>
      <div className="relative z-[11] bg-bg">
        <TreeCountStrip counts={progress.counts} />
        {progress.counts.total > 0 ? <TreeStateBar rollup={progress} className="mt-2" /> : null}
      </div>
      {extraStates.length === 0 ? null : (
        <div className="mt-2 flex flex-wrap gap-2">
          {extraStates.map(s => <Chip key={s.key} tone={s.tone} dot halted={s.key === "paused"}>{s.count} {s.label}</Chip>)}
        </div>
      )}
      <div className="my-3 flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
        <details className="min-w-0">
          <summary className="w-fit cursor-pointer py-1 font-mono text-meta text-muted hover:text-fg">Tree details</summary>
          <Details>
            <Detail label="Projects">{treeProjects(tree).length === 0 ? "No member projects" : <ProjectLabel projects={treeProjectRefs(tree)} wrap />}</Detail>
            <Detail label="Levels">{tree.levels.length}</Detail>
            <Detail label="Created"><time dateTime={tree.createdAt}>{dateTime(tree.createdAt)}</time></Detail>
            {closed ? <Detail label="Run by">{runByLabel(tree.runBy)}</Detail> : null}
            {closed ? <Detail label="Review">{REVIEW_LABELS[tree.review]}</Detail> : null}
          </Details>
        </details>
        <time dateTime={tree.lastActivityAt} title={dateTime(tree.lastActivityAt)} className="font-mono text-meta text-muted">
          Active {relativeTime(tree.lastActivityAt)}
        </time>
      </div>
      {tree.finishedAt === null || !closed ? null : (
        <Hint className="mb-4">
          {tree.status === "completed" ? "Completed" : "Closed"}
          {tree.finishedBy === null ? "" : ` by ${finishedByLabel(tree.finishedBy)}`} on{" "}
          <time dateTime={tree.finishedAt} title={dateTime(tree.finishedAt)}>
            {shortDate(tree.finishedAt)}
          </time>
          {tree.finishReason === null || tree.finishReason.trim() === "" ? "" : `: "${tree.finishReason.trim()}"`}. It accepts no changes; its journal is kept.
        </Hint>
      )}

      <div className="flex flex-col gap-3.5">
        <TreePauseNotice tree={tree} state={pausing} />
        {closed ? null : (
          <TreeWhoRuns
            tree={tree}
            pause={treePauseButton(tree, pausing)}
            startReady={startReady}
            spread={<TreeSpread tasks={tree.tasks} />}
            settings={[
              ...(treeHasTargets(tree.tasks)
                ? [{ label: "Runs on", title: "Sets one box on every unstarted task; the others stay while the target takes them", control: <TreeRunTarget treeId={tree.id} tasks={tree.tasks} inline="boxed" onPick={setPicked} /> }]
                : []),
              {
                label: "Review",
                title: REVIEW_MEANING[tree.review],
                control: <Segmented label="Review" small options={REVIEW_OPTIONS} value={tree.review} onChange={(r) => r !== tree.review && review.mutate(r)} />,
              },
            ]}
          />
        )}
        {confirming === "dissolve" ? (
          <ConfirmDialog
            title="Dissolve this tree?"
            subject={<span className="line-clamp-2 min-w-0 font-medium">{tree.title}</span>}
            confirmLabel="Dissolve tree"
            busy={dissolve.isPending}
            error={dissolve.error}
            onConfirm={() => dissolve.mutate()}
            onCancel={() => setConfirming(null)}
          >
            <p>Its {tree.tasks.length} tasks stay in stage; their needs and tree membership go. The tree is archived and its history stays here.</p>
          </ConfirmDialog>
        ) : confirming === "delete" ? (
          <ConfirmDialog
            title={`Delete this tree and its ${tree.tasks.length} task${tree.tasks.length === 1 ? "" : "s"}?`}
            subject={<span className="line-clamp-2 min-w-0 font-medium">{tree.title}</span>}
            confirmLabel="Delete tree"
            confirmIcon={IconTrash}
            busy={remove.isPending}
            error={remove.error}
            onConfirm={() => remove.mutate()}
            onCancel={() => setConfirming(null)}
          >
            <p>None has started. This can&apos;t be undone.</p>
          </ConfirmDialog>
        ) : null}
        <ErrorText error={review.error ?? start.error ?? reopen.error ?? archive.error} />
        {startFailures.length === 0 ? null : (
          <Alert tone="bad">
            {startFailures.map((f) => (
              <span key={f.taskId} className="block">
                #{f.taskId} did not start: {f.error}
              </span>
            ))}
          </Alert>
        )}

        <div className="self-start"><Segmented label="Tree view" options={VIEW_OPTIONS} value={view} onChange={setView} /></div>
        <div hidden={view !== "notes"}>
          <JournalPanel owner={{ treeId: tree.id }} tasks={tree.tasks} active={view === "notes"} />
        </div>
        {view === "activity" ? <TreeActivity tree={tree} /> : null}
        <div hidden={view !== "tasks"}>
        {/* --tree-pane-top: the side panel's sticky top on lg+, the compact counts strip (34px) plus the 14px column gap. */}
        <div className={cx("grid grid-cols-1 items-start gap-3.5 [--tree-pane-top:calc(var(--edge-band)+3rem)]", selected !== null && "lg:grid-cols-[minmax(0,1fr)_340px]")}>
          {tree.tasks.length === 0 ? renderTreePanel(
            <EmptyState inset>No tasks remain in this tree. Its journal and history are retained.</EmptyState>,
          ) : layout === "graph" ? (
            <TreeGraph tree={tree} zoom={graphZoom} selected={picked} onSelect={selectTask} onZoom={setGraphZoom} renderPanel={renderTreePanel} />
          ) : renderTreePanel(<TreeView tree={tree} selected={picked} onSelect={selectTask} onReview={setPicked} />)}
          {selected === null ? null : (
            // Sticks under the compact counts strip so the selected node stays in view however far the list scrolled.
            <div className="flex min-w-0 flex-col gap-3.5 max-lg:hidden lg:sticky lg:top-[var(--tree-pane-top)]">
              <TreeNodePanel
                key={selected.id}
                tree={tree}
                task={selected}
                onSelect={setPicked}
                onClose={() => setPicked(null)}
                readError={treeQuery.error}
                onRetry={() => void treeQuery.refetch()}
                // Fits between the strip and the page's 2.5rem bottom padding, so at the page end the list's bottom never pushes its header under the strip.
                className="max-h-[calc(100dvh-var(--tree-pane-top)-2.5rem)]"
              />
            </div>
          )}
        </div>
        </div>
      </div>

      {drawer === "existing" ? (
        <AddExistingTaskDrawer tree={tree} onClose={() => setDrawer(null)} />
      ) : drawer === "complete" || drawer === "close" ? (
        <FinishTreeDrawer tree={tree} outcome={drawer} onClose={() => setDrawer(null)} />
      ) : null}
    </>
  );
}

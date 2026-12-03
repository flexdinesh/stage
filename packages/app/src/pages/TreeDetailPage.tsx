import { useMutation } from "@tanstack/react-query";
import { useEffect, useState, type FormEvent } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { ApiError } from "../api/client.ts";
import { useInvalidateWork, useTree } from "../api/queries.ts";
import type { StartMode, TreeDetail, TreeStatus } from "../api/types.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { useMarkNotificationGroupsRead } from "../components/Notifications.tsx";
import { IconBack, IconPlus } from "../components/icons.tsx";
import { useNewTask } from "../components/NewTask.tsx";
import { AddExistingTaskDrawer } from "../components/trees/AddExistingTaskDrawer.tsx";
import { AdoptSessionDrawer, useTrackSessionBlock } from "../components/trees/AdoptSessionDrawer.tsx";
import { BlockedReason, useStartReadyTasks } from "../components/LaunchGate.tsx";
import { TreeActivity } from "../components/trees/TreeActivity.tsx";
import { SteeringStrip } from "../components/trees/SteeringStrip.tsx";
import { CopyForAgent, TreeAgentRunStrip } from "../components/AgentRun.tsx";
import { JournalPanel } from "../components/Journal.tsx";
import { TreeNodePanel } from "../components/trees/TreeNodePanel.tsx";
import { TreeGraph } from "../components/trees/TreeGraph.tsx";
import { TreeView, TreeViewSkeleton } from "../components/trees/TreeView.tsx";
import { Alert, Button, Chip, ConfirmInline, EmptyState, ErrorText, Hint, Input, Menu, MenuGroup, MenuItem, MenuSeparator, Muted, PageHeader, Panel, PickerButton, Segmented, SkeletonBar, buttonClass, cx, useMenu } from "../components/ui.tsx";
import { useIdParam } from "../lib/params.ts";
import { dateTime, relativeTime, shortDate } from "../lib/format.ts";
import { holdOptions } from "../lib/steering.ts";
import { closeBlocker, closedLabel, countMembers, pickedTask, treeClosed, treeMeta, treeProjectLabel, treeCompleted } from "../lib/trees.ts";
import { CopyLinkPair, type LinkSubject } from "../components/StageLinks.tsx";
import { NotFoundPage } from "./NotFoundPage.tsx";

const MODE_OPTIONS: { value: StartMode; label: string }[] = [
  { value: "auto", label: "Auto" },
  { value: "manual", label: "Manual" },
];

type TreeTab = "tasks" | "notes" | "activity";

const VIEW_OPTIONS: { value: TreeTab; label: string }[] = [
  { value: "tasks", label: "Tasks" },
  { value: "notes", label: "Notes" },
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
  if (tree.isPending) return <TreeLoading />;
  if (tree.error instanceof ApiError && tree.error.status === 404) return <TreeNotFound id={id} />;
  if (tree.data === undefined) return <ErrorText error={tree.error} />;
  return <><ErrorText error={tree.error} /><TreeBody key={id} tree={tree.data} /></>;
}

function TreeLoading() {
  return (
    <>
      <div className="skeleton-reveal mb-4 flex flex-col gap-2" aria-hidden>
        <SkeletonBar className="h-7 w-64" />
        <SkeletonBar className="h-3.5 w-80 max-w-full" />
      </div>
      <Panel title="Tree" flush>
        <TreeViewSkeleton />
      </Panel>
    </>
  );
}

function TreeNotFound({ id }: { id: number }) {
  return (
    <>
      <PageHeader title="Tree not found" meta={`tree ${id}`} />
      <Muted className="mb-3">This tree was deleted or does not exist. Empty and dissolved trees remain under Closed in Trees.</Muted>
      <Link to="/trees" className={buttonClass("secondary")}>
        <IconBack /> Back to trees
      </Link>
    </>
  );
}

type Drawer = "existing" | "session" | null;

type TreeAction = "rename" | "existing" | "session" | "done" | "archive" | "dissolve" | "delete";

/**
 * Overflow menu (popover): Rename, Add existing task, Add session, then Mark done, Archive tree, Dissolve tree and
 * Delete tree (only when no member started), then the Steerer hold choices. Done and archive are disabled with the
 * reason while a member is in progress; a closed tree drops the structural items and the status it already has.
 */
function TreeMenu({ tree, onPick, onHold }: { tree: TreeDetail; onPick: (item: TreeAction) => void; onHold: (seconds: number) => void }) {
  const menu = useMenu();
  const closed = treeClosed(tree);
  const blocker = closeBlocker(tree.tasks);
  const trackBlock = useTrackSessionBlock();
  return (
    <>
      <PickerButton {...menu.triggerProps}>More</PickerButton>
      <Menu menu={menu} label="Tree actions" align="right" className="w-52">
        <MenuItem onSelect={() => onPick("rename")}>Rename</MenuItem>
        {closed ? null : <MenuItem onSelect={() => onPick("existing")}>Add existing task</MenuItem>}
        {closed ? null : <MenuItem reason={trackBlock} onSelect={() => onPick("session")}>Add session</MenuItem>}
        <MenuSeparator />
        {tree.status === "done" ? null : (
          <MenuItem reason={blocker} onSelect={() => onPick("done")}>
            Mark done
          </MenuItem>
        )}
        {tree.status === "archived" ? null : (
          <MenuItem reason={blocker} onSelect={() => onPick("archive")}>
            Archive tree
          </MenuItem>
        )}
        {tree.tasks.length === 0 ? null : (
          <MenuItem danger onSelect={() => onPick("dissolve")}>
            Dissolve tree
          </MenuItem>
        )}
        {tree.deletable ? (
          <MenuItem danger onSelect={() => onPick("delete")}>
            Delete tree
          </MenuItem>
        ) : null}
        <MenuSeparator />
        {/* How long a member's needs input waits for the steerer before it reaches you. */}
        <MenuGroup label="Steerer hold">
          {holdOptions(tree.steeringHoldSeconds).map((o) => (
            <MenuItem key={o.seconds} checked={o.checked} onSelect={() => o.seconds !== tree.steeringHoldSeconds && onHold(o.seconds)}>
              {o.label}
            </MenuItem>
          ))}
        </MenuGroup>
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
  const api = useApi();
  const navigate = useNavigate();
  const invalidate = useInvalidateWork();
  const newTask = useNewTask();
  const [params, setParams] = useSearchParams();
  // A journal entry link (`?entry=45`) opens the notes it anchors.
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
  const setLayout = (next: "list" | "graph") => {
    const updated = new URLSearchParams(params);
    if (next === "graph") updated.set("layout", "graph");
    else updated.delete("layout");
    setParams(updated);
  };
  // The selected member lives in `?task=` so task detail's Back to tree returns to it.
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
  const completed = treeCompleted(tree.tasks);
  const closed = treeClosed(tree);
  const closedChip = closedLabel(tree, countMembers(tree.tasks));
  const linkSubject: LinkSubject = { kind: "tree", id: tree.id, title: tree.title };

  const { start, count: launchableCount, readyCount, reason: startBlock } = useStartReadyTasks(tree.tasks);
  const mode = useMutation({ mutationFn: (startMode: StartMode) => api.updateTree(tree.id, { startMode }), onSettled: invalidate });
  const status = useMutation({ mutationFn: (next: TreeStatus) => api.updateTree(tree.id, { status: next }), onSettled: invalidate });
  const hold = useMutation({ mutationFn: (seconds: number) => api.updateTree(tree.id, { steeringHoldSeconds: seconds }), onSettled: invalidate });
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

  const addTask = () => {
    const anchor = selected ?? tree.tasks[0];
    newTask(anchor?.projectId, undefined, {
      treeId: tree.id,
      treeTitle: tree.title,
      needs: selected === null ? [] : [selected.id],
      startMode: tree.startMode,
    });
  };

  const onMenu = (item: TreeAction) => {
    if (item === "rename") setRenaming(true);
    else if (item === "done") status.mutate("done");
    else if (item === "archive") status.mutate("archived");
    else if (item === "dissolve" || item === "delete") setConfirming(item);
    else setDrawer(item);
  };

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
        trail={[{ label: treeProjectLabel(tree) }, { label: `tree ${tree.id}` }]}
        meta={
          <>
            <span>
              {treeMeta(tree)} · <span title={`Created ${dateTime(tree.createdAt)}`}>created {shortDate(tree.createdAt)}</span> ·{" "}
              <span title={`Last activity ${dateTime(tree.lastActivityAt)}`} className="text-fg">
                active {relativeTime(tree.lastActivityAt)}
              </span>
              {completed ? (
                <Chip tone="ok" dot className="ml-2">
                  completed
                </Chip>
              ) : null}
              {closedChip === null ? null : <Chip className="ml-2">{closedChip}</Chip>}
            </span>
          </>
        }
        actions={
          closed ? (
            <>
              <CopyLinkPair subject={linkSubject} />
              <TreeMenu tree={tree} onPick={onMenu} onHold={(seconds) => hold.mutate(seconds)} />
              <Button busy={status.isPending} onClick={() => status.mutate("open")}>
                {tree.status === "archived" ? "Unarchive" : "Reopen"}
              </Button>
            </>
          ) : (
            <>
              <CopyLinkPair subject={linkSubject} />
              <CopyForAgent kind="tree" id={tree.id} />
              <Segmented label="Tree start mode" options={MODE_OPTIONS} value={tree.startMode} onChange={(m) => m !== tree.startMode && mode.mutate(m)} />
              <TreeMenu tree={tree} onPick={onMenu} onHold={(seconds) => hold.mutate(seconds)} />
              <Button onClick={addTask} title={selected === null ? "New parallel root. Select a task to add after it." : `New task that runs after #${selected.id}`}>
                <IconPlus size={14} />
                {selected === null ? "Add task" : `New task after #${selected.id}`}
              </Button>
              <BlockedReason reason={startBlock ?? undefined} showOnPhone={readyCount > 0}>
                <Button
                  variant="primary"
                  busy={start.isPending}
                  disabled={startBlock !== null}
                  title={`Starts ${launchableCount} ready task${launchableCount === 1 ? "" : "s"}`}
                  onClick={() => start.mutate()}
                >
                  Start ready <span className="font-mono tabular">{launchableCount}</span>
                </Button>
              </BlockedReason>
            </>
          )
        }
      />
      {tree.closedAt === null || !closed ? null : (
        <Hint className="-mt-2 mb-4">
          {tree.status === "archived" ? "Archived" : "Marked done"} <time dateTime={tree.closedAt} title={dateTime(tree.closedAt)}>{shortDate(tree.closedAt)}</time>.
          Remaining tasks won&apos;t start.
        </Hint>
      )}

      <div className="flex flex-col gap-3.5">
        <TreeAgentRunStrip tree={tree} />
        <SteeringStrip tree={tree} />
        {confirming === "dissolve" ? (
          <ConfirmInline danger confirmLabel="Dissolve" busy={dissolve.isPending} onConfirm={() => dissolve.mutate()} onCancel={() => setConfirming(null)}>
            Dissolve this tree? Its {tree.tasks.length} tasks stay in stage; their needs and tree membership go. The tree is archived and its history stays here.
          </ConfirmInline>
        ) : confirming === "delete" ? (
          <ConfirmInline danger confirmLabel="Delete" busy={remove.isPending} onConfirm={() => remove.mutate()} onCancel={() => setConfirming(null)}>
            Delete this tree and its {tree.tasks.length} task{tree.tasks.length === 1 ? "" : "s"}? None has started. This can&apos;t
            be undone.
          </ConfirmInline>
        ) : null}
        <ErrorText error={mode.error ?? start.error ?? status.error ?? hold.error ?? dissolve.error ?? remove.error} />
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
        <div className={cx("grid grid-cols-1 items-start gap-3.5", selected !== null && "lg:grid-cols-[minmax(0,1fr)_340px]")}>
          <Panel
            title="Tree"
            flush
            meta={
              <>
                <span className="max-lg:hidden">{layout === "graph" ? "steps run top to bottom · click a task to edit" : "click a task to edit"}</span>
                <span className="lg:hidden">tap a task to open it</span>
              </>
            }
            actions={<Segmented label="Tree layout" small options={LAYOUT_OPTIONS} value={layout} onChange={setLayout} />}
          >
            {tree.tasks.length === 0 ? (
              <EmptyState inset>No tasks remain in this tree. Its notes and history are retained.</EmptyState>
            ) : layout === "graph" ? (
              <TreeGraph tree={tree} selected={picked} onSelect={(id) => setPicked(picked === id ? null : id)} />
            ) : (
              <TreeView tree={tree} selected={picked} onSelect={(id) => setPicked(picked === id ? null : id)} />
            )}
          </Panel>
          {selected === null ? null : (
            <div className="flex min-w-0 flex-col gap-3.5 max-lg:hidden">
              <TreeNodePanel key={selected.id} tree={tree} task={selected} onSelect={setPicked} onClose={() => setPicked(null)} />
            </div>
          )}
        </div>
        </div>
      </div>

      {drawer === "existing" ? <AddExistingTaskDrawer tree={tree} onClose={() => setDrawer(null)} /> : null}
      {drawer === "session" ? <AdoptSessionDrawer tree={tree} onClose={() => setDrawer(null)} /> : null}
    </>
  );
}

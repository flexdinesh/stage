import { useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import type { Task, TreeDetail } from "../../api/types.ts";
import { notStarted, statusChip } from "../../lib/tasks.ts";
import { countMembers, inState, layoutLevels, memberLeadText, treeOutcomeChip, treeRollup, treeTaskPath } from "../../lib/trees.ts";
import { IconBack, IconForward, IconSwitch } from "../icons.tsx";
import { statusChipView } from "../StateBadge.tsx";
import { Button, Chip, Drawer, EmptyState, IdTag, Marker, Panel, PopoverPanel, TextLink, buttonClass, cx, rovingKeyDown, rowButtonClass, toneClass, usePopover } from "../ui.tsx";
import { AddToTreeDrawer } from "./AddToTreeDrawer.tsx";
import { TreeStateBar } from "./TreeCounts.tsx";
import { useNodeState } from "./TreeNode.tsx";
import { TreeNodeEditor } from "./TreeNodePanel.tsx";

/** Above this many members the bar draws one stretch per state (TreeStateBar), without this task's place in it. */
const CELL_LIMIT = 30;

/** One state cell per member in level order, the viewed task's cell taller. Decorative: the button around it says the place. */
function PlaceBar({ order, current }: { order: readonly Task[]; current: number }) {
  if (order.length > CELL_LIMIT) return <TreeStateBar rollup={treeRollup(countMembers(order))} />;
  return (
    <span aria-hidden className="flex w-full items-center gap-0.5">
      {order.map((t) => {
        const chip = statusChip(t);
        return (
          <span
            key={t.id}
            className={cx(
              "min-w-0 flex-1 basis-0",
              t.id === current ? "h-4" : "h-2",
              toneClass(statusChipView(chip).tone),
              !notStarted(chip) ? "bg-(--c)" : t.id === current ? "border-[1.5px] border-fg" : "border border-line-strong",
            )}
          />
        );
      })}
    </span>
  );
}

/** The previous or next task in level order: a chevron on phones, with its id and title from md; dim at either end. */
function StepLink({ task, next = false }: { task: Task | undefined; next?: boolean }) {
  const chevron = <span className="shrink-0">{next ? <IconForward /> : <IconBack />}</span>;
  const box = cx(
    "flex w-11 shrink-0 items-center justify-center gap-2 px-2.5 text-small md:w-auto md:min-w-0 md:flex-1",
    next ? "rounded-r-panel-inner border-l border-line md:justify-end" : "rounded-l-panel-inner border-r border-line md:justify-start",
  );
  if (task === undefined) return <span aria-hidden className={cx(box, "text-muted opacity-45")}>{chevron}</span>;
  const name = `${next ? "Next" : "Previous"} task: #${task.id} ${task.title}`;
  return (
    <Link to={`/tasks/${task.id}`} aria-label={name} title={name} className={cx(box, "transition-colors duration-150 hover:bg-row-hover focus-visible:-outline-offset-2 active:bg-row-hover")}>
      {next ? null : chevron}
      <IdTag id={task.id} className="max-md:hidden" />
      <span className="min-w-0 truncate max-md:hidden">{task.title}</span>
      {next ? chevron : null}
    </Link>
  );
}

/** One member in the stepper's list: its state marker, `#id`, title and time in state. */
function TreeListRow({ task, here, onPick }: { task: Task; here: boolean; onPick: () => void }) {
  const state = useNodeState(task);
  return (
    <li>
      <Link
        to={`/tasks/${task.id}`}
        aria-current={here ? "page" : undefined}
        data-autofocus={here ? "" : undefined}
        onClick={onPick}
        className={cx(rowButtonClass(), "text-ui", here && "bg-panel shadow-[inset_0_0_0_1px_var(--fg)]")}
      >
        <Marker tone={state.tone} size="md" hollow={state.hollow} live={state.live} halted={state.halted} />
        <IdTag id={task.id} />
        <span className="min-w-0 flex-1 truncate">{task.title}</span>
        <span className={cx("shrink-0 font-mono text-meta-sm", state.hollow ? "text-muted" : cx(toneClass(state.tone), "text-(--cf)"))}>
          {memberLeadText(state.chip, state.tag, inState(task, undefined, { blocked: state.blocked }).text)}
        </span>
      </Link>
    </li>
  );
}

/** Every member under its step (level): tasks of one step can run at the same time. */
function TreeList({ tree, levels, current, onPick }: { tree: TreeDetail; levels: readonly (readonly Task[])[]; current: number; onPick: () => void }) {
  const list = useRef<HTMLDivElement>(null);
  // Focusing the current row scrolls it into view and lets the arrow keys start from it.
  useEffect(() => list.current?.querySelector<HTMLElement>('[aria-current="page"]')?.focus(), []);
  return (
    <div ref={list} aria-label={`Tasks in ${tree.title}`} role="group" onKeyDown={rovingKeyDown("a")}>
      {levels.map((band, i) => (
        <section key={i} aria-label={`Step ${i + 1}`} className={cx(i > 0 && "border-t border-line-strong")}>
          <h3 className="px-3 pt-2.5 pb-1 label-caps">
            Step {i + 1}
            {band.length > 1 ? ` · ${band.length} in parallel` : null}
          </h3>
          <ul>
            {band.map((t) => <TreeListRow key={t.id} task={t} here={t.id === current} onPick={onPick} />)}
          </ul>
        </section>
      ))}
    </div>
  );
}

/** Opens as a sheet below 1024px, where a popover would not fit. */
const onLaptop = () => window.matchMedia("(min-width: 1024px)").matches;

/**
 * Task detail stepper for a tree member, above the actions: the previous and next task in level order, and between them
 * every member's state with this task's place ("4 of 11"), which opens the whole list by step (a popover, or a sheet
 * below 1024px) with Open tree (the tree view with this task selected).
 */
export function TreeBar({ task, tree }: { task: Task; tree: TreeDetail }) {
  const [sheet, setSheet] = useState(false);
  const popover = usePopover();
  const byId = new Map(tree.tasks.map((t) => [t.id, t]));
  const levels = layoutLevels(tree.tasks).map((band) => band.flatMap((id) => byId.get(id) ?? []));
  const order = levels.flat();
  const at = order.findIndex((t) => t.id === task.id);
  const chip = treeOutcomeChip(tree);
  const flags = (
    <>
      {chip === null ? null : <Chip tone={chip.tone} dot>{chip.label}</Chip>}
      {tree.archivedAt === null ? null : <Chip>archived</Chip>}
    </>
  );
  const back = treeTaskPath(tree.id, task.id);
  return (
    <nav aria-label="Tree" className="flex h-11 rounded-panel border border-line-strong bg-surface md:h-9.5">
      <StepLink task={order[at - 1]} />
      <div {...popover.wrapProps} className="relative flex min-w-0 flex-1 md:flex-[0_0_15rem]">
        <button
          type="button"
          {...popover.triggerProps}
          aria-expanded={sheet || popover.open}
          aria-label={`Task ${at + 1} of ${order.length} in ${tree.title}. Show all tasks.`}
          onClick={() => (onLaptop() ? popover.setOpen(!popover.open) : setSheet(true))}
          className="flex min-w-0 flex-1 items-center gap-3 px-3 transition-colors duration-150 hover:bg-row-hover focus-visible:-outline-offset-2 active:bg-row-hover"
        >
          <PlaceBar order={order} current={task.id} />
          <span className="shrink-0 font-mono text-meta whitespace-nowrap text-muted tabular">
            <span className="text-fg">{at + 1}</span> of {order.length}
          </span>
          <span className="shrink-0 text-muted"><IconSwitch /></span>
        </button>
        <PopoverPanel popover={popover} label="Tasks in this tree" className="absolute top-full left-1/2 mt-1.5 flex max-h-[min(28rem,60dvh)] w-[28rem] -translate-x-1/2 flex-col">
          <div className="flex items-center gap-2 border-b border-line px-3 py-2">
            <span className="min-w-0 flex-1 truncate text-small font-semibold" title={tree.title}>{tree.title}</span>
            {flags}
            <TextLink to={back} className="shrink-0 text-small">Open tree</TextLink>
          </div>
          <div className="min-h-0 overflow-y-auto overscroll-contain">
            <TreeList tree={tree} levels={levels} current={task.id} onPick={popover.close} />
          </div>
        </PopoverPanel>
      </div>
      <StepLink next task={order[at + 1]} />
      {sheet ? (
        <Drawer
          title={tree.title}
          onClose={() => setSheet(false)}
          footer={
            <>
              {flags}
              <Link to={back} onClick={() => setSheet(false)} className={cx(buttonClass("secondary"), "flex-1")}>Open tree</Link>
            </>
          }
        >
          <div className="-mx-4 -my-4"><TreeList tree={tree} levels={levels} current={task.id} onPick={() => setSheet(false)} /></div>
        </Drawer>
      ) : null}
    </nav>
  );
}

/**
 * Task detail side panel (top of the side column) for a tree member: its tree controls (needs, dependents, run by,
 * remove). The other members and the way to the tree are in the TreeBar.
 */
export function TreePanel({ task, tree }: { task: Task; tree: TreeDetail }) {
  return (
    <Panel title="Tree" flush>
      <TreeNodeEditor tree={tree} task={task} />
    </Panel>
  );
}

/** Task detail side panel for a task outside any tree: says so, with Add to tree (not while archived). */
export function NoTreePanel({ task }: { task: Task }) {
  const [adding, setAdding] = useState(false);
  const archived = task.archivedAt !== null;
  return (
    <Panel
      title="Tree"
      actions={
        archived ? undefined : (
          <Button small onClick={() => setAdding(true)}>
            Add to tree
          </Button>
        )
      }
    >
      <EmptyState>
        {archived ? "Not in a tree. Unarchive it to add it to one." : "Not in a tree. Add it to one so it can need other tasks, or be needed."}
      </EmptyState>
      {adding ? <AddToTreeDrawer task={task} onClose={() => setAdding(false)} /> : null}
    </Panel>
  );
}

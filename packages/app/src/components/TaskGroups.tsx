import { useEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import type { Schedule, Task } from "../api/types.ts";
import { isFolded, needsEpisode, parseFold, toggleFold, type GroupKey } from "../lib/dashboard.ts";
import { usePlatform } from "../platform/context.tsx";
import { ScheduleRow } from "./ScheduleList.tsx";
import { TaskRowsSkeleton } from "./TaskList.tsx";
import { DisclosureButton, EmptyState, Marker, Meta, Panel, Row, RowList, SkeletonBar, SkeletonReveal, TextButton, cx, toneClass, type ChipTone } from "./ui.tsx";

export interface GroupMeta {
  title: string;
  /** Stat strip label (laptop) and its phone short form. */
  stat: string;
  short: string;
  tone: ChipTone;
  /** Work running now: the header and stat squares are live (see `isLive`). */
  live?: true;
  /** Work waiting on the user: the panel takes the need frame while it lists any (The Needs Input Mark Rule). */
  waits?: true;
  empty: string;
}

export const GROUP_META: Record<GroupKey, GroupMeta> = {
  needs: {
    title: "Needs input",
    stat: "Needs input",
    short: "need",
    tone: "need",
    waits: true,
    empty: "Nothing waiting on you. Tasks waiting for input land here. Session alerts are in Notifications.",
  },
  done: {
    title: "Awaiting review",
    stat: "Review",
    short: "review",
    tone: "review",
    empty: "Finished runs wait here until you complete their tasks.",
  },
  stale: {
    title: "Stale claims",
    stat: "Stale",
    short: "stale",
    tone: "need",
    empty: "No stale claims. An agent's claim with no note or report for a while lands here; Stage never releases it on its own.",
  },
  ready: {
    title: "Ready to start",
    stat: "Ready",
    short: "ready",
    tone: "idle",
    empty: "Nothing ready to start. Tree roots, and members whose needs are completed but Stage cannot launch, wait here for Start.",
  },
  pickup: {
    title: "Ready for pickup",
    stat: "Pickup",
    short: "pickup",
    tone: "idle",
    empty: "Nothing ready for pickup. Work run by agent waits here until an agent claims it. Hand a task or tree to an agent to add some.",
  },
  failed: {
    title: "Failed",
    stat: "Failed",
    short: "fail",
    tone: "bad",
    empty: "No failed, interrupted or cancelled tasks.",
  },
  running: {
    title: "Running",
    stat: "Running",
    short: "run",
    tone: "run",
    live: true,
    empty: "Nothing running. Start a task from the backlog.",
  },
  backlog: {
    title: "Backlog",
    stat: "Backlog",
    short: "backlog",
    tone: "idle",
    empty: "Backlog is empty. Add one with New task.",
  },
  scheduled: {
    title: "Scheduled · next 24h",
    stat: "Scheduled",
    short: "sched",
    tone: "idle",
    empty: "Nothing scheduled in the next 24 hours. Pick Repeat under Start in New task.",
  },
  completed: {
    title: "Completed · last 7 days",
    stat: "Completed",
    short: "done",
    tone: "ok",
    empty: "Nothing completed or closed in the last 7 days.",
  },
};

/** Per-device collapsed groups for one view (`GroupFold` in preference storage). */
export function useGroupFold(storageKey: string) {
  const { storage } = usePlatform();
  const [fold, setFold] = useState(() => parseFold(storage.get(storageKey)));
  return {
    /** Whether `key` renders collapsed; Needs input reopens when it lists a task not seen when collapsed. */
    folded: (key: GroupKey, tasks: readonly Task[]) => isFolded(fold, key, key === "needs" ? tasks.map(needsEpisode) : undefined),
    toggle: (key: GroupKey, tasks: readonly Task[]) => {
      const next = toggleFold(fold, key, key === "needs" ? tasks.map(needsEpisode) : undefined);
      setFold(next);
      storage.set(storageKey, JSON.stringify(next));
    },
  };
}

/** A group's ruled panel: tone square and title (a fold toggle when `onToggle`), its count, actions while open. */
export function GroupPanel({
  info: g,
  count,
  meta,
  collapsed = false,
  onToggle,
  actions,
  children,
}: {
  info: GroupMeta;
  count: number;
  /** Extra mono meta after the count. */
  meta?: string | undefined;
  collapsed?: boolean;
  onToggle?: (() => void) | undefined;
  actions?: ReactNode;
  children: ReactNode;
}) {
  // self-baseline: flex baseline comes from the text, not the square/chevron, so Panel's cap-trimmed h2 centers the caps.
  const label = (
    <span className="inline-flex items-center gap-2 self-baseline">
      <Marker tone={g.tone} live={g.live === true && count > 0} />
      <span className="self-baseline">{g.title}</span>
    </span>
  );
  return (
    <Panel
      flush
      tone={g.waits === true && count > 0 ? "need" : undefined}
      collapsed={collapsed}
      title={
        onToggle === undefined ? (
          label
        ) : (
          <DisclosureButton
            open={!collapsed}
            onClick={onToggle}
            // The whole header bar toggles (actions stay above it).
            className="label-caps text-label-head text-inherit after:absolute after:inset-0"
          >
            {label}
          </DisclosureButton>
        )
      }
      meta={
        <span className="tabular">
          {count}
          {meta === undefined ? null : ` · ${meta}`}
        </span>
      }
      {...(collapsed || actions === undefined ? {} : { actions })}
    >
      {children}
    </Panel>
  );
}

/** Loading group: a panel with a bar for its title over task row skeletons. */
export function GroupPanelSkeleton({ rows = 3 }: { rows?: number }) {
  return (
    <Panel flush title={<SkeletonBar onPanel className="h-2.5 w-32" />}>
      <TaskRowsSkeleton count={rows} />
    </Panel>
  );
}

/**
 * A stat cell's count: the tone square (only while non-zero) and the bold tabular number, Slate at zero. `selected`
 * sets the number in the tone's text color; `live` sets the square moving (Marker). A null count is loading: a bar holds its
 * place.
 */
export function StatCount({ tone, count, selected = false, live = false }: { tone: ChipTone; count: number | null; selected?: boolean; live?: boolean }) {
  if (count === null)
    return (
      <SkeletonReveal className="flex h-6 items-center">
        <SkeletonBar className="h-4 w-4" />
      </SkeletonReveal>
    );
  return (
    <span className={cx(toneClass(tone), "flex items-center gap-1.5")}>
      {count > 0 ? <Marker tone={tone} live={live} /> : null}
      <span className={cx("tabular text-title font-bold", selected ? "text-(--cf)" : count === 0 ? "text-muted" : "text-fg")}>{count}</span>
    </span>
  );
}

/**
 * Whether a horizontal scroller has content past its right edge (the strip's fade), and keeps its pressed cell in view
 * when the selection changes (a filter restored from the URL may sit off-screen). Never true where nothing overflows.
 */
function useStripScroll(ref: RefObject<HTMLDivElement | null>, selected: string | null): boolean {
  const [more, setMore] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (el === null) return;
    const update = () => setMore(el.scrollLeft + el.clientWidth < el.scrollWidth - 1);
    update();
    el.addEventListener("scroll", update, { passive: true });
    const observer = new ResizeObserver(update);
    observer.observe(el);
    return () => {
      el.removeEventListener("scroll", update);
      observer.disconnect();
    };
  }, [ref]);
  useEffect(() => {
    const el = ref.current;
    if (el === null || selected === null || el.scrollWidth <= el.clientWidth) return;
    const cell = el.querySelector<HTMLElement>(`[data-stat="${selected}"]`);
    if (cell === null) return;
    const right = cell.offsetLeft + cell.offsetWidth;
    if (right > el.scrollLeft + el.clientWidth) el.scrollLeft = right - el.clientWidth;
    else if (cell.offsetLeft < el.scrollLeft) el.scrollLeft = cell.offsetLeft;
  }, [ref, selected]);
  return more;
}

/**
 * Strip of group counts; a cell filters the view to its group. A trailing `completed` cell hides on phone.
 * Phone keeps one row: cells sized to their content scroll sideways, a fade at the right edge while more lie past it.
 * `counts` null while loading: bars stand in for the numbers and the cells are disabled.
 */
export function StatStrip<K extends string>({
  groups,
  meta,
  counts,
  selected,
  onToggle,
}: {
  groups: readonly K[];
  meta: Record<K, GroupMeta>;
  counts: Record<K, number> | null;
  selected: K | null;
  onToggle: (key: K) => void;
}) {
  // The cell before a hidden Completed ends the phone row.
  const phoneLast = groups.at(-1) === "completed" ? groups.at(-2) : undefined;
  const scroller = useRef<HTMLDivElement>(null);
  const more = useStripScroll(scroller, selected);
  return (
    <div className="@container relative mb-4">
      <div
        ref={scroller}
        role="group"
        aria-label="Filter by state"
        aria-busy={counts === null}
        className="relative flex rounded-panel border border-line bg-surface max-md:overflow-x-auto max-md:[scrollbar-width:none] max-md:[&::-webkit-scrollbar]:hidden"
      >
        {groups.map((key) => {
          const g = meta[key];
          const on = selected === key;
          const n = counts === null ? null : counts[key];
          return (
            <button
              key={key}
              type="button"
              data-stat={key}
              aria-pressed={on}
              title={g.stat}
              disabled={n === null}
              onClick={() => onToggle(key)}
              className={cx(
                toneClass(g.tone),
                "flex min-w-0 flex-1 flex-col items-center justify-center gap-0.5 border-r border-line px-1 py-1.5 whitespace-nowrap max-lg:last-of-type:rounded-r-panel-inner max-lg:last-of-type:border-r-0 first:rounded-l-panel-inner transition-colors duration-150 lg:flex-none lg:flex-row lg:justify-start lg:gap-2 lg:px-3 max-md:flex-none max-md:px-3.5",
                // Completed stays reachable from its collapsible group.
                key === "completed" && "max-md:hidden",
                key === phoneLast && "max-md:border-r-0",
                on ? "bg-[color-mix(in_srgb,var(--c)_10%,var(--surface))] shadow-[inset_0_-2px_var(--c)]" : "bg-surface enabled:hover:bg-panel",
              )}
            >
              <StatCount tone={g.tone} count={n} selected={on} live={g.live === true} />
              <span className="label-caps text-label-head lg:hidden">{g.short}</span>
              <span className="label-caps text-label-head hidden lg:inline">{g.stat}</span>
            </button>
          );
        })}
        <div className="hidden flex-1 items-center justify-end px-3 whitespace-nowrap lg:flex">
          {selected === null ? (
            <Meta small className="hidden @min-[72rem]:inline">click a count to filter</Meta>
          ) : (
            <TextButton onClick={() => onToggle(selected)} aria-label="clear filter" className="hidden font-mono text-meta-sm text-muted hover:text-fg @min-[60rem]:block">
              clear<span className="hidden @min-[72rem]:inline"> filter</span>
            </TextButton>
          )}
        </div>
      </div>
      {more ?<div aria-hidden className="pointer-events-none absolute inset-y-px right-px w-7 rounded-r-panel-inner bg-linear-to-r from-transparent to-surface md:hidden" /> : null}
    </div>
  );
}

const ms = (iso: string | null) => (iso === null ? Number.POSITIVE_INFINITY : new Date(iso).getTime());

/** Scheduled group: due schedules, soonest first. */
export function ScheduledRows({
  schedules,
  emptyText,
  showProject,
}: {
  schedules: readonly Schedule[];
  emptyText: string;
  showProject: boolean;
}) {
  const items = schedules.toSorted((a, b) => ms(a.nextRunAt) - ms(b.nextRunAt));
  if (items.length === 0) return <EmptyState inset>{emptyText}</EmptyState>;
  return (
    <RowList>
      {items.map((schedule) => (
        <Row key={schedule.id} bare>
          <ScheduleRow schedule={schedule} showProject={showProject} actions="run" />
        </Row>
      ))}
    </RowList>
  );
}

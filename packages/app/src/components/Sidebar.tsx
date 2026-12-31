import { useState, type ReactNode } from "react";
import { Link, NavLink, useLocation, useNavigate } from "react-router";
import { useHarnesses, useMachines, useProjectGroups, useProjects, useTasks, useTrees } from "../api/queries.ts";
import { usePlatform } from "../platform/context.tsx";
import { MORE_KEY, MORE_OPEN, bootNav } from "../lib/boot.ts";
import { dashboardGroups, dashboardLoad } from "../lib/dashboard.ts";
import { capCount } from "../lib/format.ts";
import { MACHINES_PATH } from "../lib/machinePages.ts";
import { duplicateHintText, sidebarProjectFacts, type DuplicateHint, type MachineNames } from "../lib/projectGroups.ts";
import { EMPTY_LOAD, LIVE_STATES, projectLoads, scopedHome, sidebarProjects, totalLoad, type ProjectLoad } from "../lib/scope.ts";
import type { Harness } from "../api/types.ts";
import { ProjectMachineLine } from "./DuplicateHint.tsx";
import { MORE_DESTINATIONS } from "./destinations.ts";
import { HarnessMarks, useHarnessOrder } from "./HarnessMark.tsx";
import { IconArrowRight, IconFilter, IconMore, IconUndo } from "./icons.tsx";
import { useMachineAttention } from "./MachineAttention.ts";
import { ProjectTitleField, useFocusOnClose } from "./ProjectTitleField.tsx";
import { useCatalogProject, useScope } from "./Scope.tsx";
import { ProjectIcon } from "./ProjectIcon.tsx";
import { ProjectIconDrawer } from "./ProjectIconDrawer.tsx";
import { bootVariant, useBoot } from "./boot/BootContext.ts";
import {
  DisclosureButton, DisclosureChevron, EmptyState, IconButton, Marker, Menu, MenuItem, Meta, Skeleton, SkeletonBar, SubHeading, cx, iconButtonClass, useMenu,
} from "./ui.tsx";

/** Open work per project, from the same query the unscoped Dashboard reads; `ready` once that query has data. */
export function useProjectLoads(): { loads: Map<number, ProjectLoad>; ready: boolean; settled: boolean } {
  const tasks = useTasks({ state: [...LIVE_STATES], completed: false });
  return { loads: projectLoads(tasks.data?.tasks ?? []), ready: tasks.data !== undefined, settled: !tasks.isPending };
}

const NO_LINGER: ReadonlySet<number> = new Set();

/** The scope's Dashboard rows as a load (a tree counts once, no backlog), from the queries the Dashboard reads. */
export function useDashboardLoad(): ProjectLoad {
  const { query } = useScope();
  const tasks = useTasks({ state: [...LIVE_STATES], completed: false, ...query });
  const trees = useTrees(query);
  if (tasks.data === undefined || trees.data === undefined) return EMPTY_LOAD;
  return dashboardLoad(dashboardGroups(tasks.data.tasks, trees.data.trees, NO_LINGER));
}

/** Sidebar nav row style: a Bench Gray fill when current (`fill` false: the row's parent paints it). */
export function navRowClass(active: boolean, touch = false, fill = true): string {
  return cx(
    "flex w-full min-w-0 items-center gap-2.5 rounded-control px-2.5 text-left text-ui",
    fill && "transition-colors duration-150",
    touch ? "min-h-11" : "min-h-8",
    active ? "font-medium text-fg" : "text-muted hover:text-fg",
    fill && (active ? "bg-panel" : "hover:bg-panel"),
  );
}

/**
 * A row's open work as one neutral count in a fixed 2ch slot, so counts line up down the sidebar; nothing for a row with
 * none, so quiet rows end on their marks. The breakdown is the tooltip and screen-reader text.
 */
export function LoadCount({ load }: { load: ProjectLoad }) {
  if (load.open === 0) return null;
  const count = capCount(load.open);
  // A capped count's "+" hangs past the two-digit slot, so "99+" keeps the column.
  const hang = count.endsWith("+");
  const backlog = load.open - load.need - load.waiting - load.run;
  const label = [
    load.need > 0 ? `${load.need} need input` : null,
    load.waiting > 0 ? `${load.waiting} to review, start or retry` : null,
    load.run > 0 ? `${load.run} running` : null,
    backlog > 0 ? `${backlog} in backlog` : null,
  ]
    .filter((p) => p !== null)
    .join(", ");
  return (
    <Meta small title={label} className="ml-auto flex shrink-0 tabular">
      <span aria-hidden className="relative min-w-[2ch] text-right">
        {hang ? count.slice(0, -1) : count}
        {hang ? <span className="absolute left-full">+</span> : null}
      </span>
      <span className="sr-only">{label}</span>
    </Meta>
  );
}

/** Where a project row's meta line puts it: its machines and duplicate hint; null while they load. */
type ProjectPlace = { machines: MachineNames; hint: DuplicateHint | undefined } | null;

/**
 * A project row is two lines: its title and count, then its machines, duplicate hint and harness marks, both ends
 * on one right-aligned column. The menu overlays that column on laptop on hover, keyboard focus or while open; on
 * touch it follows the row, and a spacer keeps counts aligned where there is none. `editing` replaces the row button
 * (a rename in place); the row keeps its height.
 */
function ProjectItem({
  id,
  label,
  place,
  harnesses,
  selected,
  load,
  onSelect,
  actions,
  editing,
  touch,
}: {
  id: number;
  label: string;
  place: ProjectPlace;
  harnesses: readonly Harness[];
  selected: boolean;
  load: ProjectLoad;
  onSelect: () => void;
  actions: ReactNode;
  editing?: ReactNode;
  touch: boolean;
}) {
  const overlay = !touch && editing === undefined;
  // At least the menu's width with the row's end padding, so a laid-over menu never covers the label.
  const end = cx(
    "flex shrink-0 items-center justify-end gap-2.5",
    !touch && "min-w-[calc(var(--spacing-control-sm)-0.625rem)]",
    overlay &&
      "transition-opacity duration-150 group-hover/project:opacity-0 group-has-[:focus-visible]/project:opacity-0 group-has-[:popover-open]/project:opacity-0",
  );
  return (
    <li
      className={cx(
        "group/project relative flex items-stretch rounded-control",
        touch ? "min-h-14" : "min-h-12",
        selected ? (editing === undefined ? "bg-accent" : "bg-panel") : "hover:bg-panel",
      )}
    >
      {editing ?? (
        <button
          type="button"
          aria-pressed={selected}
          onClick={onSelect}
          className={cx(navRowClass(selected, touch, false), "flex-1", selected && "selected-project")}
        >
          <ProjectIcon id={id} title={label} size={24} />
          <span className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="flex min-w-0 items-center gap-2.5">
              <span className="flex min-w-0 flex-1 items-center gap-1.5 font-mono text-detail">
                <span className="truncate" title={label}>{label}</span>
                {selected ? <IconFilter size={12} /> : null}
              </span>
              <span className={end}><LoadCount load={load} /></span>
            </span>
            <span className="flex min-h-4 min-w-0 items-center gap-2.5 font-mono text-meta-sm font-normal text-[color-mix(in_srgb,var(--muted)_85%,var(--bg))]">
              {place === null ? (
                <span className="flex-1">
                  <SkeletonBar className="h-2.5 w-16" />
                </span>
              ) : (
                <ProjectMachineLine machines={place.machines} hint={place.hint} />
              )}
              <span className={end}><HarnessMarks kinds={harnesses} /></span>
            </span>
          </span>
        </button>
      )}
      {overlay ? (
        <span className="absolute inset-y-0 right-0 flex w-control-sm items-center justify-center">{actions}</span>
      ) : (actions ?? <span aria-hidden className="w-control-sm shrink-0" />)}
    </li>
  );
}

/**
 * A project in the scope picker. Its menu (on hover or focus, always on touch) opens the project page, renames it in
 * the row, or pins it to the top.
 */
function ProjectNavItem({ project, harnesses, machines, hint, selected, load, pinned, onSelect, onTogglePin, onOpen, touch }: {
  project: { id: number; title: string };
  harnesses: readonly Harness[];
  /** The machines its meta line names; undefined while they load. */
  machines: MachineNames | undefined;
  hint: DuplicateHint | undefined;
  selected: boolean;
  load: ProjectLoad;
  pinned: boolean;
  onSelect: () => void;
  onTogglePin: () => void;
  onOpen: () => void;
  touch: boolean;
}) {
  const menu = useMenu();
  const [renaming, setRenaming] = useState(false);
  const [editingIcon, setEditingIcon] = useState(false);
  const group = useCatalogProject(project.id);
  useFocusOnClose(renaming, () => document.getElementById(menu.triggerId));
  const { kindName } = useHarnesses();
  const named = hint === undefined ? project.title : `${project.title}, ${duplicateHintText(hint, harnesses.map(kindName))}`;
  return (
    <ProjectItem
      id={project.id}
      label={project.title}
      place={machines === undefined ? null : { machines, hint }}
      harnesses={harnesses}
      selected={selected}
      load={load}
      onSelect={onSelect}
      touch={touch}
      editing={renaming ? <ProjectTitleField project={project} size="nav" onDone={() => setRenaming(false)} /> : undefined}
      actions={renaming ? null : (
        <>
          <IconButton
            small
            icon={IconMore}
            variant={selected ? "primary" : "ghost"}
            label={`Actions for ${named}`}
            title="Project actions"
            {...menu.triggerProps}
            className={cx(
              "self-center focus-visible:opacity-100",
              selected && "focus-visible:-outline-offset-2 focus-visible:outline-on-accent",
              !touch &&
                "opacity-0 transition-opacity duration-150 group-hover/project:opacity-100 group-has-[:focus-visible]/project:opacity-100 group-has-[:popover-open]/project:opacity-100",
            )}
          />
          <Menu menu={menu} label={`${named} actions`} align="right" className="w-44">
            <MenuItem onSelect={onOpen}>Open project</MenuItem>
            <MenuItem onSelect={() => setRenaming(true)}>Rename</MenuItem>
            {group && <MenuItem onSelect={() => setEditingIcon(true)}>Change icon</MenuItem>}
            <MenuItem onSelect={onTogglePin}>{pinned ? "Unpin" : "Pin to top"}</MenuItem>
          </Menu>
          {editingIcon && group && <ProjectIconDrawer group={group} onClose={() => setEditingIcon(false)} />}
        </>
      )}
    />
  );
}

/**
 * The scope picker: All projects, pinned projects, projects with open work (most recent activity first), and the
 * quiet rest folded. Rows carry their open work. Picking a row never moves it: a selected quiet project stays in the
 * fold, which opens for it once (reload, a `?project=` link, the phone sheet), and a selected project that goes quiet
 * keeps its row until another pick. `touch` sizes rows for the phone sheet and always shows project menus.
 */
export function ProjectNav({ onPick, touch = false }: { onPick?: () => void; touch?: boolean }) {
  const scope = useScope();
  const projects = useProjects();
  const groups = useProjectGroups();
  const harnesses = useHarnesses();
  const machines = useMachines();
  const { loads, ready: loadsReady, settled: loadsSettled } = useProjectLoads();
  const navigate = useNavigate();
  const location = useLocation();
  const [showQuiet, setShowQuiet] = useState(false);
  const selected = scope.projectId;

  // Holds the selected project's row once it has open work; any other pick drops the hold.
  const [held, setHeld] = useState<number | null>(null);
  const [heldScope, setHeldScope] = useState(selected);
  if (selected !== heldScope) {
    setHeldScope(selected);
    setHeld(null);
  } else if (selected !== null && selected !== held && (loads.get(selected)?.open ?? 0) > 0) setHeld(selected);
  // Rows land sorted by their open work, so they wait for it (or for its failure).
  const listing = projects.isPending || (projects.data !== undefined && !loadsSettled);
  const lists = sidebarProjects(listing ? [] : projects.data?.projects ?? [], loads, scope.pinned, held === selected ? held : null);

  // Opens the fold once per selected quiet project, after both queries settle; closing it then sticks.
  const [openedFor, setOpenedFor] = useState<number | null>(null);
  if (
    loadsReady &&
    projects.data !== undefined &&
    selected !== null &&
    selected !== openedFor &&
    lists.quiet.some((p) => p.id === selected)
  ) {
    setOpenedFor(selected);
    setShowQuiet(true);
  }

  const pick = (id: number | null) => {
    scope.setProjectId(id);
    const home = scopedHome(location.pathname);
    if (home !== null) void navigate(home);
    onPick?.();
  };
  const order = useHarnessOrder();
  const listed = [...lists.pinned, ...lists.active, ...lists.quiet];
  // A failed machine list still names machines (by id), so rows never wait on it forever.
  const known = machines.data !== undefined || machines.isError ? machines.machines : undefined;
  const facts = sidebarProjectFacts(listed, harnesses.loaded ? groups.data?.groups : undefined, harnesses, order, known);
  const item = (p: (typeof lists.active)[number]) => (
    <ProjectNavItem
      key={p.id}
      project={p}
      harnesses={facts.kinds.get(p.id) ?? []}
      machines={facts.ready ? (facts.machines.get(p.id) ?? []) : undefined}
      hint={facts.hints.get(p.id)}
      selected={scope.projectId === p.id}
      load={loads.get(p.id) ?? EMPTY_LOAD}
      pinned={scope.pinned.includes(p.id)}
      onSelect={() => pick(p.id)}
      onTogglePin={() => scope.togglePinned(p.id)}
      onOpen={() => {
        void navigate(`/projects/${p.id}`);
        onPick?.();
      }}
      touch={touch}
    />
  );

  const boot = useBoot();
  const allRow = (scoped: boolean) => (
    <button
      type="button"
      {...bootVariant(boot, scoped ? "scoped" : "all")}
      aria-pressed={!scoped}
      onClick={() => pick(null)}
      className={cx(
        navRowClass(true, touch, false),
        scoped ? "shadow-[inset_0_0_0_1px_var(--line-strong)] hover:bg-panel" : "bg-panel",
      )}
    >
      {scoped ? <><IconUndo /> Show all projects</> : <>All projects <LoadCount load={totalLoad(loads.values())} /></>}
    </button>
  );

  return (
    <nav aria-label="Projects" className="flex flex-col">
      {boot?.prerender === true ? <>{allRow(false)}{allRow(true)}</> : allRow(scope.projectId !== null)}
      {lists.pinned.length === 0 ? null : (
        <>
          <SubHeading title="Pinned" className="px-2.5 pt-3 pb-1" />
          <ul>{lists.pinned.map(item)}</ul>
        </>
      )}
      {/* No end padding: the arrow sits in the rows' action slot, flush right, on the column of their `…` menus. */}
      <SubHeading
        title="Projects"
        className="pl-2.5 pt-3 pb-1"
        actions={
          <Link
            to="/projects"
            onClick={onPick}
            title="Manage projects"
            aria-label="Manage projects"
            className={iconButtonClass("ghost", true)}
          >
            <IconArrowRight size={14} />
          </Link>
        }
      />
      <ul>{lists.active.map(item)}</ul>
      {listing ? (
        <Skeleton label="Loading projects">
          {["w-14", "w-10", "w-20"].map((w) => (
            <div key={w} className={cx("flex flex-col justify-center gap-1.5 px-2.5", touch ? "min-h-14" : "min-h-12")}>
              <SkeletonBar className={cx("h-3", w)} />
              <SkeletonBar className="h-2.5 w-16" />
            </div>
          ))}
        </Skeleton>
      ) : null}
      {lists.active.length === 0 && lists.quiet.length === 0 && projects.data !== undefined && !listing ? (
        <EmptyState className="px-2.5 py-1">No projects yet.</EmptyState>
      ) : null}
      {lists.quiet.length === 0 ? null : (
        <>
          <DisclosureButton
            open={showQuiet}
            onClick={() => setShowQuiet((v) => !v)}
            className={cx("px-2.5 font-mono text-meta text-muted hover:text-fg", touch ? "min-h-11" : "min-h-8")}
          >
            {lists.quiet.length} quiet project{lists.quiet.length === 1 ? "" : "s"}
          </DisclosureButton>
          {showQuiet ? <ul>{lists.quiet.map(item)}</ul> : null}
        </>
      )}
    </nav>
  );
}

/**
 * What comes after the main views (destinations.ts MORE_DESTINATIONS), folded on this device until opened. Folded, the
 * current one keeps its row, so the page always shows in the sidebar, and More itself says a machine needs attention.
 */
export function MoreNav() {
  const { storage } = usePlatform();
  const boot = useBoot();
  const [open, setOpen] = useState(() => storage.get(MORE_KEY) === MORE_OPEN);
  const attention = useMachineAttention();
  const current = bootNav(useLocation().pathname);
  const toggle = () => {
    storage.set(MORE_KEY, open ? null : MORE_OPEN);
    setOpen(!open);
  };
  // The row's tooltip and, for screen readers, its text say which machine and why.
  const why = attention.tone === null ? undefined : attention.summary?.text;
  const mark = attention.tone === null ? null : (
    <>
      <Marker tone={attention.tone} />
      <span className="sr-only">{why}</span>
    </>
  );
  const marked = !open && current !== MACHINES_PATH;
  // The startup markup holds every row; the start script keeps this device's.
  const shown = MORE_DESTINATIONS.filter((d) => open || boot?.prerender === true || d.to === current);
  return (
    <>
      <button type="button" aria-expanded={open} onClick={toggle} title={marked ? why : undefined} className={cx(navRowClass(false), "group/fold")}>
        <span className="flex shrink-0"><IconMore /></span>
        <span className="min-w-0 flex-1 truncate">More</span>
        {marked ? mark : null}
        <DisclosureChevron open={open} className="group-hover/fold:text-fg" />
      </button>
      {shown.map(({ to, label, icon: Icon }) => (
        <div key={to} className="contents" {...bootVariant(boot, `more:${to}`)}>
          <SideLink to={to} icon={<Icon />} label={label} {...(to === MACHINES_PATH && mark !== null ? { count: mark, title: why } : {})} />
        </div>
      ))}
    </>
  );
}

/** A main view in the sidebar: icon, label and an optional count, its right edge on the project rows' counts. */
export function SideLink({ to, icon, label, count, title, touch = false }: { to: string; icon: ReactNode; label: string; count?: ReactNode; title?: string | undefined; touch?: boolean }) {
  return (
    <NavLink to={to} end={to === "/"} title={title} className={({ isActive }) => navRowClass(isActive, touch)}>
      <span className="flex shrink-0">{icon}</span>
      <span className="min-w-0 flex-1 truncate">{label}</span>
      {count === undefined ? null : <span className="flex shrink-0">{count}</span>}
    </NavLink>
  );
}

// The phone shell (below 1024px): the page as a sheet on Ground. A tab page has a top
// strip, a project row and the bottom tabs; any other page stacks over the one it came from, its strip leading back there.
import type { ReactNode } from "react";
import { NavLink, useLocation, useNavigate } from "react-router";
import { bootNav } from "../lib/boot.ts";
import { isTabPage } from "../lib/scope.ts";
import { NEW_NOTE_PATH } from "../lib/notes.ts";
import { IconBack, IconClose, IconDashboard, IconFolder, IconMenu, IconPlus, IconSchedules, IconSearch, IconSwitch, IconTaskKind, IconTree } from "./icons.tsx";
import { ProjectIcon } from "./ProjectIcon.tsx";
import { usePageBehind } from "./NavHistory.tsx";
import { useNewTask } from "./NewTask.tsx";
import { NotificationsBell } from "./Notifications.tsx";
import { useScope } from "./Scope.tsx";
import { MORE_DESTINATIONS } from "./destinations.ts";
import { useMachineAttention } from "./MachineAttention.ts";
import { bootVariant, useBoot } from "./boot/BootContext.ts";
import { IconButton, SkeletonBar, SkeletonReveal, cx, toneClass } from "./ui.tsx";

/** Tab icon size (Material nav bars draw 24px glyphs; iOS ~25px). */
const TAB_ICON = 24;

const TABS = [
  { to: "/", label: "Dashboard", icon: <IconDashboard />, tabIcon: <IconDashboard size={TAB_ICON} /> },
  { to: "/tasks", label: "Tasks", icon: <IconTaskKind />, tabIcon: <IconTaskKind size={TAB_ICON} /> },
  { to: "/trees", label: "Trees", icon: <IconTree />, tabIcon: <IconTree size={TAB_ICON} /> },
  { to: "/schedules", label: "Schedules", icon: <IconSchedules />, tabIcon: <IconSchedules size={TAB_ICON} /> },
] as const;

/** Tab pages by strip title: the tabs, and those that open from More. */
const TAB_PAGES = [...TABS, ...MORE_DESTINATIONS.filter((d) => isTabPage(d.to)).map(({ to, label, icon: Icon }) => ({ to, label, icon: <Icon /> }))];

const STRIP_TITLE = "flex min-w-0 items-center gap-2 text-ui font-semibold";

/** A tab page's own name and glyph. Its heading is in the page for screen readers. */
const tabTitle = (tab: Pick<(typeof TAB_PAGES)[number], "icon" | "label">) => (
  <>
    {tab.icon}
    <span className="truncate">{tab.label}</span>
  </>
);

/** The strips' shared frame. Fixed, not sticky (iOS WebKit can rasterize a sticky bar blurry after a PWA reload); --inset-top clears the iOS 26 PWA edge blur. */
const STRIP = "fixed inset-x-0 top-0 z-[42] flex h-(--phone-strip) items-center bg-ground pt-[var(--inset-top)] [--bg:var(--ground)] lg:hidden";

/** The strip above a stacked page's sheet: back to the page behind, by its name. The page lays its menu (`PhonePageMenu`) over the right end. */
export function PhoneStackStrip() {
  const { label, back } = usePageBehind();
  const boot = useBoot();
  return (
    <header {...bootVariant(boot, "strip:other")} className={cx(STRIP, "pr-16 pl-[max(0.5rem,env(safe-area-inset-left))]")}>
      <button type="button" onClick={back} aria-label={`Back to ${label}`} className="flex h-11 min-w-11 items-center gap-1 rounded-control pr-3 pl-1 text-ui font-medium">
        <IconBack size={20} />
        <span className="min-w-0 truncate">{boot === null ? label : null}</span>
      </button>
    </header>
  );
}

/** The strip above a tab page's sheet: its name, then search, notifications and the page's create action. */
export function PhoneStrip({ onSearch, onOpenInbox }: { onSearch: () => void; onOpenInbox: () => void }) {
  const { pathname } = useLocation();
  const boot = useBoot();
  const newTask = useNewTask();
  const scope = useScope();
  const navigate = useNavigate();
  const tab = TAB_PAGES.find((t) => t.to === bootNav(pathname)) ?? TABS[0];
  const create = tab.to === "/notes" ? { label: "New note", run: () => void navigate(NEW_NOTE_PATH) }
    : tab.to === "/schedules" ? { label: "New schedule", run: () => newTask(scope.projectId ?? undefined, "repeat") }
    : { label: "New task", run: () => newTask() };
  return (
    <header {...bootVariant(boot, "strip:tabs")} className={cx(STRIP, "gap-2 pr-[max(0.75rem,env(safe-area-inset-right))] pl-[max(1rem,env(safe-area-inset-left))]")}>
      {boot?.prerender === true ? (
        TAB_PAGES.map((t) => <span key={t.to} {...bootVariant(boot, `strip:${t.to}`)} className={STRIP_TITLE}>{tabTitle(t)}</span>)
      ) : <span aria-hidden className={STRIP_TITLE}>{tabTitle(tab)}</span>}
      <div className="ml-auto flex shrink-0 items-center gap-2 [&_button:not(:last-child)]:text-fg max-md:[&_button>svg]:size-5">
        <IconButton onClick={onSearch} label="Search" icon={IconSearch} />
        <NotificationsBell variant="ghost" onOpen={onOpenInbox} />
        <IconButton variant="primary" onClick={create.run} label={create.label} icon={IconPlus} />
      </div>
    </header>
  );
}

/**
 * The page sheet's edge, drawn over the scrolling document so the page keeps the document's own scroll (pull to reload,
 * status bar tap, sticky rows). The spread shadow is the Ground around its corners and sides, not a cast shadow.
 */
export function PhoneSheetFrame() {
  return (
    <div
      aria-hidden
      className="pointer-events-none fixed inset-x-1 top-(--phone-strip) bottom-(--phone-foot) z-[41] rounded-sheet border border-line-strong shadow-[0_0_0_2rem_var(--ground)] [clip-path:inset(0_-0.25rem)] lg:hidden"
    />
  );
}

/** First row of every tab page: the project the page shows and the switcher glyph, opening the Projects sheet. Filtered, it turns Ink and clears. */
export function PhoneProjectRow({ onOpen }: { onOpen: () => void }) {
  const scope = useScope();
  const boot = useBoot();
  // The filter is known before its project's name.
  const loading = scope.projectId !== null && scope.project === null;
  const filtered = scope.project;
  const row = (content: ReactNode) => (
    <button type="button" onClick={onOpen} className={cx("flex min-w-0 flex-1 items-center gap-2.5 px-3 text-left text-ui font-medium focus-visible:-outline-offset-2", filtered !== null && "focus-visible:outline-on-accent")}>
      {content}
    </button>
  );
  // On phone the page's first panel draws its top rule over this one, so the two never read as a thick line.
  return (
    <div className={cx("-mx-3 -mt-4 -mb-px flex min-h-12 items-stretch border-b border-line lg:hidden", filtered !== null && "bg-accent text-on-accent")}>
      {filtered === null ? row(
        <>
          <IconFolder size={16} />
          <span className="min-w-0 truncate">
            {loading || boot?.prerender === true ? (
              <span {...bootVariant(boot, "scoped")}><SkeletonReveal><SkeletonBar className="h-3 w-24" /></SkeletonReveal></span>
            ) : null}
            {loading ? null : <span {...bootVariant(boot, "all")}>All projects</span>}
          </span>
          <span className="text-muted"><IconSwitch /></span>
        </>,
      ) : (
        <>
          {row(
            <>
              <ProjectIcon id={filtered.id} title={filtered.title} />
              <span className="min-w-0 truncate">{filtered.title}</span>
              <span className="shrink-0 font-normal">only</span>
              <IconSwitch />
            </>,
          )}
          <button type="button" aria-label="Show all projects" onClick={() => scope.setProjectId(null)} className="flex w-12 shrink-0 items-center justify-center focus-visible:-outline-offset-2 focus-visible:outline-on-accent">
            <IconClose />
          </button>
        </>
      )}
    </div>
  );
}

function tabClass(active: boolean) {
  return cx(
    "relative flex min-w-0 flex-col items-center justify-center gap-1 rounded-control text-tab font-medium",
    active ? "bg-bg text-fg shadow-[inset_0_0_0_1px_var(--line)]" : "text-muted",
  );
}

const TAB_MARKER = "absolute top-1.5 left-[calc(50%+9px)] size-2";

/** Bottom tabs: the four lists, then More. `raised` keeps them over the scrim of a sheet that stands on them. */
export function PhoneTabs({ needsInput, more, onMore, raised }: { needsInput: number; more: boolean; onMore: () => void; raised: boolean }) {
  const alert = useMachineAttention().tone;
  // More stands for the tab pages opened from it.
  const nav = bootNav(useLocation().pathname);
  const fromMore = MORE_DESTINATIONS.some((d) => d.to === nav);
  return (
    <nav
      {...bootVariant(useBoot(), "strip:tabs")}
      aria-label="Main"
      className={cx(
        "fixed inset-x-0 bottom-0 grid h-(--phone-tabs) grid-cols-5 gap-0.5 bg-ground pt-1.5 pr-[calc(0.25rem+env(safe-area-inset-right))] pb-[calc(0.25rem+env(safe-area-inset-bottom))] pl-[calc(0.25rem+env(safe-area-inset-left))] lg:hidden",
        raised ? "z-[47]" : "z-[42]",
      )}
    >
      {TABS.map((t) => (
        <NavLink key={t.to} to={t.to} end={t.to === "/"} className={({ isActive }) => tabClass(isActive && !more)}>
          {t.tabIcon}
          {t.label}
          {t.to === "/" && needsInput > 0 ? <span className={cx(TAB_MARKER, "bg-need")} aria-label={`${needsInput} need input`} /> : null}
        </NavLink>
      ))}
      <button type="button" aria-haspopup="dialog" aria-expanded={more} onClick={onMore} className={tabClass(more || fromMore)}>
        <IconMenu size={TAB_ICON} />
        More
        {alert === null ? null : (
          <>
            <span aria-hidden className={cx(TAB_MARKER, "bg-(--c)", toneClass(alert))} />
            <span className="sr-only">, a machine needs attention</span>
          </>
        )}
      </button>
    </nav>
  );
}

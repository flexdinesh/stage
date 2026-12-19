// The phone shell (below 1024px): the page as a sheet on Ground. A tab page has a top
// strip, a project row and the bottom tabs; any other page stacks over the one it came from, with its own header.
import type { ReactNode } from "react";
import { NavLink, useLocation } from "react-router";
import { bootNav } from "../lib/boot.ts";
import { totalLoad } from "../lib/scope.ts";
import { IconChevronDown, IconClose, IconDashboard, IconFilter, IconFolder, IconMenu, IconPlus, IconSchedules, IconSearch, IconTaskKind, IconTree } from "./icons.tsx";
import { usePageBehind } from "./NavHistory.tsx";
import { useNewTask } from "./NewTask.tsx";
import { NotificationsBell } from "./Notifications.tsx";
import { useScope } from "./Scope.tsx";
import { LoadCount, useProjectLoads } from "./Sidebar.tsx";
import { useStatusAlert } from "./StatusRow.tsx";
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

const STRIP_TITLE = "flex min-w-0 items-center gap-2 text-ui font-semibold";

/** A tab page's own name and glyph. Its heading is in the page for screen readers. */
const tabTitle = (tab: (typeof TABS)[number]) => (
  <>
    {tab.icon}
    <span className="truncate">{tab.label}</span>
  </>
);

/**
 * A stacked page's chrome: a sliver of the page behind with its name, and the sheet's header bar, which ends in Close.
 * The page lays its own title (`PageHeader`) and menu (`PhonePageMenu`) over the bar.
 */
export function PhoneStackHeader() {
  const { label, close } = usePageBehind();
  const boot = useBoot();
  return (
    <div {...bootVariant(boot, "strip:other")} className="lg:hidden">
      <div className="fixed inset-x-0 top-0 z-[42] h-(--phone-strip) bg-ground">
        {/* Closes like the button below, for a tap on the page it shows. */}
        <div aria-hidden onClick={close} className="absolute inset-x-4 top-[var(--inset-top)] bottom-0 truncate rounded-t-panel border border-b-0 border-line-strong bg-bg px-3.5 pt-1.5 text-small text-muted">
          {boot === null ? label : null}
        </div>
      </div>
      <div className="fixed inset-x-1 top-(--phone-strip) z-[42] flex h-[3.25rem] items-center justify-end rounded-t-sheet border border-b-line border-line-strong bg-bg pr-2 md:pr-4">
        <IconButton label={`Close, back to ${label}`} title="Close" icon={IconClose} onClick={close} className="enabled:text-fg" />
      </div>
    </div>
  );
}

/** The strip above a tab page's sheet: its name, then search, notifications and the page's create action. */
export function PhoneStrip({ onSearch, onOpenInbox }: { onSearch: () => void; onOpenInbox: () => void }) {
  const { pathname } = useLocation();
  const boot = useBoot();
  const newTask = useNewTask();
  const scope = useScope();
  const tab = TABS.find((t) => t.to === bootNav(pathname)) ?? TABS[0];
  const schedules = tab.to === "/schedules";
  return (
    // Fixed, not sticky (iOS WebKit can rasterize a sticky bar blurry after a PWA reload); --inset-top clears the iOS 26 PWA edge blur.
    <header {...bootVariant(boot, "strip:tabs")} className="fixed inset-x-0 top-0 z-[42] flex h-(--phone-strip) items-center gap-2 bg-ground pt-[var(--inset-top)] pr-[max(0.75rem,env(safe-area-inset-right))] pl-[max(1rem,env(safe-area-inset-left))] [--bg:var(--ground)] lg:hidden">
      {boot?.prerender === true ? (
        TABS.map((t) => <span key={t.to} {...bootVariant(boot, `strip:${t.to}`)} className={STRIP_TITLE}>{tabTitle(t)}</span>)
      ) : <span aria-hidden className={STRIP_TITLE}>{tabTitle(tab)}</span>}
      <div className="ml-auto flex shrink-0 items-center gap-2 [&_button:not(:last-child)]:text-fg max-md:[&_button>svg]:size-[18px]">
        <IconButton onClick={onSearch} label="Search" icon={IconSearch} />
        <NotificationsBell variant="ghost" onOpen={onOpenInbox} />
        <IconButton
          variant="primary"
          onClick={() => (schedules ? newTask(scope.projectId ?? undefined, "repeat") : newTask())}
          label={schedules ? "New schedule" : "New task"}
          icon={IconPlus}
        />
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

/** First row of every tab page: the project the page shows, opening the Projects sheet. Filtered, it turns Ink and clears. */
export function PhoneProjectRow({ onOpen }: { onOpen: () => void }) {
  const scope = useScope();
  const boot = useBoot();
  const { loads } = useProjectLoads();
  // The filter is known before its project's name.
  const loading = scope.projectId !== null && scope.project === null;
  const filtered = scope.project;
  const row = (content: ReactNode) => (
    <button type="button" onClick={onOpen} className={cx("flex min-w-0 flex-1 items-center gap-2.5 px-3 text-left text-ui font-medium focus-visible:-outline-offset-2", filtered !== null && "focus-visible:outline-on-accent")}>
      {content}
    </button>
  );
  return (
    <div className={cx("relative -mx-3 -mt-4 flex min-h-12 items-stretch border-b border-line md:-mx-5 md:-mt-6 md:mb-4 lg:hidden", filtered !== null && "bg-accent text-on-accent")}>
      {filtered === null ? row(
        <>
          <IconFolder size={16} />
          <span className="min-w-0 flex-1 truncate">
            {loading || boot?.prerender === true ? (
              <span {...bootVariant(boot, "scoped")}><SkeletonReveal><SkeletonBar className="h-3 w-24" /></SkeletonReveal></span>
            ) : null}
            {loading ? null : <span {...bootVariant(boot, "all")}>All projects</span>}
          </span>
          <LoadCount load={totalLoad(loads.values())} />
          <span className="text-muted"><IconChevronDown /></span>
        </>,
      ) : (
        <>
          {row(
            <>
              <IconFilter size={16} />
              <span className="min-w-0 truncate">{filtered.title}</span>
              <span className="shrink-0 font-normal">only</span>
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
  const alert = useStatusAlert();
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
      <button type="button" aria-haspopup="dialog" aria-expanded={more} onClick={onMore} className={tabClass(more)}>
        <IconMenu size={TAB_ICON} />
        More
        {alert === null ? null : (
          <>
            <span aria-hidden className={cx(TAB_MARKER, "bg-(--c)", toneClass(alert))} />
            <span className="sr-only">, a connection needs attention</span>
          </>
        )}
      </button>
    </nav>
  );
}

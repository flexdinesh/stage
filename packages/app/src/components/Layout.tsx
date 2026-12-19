import { useCallback, useEffect, useId, useRef, useState, type CSSProperties, type RefObject } from "react";
import { Link, NavLink, Outlet, useLocation, useSearchParams } from "react-router";
import { useAppIcon, useBadge } from "../api/queries.ts";
import { usePlatform } from "../platform/context.tsx";
import { INBOX_PARAM } from "../lib/inbox.ts";
import { isScopedPath } from "../lib/scope.ts";
import { useAccountOnly, useActiveTeam } from "./access/SessionContext.ts";
import { CommandPalette } from "./CommandPalette.tsx";
import { HostBanner } from "./Host.tsx";
import { IconBack, IconClose, IconCog, IconDashboard, IconFilter, IconMenu, IconPlus, IconSearch, IconSchedules, IconStep, IconTaskKind, IconTree } from "./icons.tsx";
import { LaunchGateProvider } from "./LaunchGate.tsx";
import { RunDraftProvider } from "./RunDrafts.tsx";
import { BackForward, NavHistoryProvider, PhoneBack, useCanGoBack } from "./NavHistory.tsx";
import { NewTaskProvider, useNewTask } from "./NewTask.tsx";
import { NotificationToasts, NotificationsBell, NotificationsDrawer, usePresence, usePushRefresh, useSystemNotificationSync } from "./Notifications.tsx";
import { PhoneMenu } from "./PhoneMenu.tsx";
import { PullToReload } from "./PullToReload.tsx";
import { ScopeProvider, useScope } from "./Scope.tsx";
import { bootVariant, useBoot } from "./boot/BootContext.ts";
import { useBootRecord } from "./boot/useBootRecord.ts";
import { LoadCount, ProjectNav, SideLink, useDashboardLoad } from "./Sidebar.tsx";
import { SidebarResize, useSidebarWidth } from "./SidebarResize.tsx";
import { SettingsMenu } from "./SettingsMenu.tsx";
import { useStatusAlert } from "./StatusRow.tsx";
import { SidebarTeamTrigger, useTeamSwitcher } from "./TeamSwitcher.tsx";
import { Button, Drawer, IconButton, Kbd, PickerButton, SkeletonBar, SkeletonReveal, cx, rowButtonClass, toneClass } from "./ui.tsx";

/** Phone tab bar icon size (Material nav bars draw 24px glyphs; iOS ~25px). */
const TAB_ICON = 24;

const TABS = [
  { to: "/", label: "Dashboard", icon: <IconDashboard size={TAB_ICON} /> },
  { to: "/tasks", label: "Tasks", icon: <IconTaskKind size={TAB_ICON} /> },
  { to: "/trees", label: "Trees", icon: <IconTree size={TAB_ICON} /> },
  { to: "/schedules", label: "Schedules", icon: <IconSchedules size={TAB_ICON} /> },
] as const;

/** Phone tab roots: the top bar keeps the burger there instead of Back. */
const TAB_ROOTS: readonly string[] = TABS.map((t) => t.to);

function tabClass(active: boolean) {
  return cx(
    "relative flex flex-col items-center justify-center gap-1 rounded-control text-tab font-medium",
    active ? "bg-panel text-fg shadow-[inset_0_0_0_1px_var(--line)]" : "text-muted",
  );
}

/** Stepped-bars glyph + wordmark; the top step turns Waiting Yellow while anything needs input. */
function Mark({ needsInput }: { needsInput: number }) {
  return (
    <Link to="/" className="flex shrink-0 items-center gap-2 font-bold tracking-[-0.02em] whitespace-nowrap">
      <svg width={16} height={16} viewBox="0 0 16 16" aria-hidden className="shrink-0 fill-current">
        <rect x={1} y={11} width={14} height={3} />
        <rect x={3} y={7} width={10} height={3} opacity={0.72} />
        <rect
          x={5}
          y={3}
          width={6}
          height={3}
          className={cx(
            "transition-[fill,opacity] duration-150 motion-reduce:transition-none",
            needsInput > 0 ? "fill-need" : "opacity-44",
          )}
        />
      </svg>
      <span>stage</span>
    </Link>
  );
}

function isTyping(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  return target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName);
}

/** Updates the host's attention indicator (browser: tab favicon and installed app badge). */
function useAttention(count: number | undefined) {
  const { attention } = usePlatform();
  useEffect(() => attention.setNeedsInput(count), [attention, count]);
}

/**
 * After the person switches team (this tab only), say so and move focus to the new page's heading, so keyboard and
 * screen-reader users land at the top of the new team's Dashboard instead of on a control that no longer exists.
 */
function useTeamArrival(contentRef: RefObject<HTMLElement | null>, regionRef: RefObject<HTMLElement | null>) {
  const active = useActiveTeam();
  const name = active?.switched === true ? active.team.name : null;
  useEffect(() => {
    if (name === null) return;
    // The live region is in the page from the start, so filling it now is announced.
    if (regionRef.current !== null) regionRef.current.textContent = `Switched to ${name}`;
    const heading = contentRef.current?.querySelector("h1");
    if (heading instanceof HTMLElement) {
      heading.tabIndex = -1;
      heading.focus({ preventScroll: true });
    }
  }, [name, contentRef, regionRef]);
}

/** Shows the server's app icon and name in host chrome (tab icon; desktop Dock icon and window title). */
function useAppIdentity() {
  const { appIdentity } = usePlatform();
  const icon = useAppIcon().data;
  const version = icon?.version;
  const name = icon?.name;
  useEffect(() => {
    if (appIdentity !== undefined && version !== undefined && name !== undefined) appIdentity.set({ iconVersion: version, name });
  }, [appIdentity, version, name]);
}

function Shell() {
  const badge = useBadge().data;
  useAttention(badge?.unread ?? badge?.needsInput);
  useAppIdentity();
  usePushRefresh();
  useSystemNotificationSync();
  usePresence();
  const needsInput = badge?.needsInput ?? 0;
  const [inbox, setInbox] = useState(false);
  const openInbox = useCallback(() => setInbox(true), []);
  const newTask = useNewTask();
  const [palette, setPalette] = useState(false);
  const location = useLocation();
  const boot = useBoot();
  const booting = boot !== null;
  const [params, setParams] = useSearchParams();
  const inboxRequested = !booting && params.has(INBOX_PARAM);
  const contentRef = useRef<HTMLElement>(null);
  const arrivalRef = useRef<HTMLParagraphElement>(null);
  useTeamArrival(contentRef, arrivalRef);
  const teamSwitcher = useTeamSwitcher();
  const closePalette = useCallback(() => setPalette(false), []);
  const openNewTask = useCallback(() => newTask(), [newTask]);

  // `?inbox` (desktop summary notification click, cold start or an existing route) opens the drawer
  // when it appears; the effect then drops the param so a reload or Back does not reopen it.
  const [inboxRequestSeen, setInboxRequestSeen] = useState(false);
  if (inboxRequested !== inboxRequestSeen) {
    setInboxRequestSeen(inboxRequested);
    if (inboxRequested) setInbox(true);
  }
  useEffect(() => {
    if (!inboxRequested) return;
    setParams(
      (current) => {
        const next = new URLSearchParams(current);
        next.delete(INBOX_PARAM);
        return next;
      },
      { replace: true },
    );
  }, [inboxRequested, setParams]);

  useEffect(() => {
    if (booting) return;
    function onKey(e: KeyboardEvent) {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPalette((p) => !p);
        return;
      }
      const modalOpen = document.querySelector('[aria-modal="true"]') !== null;
      if (e.key.toLowerCase() === "n" && !e.ctrlKey && !e.metaKey && !e.altKey && !isTyping(e.target) && !modalOpen) {
        e.preventDefault();
        newTask();
      }
    }
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [booting, newTask]);

  // The phone menu belongs to the history entry it opened on, so any navigation closes it.
  const [menuAt, setMenuAt] = useState<string | null>(null);
  const closeMenu = useCallback(() => setMenuAt(null), []);
  const dashboardLoad = useDashboardLoad();
  const scope = useScope();
  useBootRecord("app", teamSwitcher !== null, scope.projectId !== null);
  const filteredProject = isScopedPath(location.pathname) ? scope.project : null;
  // The filter is known before its project's name.
  const scopeLoading = scope.projectId !== null && scope.project === null;
  const [scopeSheet, setScopeSheet] = useState(false);
  const canGoBack = useCanGoBack();
  const showBack = canGoBack && !TAB_ROOTS.includes(location.pathname);
  const statusAlert = useStatusAlert();
  const { hostHistoryControls } = usePlatform();
  const sidebarId = useId();
  const shellRef = useRef<HTMLDivElement>(null);
  const sidebar = useSidebarWidth(shellRef);
  const sidebarStyle: CSSProperties & { "--sidebar-width": string } = { "--sidebar-width": sidebar.width + "px" };

  return (
    <div
      ref={shellRef}
      style={sidebarStyle}
      data-resizing={sidebar.resizing || undefined}
      className="min-h-dvh bg-bg text-fg lg:grid lg:grid-cols-[var(--sidebar-width)_minmax(0,1fr)] data-resizing:select-none data-resizing:[&_*]:cursor-col-resize!"
    >
      {/* Laptop sidebar: dvh, not vh (tablet browsers size vh with their toolbars hidden, pushing the bottom row off screen). */}
      <aside id={sidebarId} className="sticky top-0 z-40 hidden h-dvh min-w-0 flex-col border-r border-line bg-bg pt-[var(--edge-band)] lg:flex">
        <div className="flex h-12 shrink-0 items-center gap-2 border-b border-line pr-3 pl-4">
          <Mark needsInput={needsInput} />
          {/* A browser tab has its own arrows; the desktop shell and an installed app window do not. */}
          {hostHistoryControls === true ? null : (
            <div {...bootVariant(boot, "arrows")} className="ml-auto">
              <BackForward />
            </div>
          )}
        </div>
        {teamSwitcher !== null ? (
          <div className="shrink-0 px-3 pt-3">
            <SidebarTeamTrigger active={teamSwitcher} />
          </div>
        ) : boot?.team === true ? (
          <div {...bootVariant(boot, "team")} className="shrink-0 px-3 pt-3">
            <div className={cx(rowButtonClass(), "rounded-control border border-line-strong bg-surface")}>
              <SkeletonReveal><SkeletonBar className="h-3 w-28" /></SkeletonReveal>
            </div>
          </div>
        ) : null}
        <div className="flex shrink-0 gap-2 px-3 pt-3">
          <button
            type="button"
            onClick={() => setPalette(true)}
            aria-label="Search tasks, projects"
            className="flex h-8 min-w-0 flex-1 items-center gap-2 rounded-control border border-line-strong bg-surface px-2.5 text-small whitespace-nowrap text-muted transition-colors duration-150 hover:text-fg"
          >
            <IconSearch size={14} />
            Search
            <Kbd className="ml-auto">Ctrl K</Kbd>
          </button>
          <IconButton variant="primary" onClick={() => newTask()} title="New task (N)" label="New task" icon={IconPlus} />
        </div>
        <nav aria-label="Main" className="flex shrink-0 flex-col px-2 pt-3">
          <SideLink to="/" icon={<IconDashboard />} label="Dashboard" count={<LoadCount load={dashboardLoad} />} />
          <SideLink to="/tasks" icon={<IconTaskKind />} label="Tasks" />
          <SideLink to="/trees" icon={<IconTree />} label="Trees" />
          <SideLink to="/schedules" icon={<IconSchedules />} label="Schedules" />
        </nav>
        <div className="min-h-0 flex-1 overflow-y-auto px-2 pt-1 pb-3">
          <ProjectNav />
        </div>
        {/* Bottom row: popovers here anchor to the row (their wrappers are static), opening above it. */}
        <div className="relative flex h-[calc(3rem+env(safe-area-inset-bottom))] shrink-0 items-center gap-1.5 border-t border-line px-3 pb-[env(safe-area-inset-bottom)]">
          <SettingsMenu sidebar={sidebar} />
          <div className="ml-auto">
            <NotificationsBell onOpen={openInbox} />
          </div>
        </div>
        <SidebarResize sidebarId={sidebarId} width={sidebar.width} maxWidth={sidebar.maxWidth} onPreview={sidebar.setPreviewWidth} onResize={sidebar.setWidth} />
      </aside>

      {/* Laptop top band (0 high outside the installed iOS/iPadOS app): iPadOS colors the status bar from it instead of frosting it. */}
      <div aria-hidden="true" className="fixed inset-x-0 top-0 z-40 hidden h-[var(--edge-band)] bg-bg lg:block">
        {/* Carries the sidebar rule up through the band. */}
        <div className="absolute inset-y-0 left-[calc(var(--sidebar-width)-1px)] w-px bg-line" />
      </div>

      <div className="min-w-0 pt-[calc(3.25rem+var(--inset-top))] lg:pt-[var(--edge-band)]">
      {/* Phone top bar: fixed, not sticky (iOS WebKit can rasterize a sticky bar blurry after a PWA reload); --inset-top clears the iOS 26 PWA edge blur. */}
      <header className="fixed inset-x-0 top-0 z-40 flex h-[calc(3.25rem+var(--inset-top))] items-center gap-2 border-b border-line bg-bg pt-[var(--inset-top)] pr-[max(0.875rem,env(safe-area-inset-right))] pl-[max(0.875rem,env(safe-area-inset-left))] lg:hidden">
        {/* Fixed slot: Back and the burger swap without moving the rest of the bar. Pulled out so the glyph, not its box, meets the page edge. */}
        <div className="-ml-2.5 flex w-10 shrink-0 items-center max-md:[&_button>svg]:size-[18px]">
          {showBack ? <PhoneBack /> : (
            <span className="relative flex">
              <IconButton
                icon={IconMenu}
                label={statusAlert === null ? "Menu" : "Menu, a connection needs attention"}
                aria-haspopup="dialog"
                onClick={() => setMenuAt(location.key)}
                className="enabled:text-fg"
              />
              {statusAlert === null ? null : (
                <span aria-hidden className={cx("pointer-events-none absolute top-1 right-1 size-2 bg-(--c)", toneClass(statusAlert))} />
              )}
            </span>
          )}
        </div>
        {filteredProject === null ? (
          <PickerButton
            mono
            onClick={() => setScopeSheet(true)}
            aria-label={`Project: ${scope.project?.title ?? (scopeLoading ? "loading" : "All projects")}`}
            className="min-w-0"
          >
            {scopeLoading || boot?.prerender === true ? (
              <span {...bootVariant(boot, "scoped")}><SkeletonReveal><SkeletonBar className="h-3 w-24" /></SkeletonReveal></span>
            ) : null}
            {scopeLoading ? null : <span {...bootVariant(boot, "all")} className="min-w-0 truncate">{scope.project?.title ?? "All projects"}</span>}
          </PickerButton>
        ) : (
          <div className="flex min-w-0 items-center rounded-control bg-accent">
            <Button
              variant="primary"
              className="min-w-0 px-2! font-mono focus-visible:-outline-offset-2 focus-visible:outline-on-accent"
              aria-label={`Project: ${filteredProject.title} only`}
              onClick={() => setScopeSheet(true)}
            >
              <span className="max-[360px]:hidden"><IconFilter /></span>
              <span className="truncate">{filteredProject.title}</span>
              <span className="max-[375px]:hidden">only</span>
            </Button>
            <Button
              variant="primary"
              className="w-control shrink-0 px-0! focus-visible:-outline-offset-2 focus-visible:outline-on-accent"
              aria-label="Show all projects"
              onClick={() => scope.setProjectId(null)}
            >
              <IconClose />
            </Button>
          </div>
        )}
        <div className="ml-auto flex shrink-0 items-center gap-2 [&_button:not(:last-child)]:text-fg max-md:[&_button>svg]:size-[18px]">
          <NotificationsBell variant="ghost" onOpen={openInbox} />
          <IconButton onClick={() => setPalette(true)} label="Search" icon={IconSearch} />
          <IconButton variant="primary" onClick={() => newTask()} label="New task" icon={IconPlus} />
        </div>
      </header>

      <PullToReload key={location.key} contentRef={contentRef} />

      {/* Relative positioning keeps fixed task actions anchored to the viewport during a pull. */}
      <main ref={contentRef} className="relative top-[var(--pull-offset,0px)] mx-auto w-full max-w-[1240px] px-3 pt-4 pb-[calc(6rem+env(safe-area-inset-bottom))] transition-[top] duration-180 ease-out data-pulling:transition-none motion-reduce:transition-none md:px-6 md:pt-6 lg:pb-10">
        <HostBanner />
        <Outlet />
      </main>

      {/* A slow start's note where the page title cannot carry it: on phones, and on pages outside the tabs. */}
      {boot === null || boot.note === null ? null : (
        <p className={cx(
          "fixed bottom-[calc(3.75rem+env(safe-area-inset-bottom))] left-0 z-40 px-3 py-2 font-mono text-detail text-muted md:px-6 lg:bottom-2 lg:left-[var(--sidebar-width)]",
          TAB_ROOTS.includes(location.pathname) && "lg:hidden",
        )}>
          <span className="font-bold text-fg">{"//"}</span> {boot.note}
        </p>
      )}

      {/* Phone bottom tabs */}
      <nav
        aria-label="Main"
        className="fixed inset-x-0 bottom-0 z-40 grid h-[calc(3.75rem+env(safe-area-inset-bottom))] grid-cols-4 gap-0.5 border-t border-line bg-bg pt-1 pr-[calc(0.25rem+env(safe-area-inset-right))] pb-[calc(0.25rem+env(safe-area-inset-bottom))] pl-[calc(0.25rem+env(safe-area-inset-left))] lg:hidden"
      >
        {TABS.map((t) => (
          <NavLink
            key={t.to}
            to={t.to}
            end={t.to === "/"}
            className={({ isActive }) => tabClass(isActive)}
          >
            {t.icon}
            {t.label}
            {t.to === "/" && needsInput > 0 ? (
              <span className="absolute top-1.5 left-[calc(50%+9px)] size-2 bg-need" aria-label={`${needsInput} need input`} />
            ) : null}
          </NavLink>
        ))}
      </nav>

      </div>

      {scopeSheet ? (
        <Drawer title="Projects" onClose={() => setScopeSheet(false)}>
          {/* Tab pages hide their header below 1024px, so the scoped project's settings link lives here. */}
          {scope.project === null ? null : (
            <Link
              to={`/projects/${scope.project.id}`}
              onClick={() => setScopeSheet(false)}
              className={cx(rowButtonClass(), "mb-3 gap-3 rounded-control border border-line text-body")}
            >
              <IconCog size={16} />
              <span className="min-w-0 flex-1 truncate">Project settings</span>
              <span className="text-muted"><IconStep /></span>
            </Link>
          )}
          <ProjectNav touch onPick={() => setScopeSheet(false)} />
        </Drawer>
      ) : null}

      {menuAt === location.key ? (
        <PhoneMenu
          mark={<Mark needsInput={needsInput} />}
          onClose={closeMenu}
          onOpenInbox={() => {
            closeMenu();
            openInbox();
          }}
        />
      ) : null}

      {inbox ? (
        <NotificationsDrawer onClose={() => setInbox(false)} />
      ) : (
        <NotificationToasts onOpenInbox={openInbox} />
      )}

      {palette ? <CommandPalette onClose={closePalette} onNewTask={openNewTask} /> : null}
      <p ref={arrivalRef} className="sr-only" aria-live="polite" />
    </div>
  );
}

/**
 * Account and instance administration without a team (Teams v1): the page alone under the mark, with no work
 * navigation, badges or work providers, so no team-scoped request starts here.
 */
function AccountOnlyLayout() {
  return (
    <div className="min-h-dvh bg-bg text-fg">
      <header className="flex h-[calc(3.25rem+var(--inset-top))] items-center gap-3 border-b border-line pt-[var(--inset-top)] pr-[max(1rem,env(safe-area-inset-right))] pl-[max(1rem,env(safe-area-inset-left))] lg:h-12">
        <Mark needsInput={0} />
        <Link to="/" className="ml-auto inline-flex items-center gap-1 text-small text-muted transition-colors duration-150 hover:text-fg">
          <IconBack size={14} /> Back
        </Link>
      </header>
      <main className="mx-auto w-full max-w-[880px] px-3 pt-4 pb-[calc(2.5rem+env(safe-area-inset-bottom))] md:px-6 md:pt-6">
        <Outlet />
      </main>
    </div>
  );
}

export function Layout() {
  const accountOnly = useAccountOnly();
  if (accountOnly) {
    return (
      <NavHistoryProvider>
        <AccountOnlyLayout />
      </NavHistoryProvider>
    );
  }
  return (
    <NavHistoryProvider>
      <ScopeProvider>
        <RunDraftProvider>
          <LaunchGateProvider>
            <NewTaskProvider>
              <Shell />
            </NewTaskProvider>
          </LaunchGateProvider>
        </RunDraftProvider>
      </ScopeProvider>
    </NavHistoryProvider>
  );
}

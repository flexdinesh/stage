import { useEffect, type ComponentType, type ReactElement } from "react";
import { Navigate, createBrowserRouter, useLocation, useParams, type RouteObject } from "react-router";
import { machinePath, oldConnectionsPath } from "./lib/machinePages.ts";
import { SETTINGS_PATH } from "./lib/settings.ts";
import { MachineSkeleton, MachinesSkeleton, ScheduleSkeleton, SettingsSkeleton, SharedInstructionsSkeleton, SnippetsSkeleton, TabbedSkeleton, TreeSkeleton } from "./components/PageSkeletons.tsx";
import { Layout } from "./components/Layout.tsx";
import { AccessGate, GateError } from "./components/access/AccessGate.tsx";
import { RouteError } from "./components/ErrorBoundary.tsx";
import { DashboardPage } from "./pages/DashboardPage.tsx";
import { NotFoundPage } from "./pages/NotFoundPage.tsx";
import { NotesPage } from "./pages/NotesPage.tsx";
import { ProjectDetailPage } from "./pages/ProjectDetailPage.tsx";
import { ProjectsPage } from "./pages/ProjectsPage.tsx";
import { SchedulesPage } from "./pages/SchedulesPage.tsx";
import { StatsPage } from "./pages/StatsPage.tsx";
import { TaskDetailPage, TaskDetailSkeleton, TaskRoute } from "./pages/TaskDetailPage.tsx";
import { SessionRoute } from "./components/session/SessionView.tsx";
import { TasksPage } from "./pages/TasksPage.tsx";
import { TreesPage } from "./pages/TreesPage.tsx";

/** A page loaded on first visit (its own chunk), kept once loaded: a later router renders it at once. */
function lazyPage(load: () => Promise<ComponentType>) {
  let loaded: ComponentType | undefined;
  return { current: () => loaded, load: async () => (loaded ??= await load()) };
}
type LazyPage = ReturnType<typeof lazyPage>;

const PAGES = {
  tree: lazyPage(async () => (await import("./pages/TreeDetailPage.tsx")).TreeDetailPage),
  schedule: lazyPage(async () => (await import("./pages/ScheduleDetailPage.tsx")).ScheduleDetailPage),
  sessionRef: lazyPage(async () => (await import("./pages/SessionRefPage.tsx")).SessionRefPage),
  machines: lazyPage(async () => (await import("./pages/MachinesPage.tsx")).MachinesPage),
  machine: lazyPage(async () => (await import("./pages/MachinePage.tsx")).MachinePage),
  agentSetup: lazyPage(async () => (await import("./pages/AgentSetupPage.tsx")).AgentSetupPage),
  snippets: lazyPage(async () => (await import("./pages/SnippetsPage.tsx")).SnippetsPage),
  settings: lazyPage(async () => (await import("./pages/SettingsPage.tsx")).SettingsGeneralPage),
  notifications: lazyPage(async () => (await import("./pages/SettingsPage.tsx")).SettingsNotificationsPage),
  vault: lazyPage(async () => (await import("./pages/SettingsPage.tsx")).SettingsVaultPage),
  account: lazyPage(async () => (await import("./pages/SettingsPage.tsx")).SettingsAccountPage),
  teamPeople: lazyPage(async () => (await import("./pages/TeamAdminPage.tsx")).TeamPeoplePage),
  teamInvitations: lazyPage(async () => (await import("./pages/TeamAdminPage.tsx")).TeamInvitationsPage),
  admin: lazyPage(async () => (await import("./pages/AdminPage.tsx")).AdminHomePage),
  adminTeams: lazyPage(async () => (await import("./pages/InstanceTeamsPage.tsx")).InstanceTeamsPage),
  adminTeam: lazyPage(async () => (await import("./pages/InstanceTeamsPage.tsx")).InstanceTeamPage),
  adminPeople: lazyPage(async () => (await import("./pages/AdminPage.tsx")).AdminPeoplePage),
  adminInvitations: lazyPage(async () => (await import("./pages/AdminPage.tsx")).AdminInvitationsPage),
  devUi: lazyPage(async () => (await import("./pages/DevUiPage.tsx")).DevUiPage),
};

/** The startup skeleton never renders a lazy page (it may need the account): it shows the page's own and fetches it. */
function Preload({ page, skeleton }: { page: LazyPage; skeleton: ReactElement }) {
  useEffect(() => {
    // A failed fetch is reported by the page itself, when it opens.
    page.load().catch(() => {});
  }, [page]);
  return skeleton;
}

/**
 * Navigating to a lazy page keeps the current one until it loads; opening it directly shows `skeleton` inside the
 * layout meanwhile.
 */
function lazyRoute(boot: boolean) {
  return (page: LazyPage, skeleton: ReactElement) => {
    if (boot) return { element: <Preload page={page} skeleton={skeleton} /> };
    const Component = page.current();
    return Component === undefined ? { lazy: async () => ({ Component: await page.load() }), hydrateFallbackElement: skeleton } : { Component };
  };
}

function GoalRedirect() {
  const { id = "" } = useParams();
  const { search } = useLocation();
  return <Navigate to={{ pathname: `/notes/${id}`, search }} replace />;
}

function ConnectionsRedirect() {
  const { search } = useLocation();
  return <Navigate to={oldConnectionsPath(search)} replace />;
}

function MachineRedirect() {
  const { id = "" } = useParams();
  return <Navigate to={machinePath(Number(id))} replace />;
}

/** The app's pages; `boot` draws them for the startup skeleton. */
export function workRoutes({ boot = false }: { boot?: boolean } = {}): RouteObject[] {
  const page = lazyRoute(boot);
  const admin = <TabbedSkeleton title="Admin" />;
  const team = <TabbedSkeleton title="Team" />;
  const session = <TaskDetailSkeleton session />;
  return [
    {
      path: "/",
      element: <Layout />,
      // A layout-level fallback for errors in the shell itself.
      errorElement: <RouteError />,
      children: [
        {
          // Page errors render inside the layout, so the sidebar and navigation survive.
          errorElement: <RouteError />,
          children: [
            { index: true, element: <DashboardPage /> },
            { path: "tasks", element: <TasksPage /> },
            { path: "trees", element: <TreesPage /> },
            { path: "trees/:id", ...page(PAGES.tree, <TreeSkeleton />) },
            { path: "notes", element: <NotesPage /> },
            { path: "notes/new", element: <NotesPage /> },
            { path: "notes/:id", element: <NotesPage /> },
            // Goals became notes and kept their ids.
            { path: "goals", element: <Navigate to="/notes" replace /> },
            { path: "goals/:id", element: <GoalRedirect /> },
            { path: "stats", element: <StatsPage /> },
            { path: "projects", element: <ProjectsPage /> },
            { path: "projects/:id", element: <ProjectDetailPage /> },
            {
              path: "tasks/:id",
              element: <TaskDetailPage />,
              children: [
                { index: true, element: <TaskRoute /> },
                { path: "session/:attempt?", element: <SessionRoute /> },
              ],
            },
            { path: "schedules", element: <SchedulesPage /> },
            { path: "schedules/:id", ...page(PAGES.schedule, <ScheduleSkeleton />) },
            { path: "connections/:connectionId/sessions/:sessionId", ...page(PAGES.sessionRef, session) },
            { path: "sessions/:sessionId", ...page(PAGES.sessionRef, session) },
            // The phone More page became a sheet on the tabs.
            { path: "more", element: <Navigate to={SETTINGS_PATH.general} replace /> },
            { path: "machines", ...page(PAGES.machines, <MachinesSkeleton />) },
            { path: "machines/:id/:tab?", ...page(PAGES.machine, <MachineSkeleton />) },
            { path: "agent-setup", ...page(PAGES.agentSetup, <SharedInstructionsSkeleton />) },
            { path: "snippets", ...page(PAGES.snippets, <SnippetsSkeleton />) },
            { path: "settings", ...page(PAGES.settings, <SettingsSkeleton tab="general" />) },
            // Machines and their harnesses were a tab of Settings.
            { path: "settings/connections", element: <ConnectionsRedirect /> },
            { path: "settings/machines/:id", element: <MachineRedirect /> },
            { path: "settings/notifications", ...page(PAGES.notifications, <SettingsSkeleton tab="notifications" />) },
            { path: "settings/vault", ...page(PAGES.vault, <SettingsSkeleton tab="vault" />) },
            { path: "settings/account", ...page(PAGES.account, <SettingsSkeleton tab="account" />) },
            { path: "team", element: <Navigate to="/team/people" replace /> },
            { path: "team/people", ...page(PAGES.teamPeople, team) },
            { path: "team/invitations", ...page(PAGES.teamInvitations, team) },
            { path: "admin", ...page(PAGES.admin, admin) },
            { path: "admin/teams", ...page(PAGES.adminTeams, admin) },
            { path: "admin/teams/:teamId", ...page(PAGES.adminTeam, admin) },
            { path: "admin/people", ...page(PAGES.adminPeople, admin) },
            { path: "admin/invitations", ...page(PAGES.adminInvitations, admin) },
            // Primitives gallery: unlinked.
            { path: "dev/ui", ...page(PAGES.devUi, <TabbedSkeleton title="UI" />) },
            { path: "*", element: <NotFoundPage /> },
          ],
        },
      ],
    },
  ];
}

/**
 * One router per access scope: bare paths for personal and pre-Teams servers, `/t/{teamId}` for a Teams v1 team, so
 * every absolute link and navigation stays inside the tab's team. A location outside the basename matches nothing;
 * the gate's error element covers it while the access root decides (components/access/AccessRoot.tsx).
 */
export function createWorkRouter(basename: string) {
  return createBrowserRouter([{ element: <AccessGate />, errorElement: <GateError />, children: workRoutes() }], { basename });
}

export type WorkRouter = ReturnType<typeof createWorkRouter>;

let homeRequested = false;
/** A server switch opens the next router at the Dashboard, unless a later host navigation names a page. */
export function requestHome(home = true) {
  homeRequested = home;
}
/** Whether the next router opens at the Dashboard, so the startup skeleton shows that page. */
export const homeRequestPending = () => homeRequested;
export function takeHomeRequest(): boolean {
  const requested = homeRequested;
  homeRequested = false;
  return requested;
}

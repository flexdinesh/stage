import { QueryClientProvider } from "@tanstack/react-query";
import { useEffect, useLayoutEffect, useState } from "react";
import { Navigate, Outlet, isRouteErrorResponse, useLocation, useNavigate, useRouteError } from "react-router";
import { grantKind, LOGIN_PATH, returnToWork } from "../../lib/accessPaths.ts";
import { BOOT_KEY, formatBoot } from "../../lib/boot.ts";
import { isDeciding, type Access } from "../../lib/accessState.ts";
import { splitTeamPath } from "../../lib/teamScope.ts";
import { PlatformProvider, usePlatform } from "../../platform/context.tsx";
import { RouteError } from "../ErrorBoundary.tsx";
import { Button } from "../ui.tsx";
import { AccessFrame, FormProblem, GrantScreen, LoginScreen } from "./AccessScreens.tsx";
import { BrandFrame } from "./BrandFrames.tsx";
import { AccountOnlyContext, ActiveTeamContext, SharedAccountContext, useAccess, useGrantHold, type AccessControls } from "./SessionContext.ts";
import { TeamStepScreen } from "./TeamScreens.tsx";

/** Account and instance administration pages: reachable without a team (they read no team data). */
export function isAccountOnlyPath(pathname: string): boolean {
  const path = pathname.toLowerCase().replace(/\/+$/, "");
  return path === "/settings/account" || path === "/admin" || path.startsWith("/admin/");
}

function useSessionChanged(controls: AccessControls) {
  const { sessionLifecycle } = usePlatform();
  return () => {
    controls.check(true);
    sessionLifecycle?.changed();
  };
}

/** The root route of every router: decides access before any work route mounts. */
export function AccessGate() {
  const { view, controls } = useAccess();
  const location = useLocation();
  const navigate = useNavigate();
  const sessionChanged = useSessionChanged(controls);
  const grant = grantKind(location.pathname);
  const onLogin = location.pathname.toLowerCase().replace(/\/+$/, "") === LOGIN_PATH;
  const [passwordReset, setPasswordReset] = useState(false);
  const { capture, forget } = useGrantHold();
  const { pathname, search, hash } = location;
  // A link's secret leaves the address bar and history before the account is read (so no team entry path carries it),
  // and is held above the routers for inline sign-in.
  useLayoutEffect(() => {
    if (grant === null || hash === "") return;
    capture(grant, new URLSearchParams(hash.slice(1)).get("token") ?? "");
    void navigate(pathname + search, { replace: true });
  }, [capture, grant, hash, navigate, pathname, search]);
  const settled = view.kind !== "checking";
  useEffect(() => {
    if (grant === null && settled) forget();
  }, [forget, grant, settled]);
  const { storage } = usePlatform();
  const complete = (destination: string, stillHere: boolean) => {
    // The recheck that follows waits in the frame it is about to show.
    storage.set(BOOT_KEY, formatBoot({ kind: destination === LOGIN_PATH ? "login" : "app" }));
    if (stillHere) {
      setPasswordReset(destination === LOGIN_PATH);
      void navigate(destination, { replace: true });
    }
    sessionChanged();
  };

  // The access root shows the startup skeleton over a view still being decided; a link's page waits under the brand.
  if (isDeciding(view)) return grant === null ? null : <BrandFrame />;
  if (view.kind === "error") {
    return (
      <AccessFrame title="Stage is unavailable">
        <FormProblem error={view.error} />
        <Button onClick={() => controls.check(true)}>Try again</Button>
      </AccessFrame>
    );
  }
  // A team path on a server without Teams (or before the team router mounts) is its inner path.
  const bareTeamPath = splitTeamPath(location.pathname).teamId === null ? null : splitTeamPath(returnToWork(location)).rest;
  if (view.kind === "personal") {
    if (grant !== null || onLogin) return <Navigate to="/" replace />;
    return bareTeamPath === null ? <Outlet /> : <Navigate to={bareTeamPath} replace />;
  }
  if (grant !== null) {
    const signedIn = view.kind === "signed_in" || view.kind === "teams" ? view.account.email : null;
    return <GrantScreen key={grant} kind={grant} signedIn={signedIn} sessionChanged={sessionChanged}
      onComplete={(stillHere) => complete(grant === "reset" ? LOGIN_PATH : "/", stillHere)} />;
  }
  if (view.kind === "setup_pending") {
    return (
      <AccessFrame title="Waiting for the owner">
        <p className="text-body text-muted">The server owner must create the first admin account before you can sign in.</p>
        <div><Button onClick={() => controls.check(true)}>Check again</Button></div>
      </AccessFrame>
    );
  }
  if (view.kind === "signed_out") {
    return <LoginScreen key={location.key} passwordReset={onLogin && passwordReset}
      onComplete={(stillHere) => complete(returnToWork(location), stillHere)} />;
  }
  if (view.kind === "teams") {
    if (isAccountOnlyPath(location.pathname)) {
      return <AccountOnly view={view} controls={controls} sessionChanged={sessionChanged} />;
    }
    return (
      <TeamStepScreen step={view.step} teams={view.teams} sessionChanged={sessionChanged}
        onChoose={controls.chooseTeam} onRetry={controls.retry} onCheck={() => controls.check()} />
    );
  }
  if (view.kind !== "signed_in") return null;
  if (onLogin) return <Navigate to="/" replace />;
  if (view.team === null && bareTeamPath !== null) return <Navigate to={bareTeamPath} replace />;
  return <SignedIn view={view} controls={controls} sessionChanged={sessionChanged} />;
}

function SignedIn({ view, controls, sessionChanged }: {
  view: Extract<Access, { kind: "signed_in" }>;
  controls: AccessControls;
  sessionChanged: () => void;
}) {
  const { account, team, teams, session, generation, entry } = view;
  const work = (
    <PlatformProvider key={generation} platform={session.platform}>
      <QueryClientProvider client={session.client}>
        <Outlet />
      </QueryClientProvider>
    </PlatformProvider>
  );
  return (
    <SharedAccountContext.Provider value={{
      account,
      refresh: () => controls.check(),
      sessionChanged,
      instanceAdmin: teams?.instanceAdmin ?? null,
    }}>
      {team === null || teams === null ? work : (
        <ActiveTeamContext.Provider value={{
          team,
          teams: teams.memberships,
          generation,
          switched: entry?.switched === true,
          switchTeam: controls.switchTeam,
        }}>
          {work}
        </ActiveTeamContext.Provider>
      )}
    </SharedAccountContext.Provider>
  );
}

/**
 * Account and administration without a team: the observer's account-only session, whose transport refuses every
 * team-scoped route, so nothing of any team can load here.
 */
function AccountOnly({ view, controls, sessionChanged }: {
  view: Extract<Access, { kind: "teams" }>;
  controls: AccessControls;
  sessionChanged: () => void;
}) {
  const { account, teams, session } = view;
  return (
    <SharedAccountContext.Provider value={{ account, refresh: () => controls.check(), sessionChanged, instanceAdmin: teams.instanceAdmin }}>
      <PlatformProvider platform={session.platform}>
        <QueryClientProvider client={session.client}>
          <AccountOnlyContext.Provider value={true}>
            <Outlet />
          </AccountOnlyContext.Provider>
        </QueryClientProvider>
      </PlatformProvider>
    </SharedAccountContext.Provider>
  );
}

/**
 * The root route's error element. A location the router cannot match while the access root moves to the right
 * router (or holds a prompt over it) shows a blank ground. Other errors keep the route error.
 */
export function GateError() {
  const error = useRouteError();
  if (isRouteErrorResponse(error) && error.status === 404) return <div aria-busy="true" className="min-h-dvh bg-bg" />;
  return <RouteError />;
}

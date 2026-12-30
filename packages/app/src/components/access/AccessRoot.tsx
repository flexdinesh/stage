import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { RouterProvider } from "react-router";
import { grantKind } from "../../lib/accessPaths.ts";
import { CHECKING, isDeciding, observeAccess, type Access, type AccessObserver } from "../../lib/accessState.ts";
import { splitOpenCode } from "../../lib/desktopOpen.ts";
import { splitTeamPath, teamBasename } from "../../lib/teamScope.ts";
import { useApi, usePlatform } from "../../platform/context.tsx";
import { createWorkRouter, requestHome, takeHomeRequest, type WorkRouter } from "../../router.tsx";
import { BootScreen } from "../boot/BootScreen.tsx";
import { AccessContext, GrantHoldContext, type AccessControls, type GrantHold, type HeldGrant } from "./SessionContext.ts";
import { TeamPromptScreen } from "./TeamScreens.tsx";

/** The router a view needs: one per mounted team (by generation), else one bare router for every other state. */
function routerScope(view: Access): { key: string; team: number | null; entry: string | null } {
  if (view.kind === "signed_in" && view.team !== null) {
    return { key: `team:${view.generation}`, team: view.team.id, entry: view.entry?.path ?? "/" };
  }
  return { key: "bare", team: null, entry: null };
}

/**
 * The mounted router, outside React state: the access root creates and disposes one per scope as an external
 * system and renders whichever is current.
 */
function routerStore() {
  let current: { key: string; router: WorkRouter } | null = null;
  const listeners = new Set<() => void>();
  return {
    get: () => current,
    set(next: { key: string; router: WorkRouter } | null) {
      current = next;
      for (const listener of listeners) listener();
    },
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  };
}

/** The pathname of an in-app path. */
const splitPath = (path: string) => path.split(/[?#]/, 1)[0] ?? "/";

const fullPath = (router: WorkRouter | null) => {
  if (router === null) return "/";
  const { pathname, search, hash } = router.state.location;
  return pathname + search + hash;
};

/**
 * Owns the access observer above the router, so a team switch (a new router under `/t/{teamId}`) keeps the account
 * and selection. Each router reports locations it cannot serve (Back or Forward into another team, a bare path in a
 * team) and host navigation, and the observer decides before any work mounts.
 */
export function AccessRoot() {
  const api = useApi();
  const platform = usePlatform();
  const client = useQueryClient();
  const [view, setView] = useState<Access>(CHECKING);
  const observer = useRef<AccessObserver | null>(null);
  const [store] = useState(routerStore);
  const router = useRef<WorkRouter | null>(null);

  useEffect(() => {
    const current = observeAccess(api, platform, (next, previous) => {
      if (previous.kind === "personal" && next.kind !== "personal") client.clear();
      setView(next);
    }, { location: () => fullPath(router.current) });
    observer.current = current;
    return () => {
      observer.current = null;
      current.close();
    };
  }, [api, client, platform]);

  const controls = useMemo<AccessControls>(() => ({
    check: (discard) => void observer.current?.check(discard),
    locate: (path) => observer.current?.locate(path) ?? null,
    switchTeam: (id) => observer.current?.switchTeam(id),
    chooseTeam: (id) => observer.current?.chooseTeam(id),
    confirmSwitch: () => observer.current?.confirmSwitch(),
    dismiss: () => observer.current?.dismiss(),
    retry: () => observer.current?.retry(),
    join: (id) => void observer.current?.join(id),
  }), []);

  const [held, setHeld] = useState<HeldGrant | null>(null);
  const holdActions = useMemo<Omit<GrantHold, "held">>(() => ({
    capture: (kind, token) => setHeld({ kind, token, joined: null, released: false }),
    markJoined: (joined) => setHeld((current) => current === null ? null : { ...current, joined }),
    release: () => setHeld((current) => current === null ? null : { ...current, token: "", released: true }),
    forget: () => setHeld((current) => current !== null && (current.released || current.joined !== null) ? null : current),
  }), []);
  const hold = useMemo<GrantHold>(() => ({ held, ...holdActions }), [held, holdActions]);

  const [onGrant, setOnGrant] = useState(() => grantKind(window.location.pathname) !== null);
  const scope = routerScope(view);
  const mounted = useSyncExternalStore(store.subscribe, store.get);

  useLayoutEffect(() => {
    const created = createWorkRouter(scope.team === null ? "" : teamBasename(scope.team));
    if (scope.entry !== null) void created.navigate(scope.entry, { replace: true });
    else if (takeHomeRequest()) void created.navigate("/");
    router.current = created;
    const unsubscribe = created.subscribe((state) => {
      setOnGrant(grantKind(state.location.pathname) !== null);
      const path = state.location.pathname + state.location.search + state.location.hash;
      const { teamId } = splitTeamPath(path);
      if (scope.team === null ? teamId === null : teamId === scope.team) return;
      const next = controls.locate(path);
      if (next !== null) void created.navigate(next, { replace: true });
    });
    store.set({ key: scope.key, router: created });
    return () => {
      unsubscribe();
      if (router.current === created) router.current = null;
      if (store.get()?.router === created) store.set(null);
      created.dispose();
    };
  }, [controls, store, scope.key, scope.team, scope.entry]);

  // Deep links and menu items from a native host open their page; a page of another team goes through the same check.
  const { host } = platform;
  useEffect(() => host?.onNavigate((link) => {
    // A browser that handed this link over waits to hear that the app opened.
    const { path, code } = splitOpenCode(link);
    if (code !== null) void api.confirmDesktopOpen(code).catch(() => {});
    requestHome(false);
    const current = router.current;
    if (current === null) return;
    if (splitTeamPath(path).teamId === null) {
      void current.navigate(path);
      return;
    }
    const next = controls.locate(path);
    if (next !== null) void current.navigate(next);
  }), [api, controls, host]);

  const access = useMemo(() => ({ view, controls }), [view, controls]);
  const routed = mounted !== null && mounted.key === scope.key;
  // A single-use link keeps its own page while the account is read.
  const booting = !routed || (isDeciding(view) && !onGrant);
  const opening = view.kind === "teams" && view.step.kind === "opening" ? view.step.path : view.kind === "signed_in" ? view.entry?.path : undefined;
  const prompt = view.kind === "signed_in" && view.team !== null && view.prompt !== null ? { held: view.prompt, active: view.team } : null;
  return (
    <AccessContext.Provider value={access}>
      <GrantHoldContext.Provider value={hold}>
        {/* One instance from the first check to the mounted work, so the steps between never show. */}
        {booting ? (
          <BootScreen {...(view.kind === "checking" || onGrant ? {} : { kind: "app" })} {...(opening === undefined ? {} : { path: splitPath(opening) })} />
        ) : null}
        {routed ? <RouterProvider router={mounted.router} /> : null}
        {prompt === null ? null : (
          // Over the mounted work (kept, in case the person stays): a router renders nothing outside its team anyway.
          <div role="dialog" aria-modal="true" aria-label="Team" className="fixed inset-0 z-[60] overflow-y-auto bg-bg">
            <TeamPromptScreen prompt={prompt.held} active={prompt.active} onConfirm={controls.confirmSwitch}
              onStay={() => {
                controls.dismiss();
                void router.current?.navigate("/", { replace: true });
              }} />
          </div>
        )}
      </GrantHoldContext.Provider>
    </AccessContext.Provider>
  );
}

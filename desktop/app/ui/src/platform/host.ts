import type { HostServers, HostServices, HostState, HostTeamExpect, HostTeams, HostWorkerControl } from "@stage/app/platform";
import { INITIAL_STATE, type DesktopNative, type NativeServers, type NativeTeams, type NativeWorker } from "./native.ts";

/** Server switching over the shell's server calls and its servers:changed event. */
export function desktopServers(native: NativeServers): HostServers {
  return {
    list: () => native.servers(),
    add: (input) => native.addServer(input),
    update: (id, input) => native.updateServer(id, input),
    remove: (id) => native.removeServer(id),
    switch: (id) => native.switchServer(id),
    test: (url) => native.testServer(url),
    subscribe: (listener) => native.onServers(listener),
  };
}

/** This machine as a worker over the shell's worker calls. */
export function desktopWorker(native: NativeWorker): HostWorkerControl {
  return {
    join: (link) => native.joinWorker(link),
    leave: ({ local }) => native.leaveWorker(local),
    restart: () => native.restartWorker(),
  };
}

const viewKey = (e: HostTeamExpect) => JSON.stringify([e.targetId, e.targetUrl, e.accountEpoch]);
const stateKey = (s: HostState) => viewKey({ targetId: s.target.id, targetUrl: s.target.url, accountEpoch: s.accountEpoch ?? 0 });

/**
 * Teams v1 selection over the shell's team calls. `view()` is the team view generation of the current target and
 * account: the newest of the shell's state and this page's own selection, 0 before any (personal, pre-Teams).
 */
export function desktopTeams(native: NativeTeams, current: () => HostState): HostTeams & { view(): number } {
  let selected = { key: "", generation: 0 };
  return {
    hint: async (expect) => {
      const team = await native.teamHint(expect);
      return team > 0 ? team : null;
    },
    async select(selection) {
      const generation = await native.selectTeam({ ...selection, team: selection.team ?? 0 });
      const key = viewKey(selection);
      if (key !== selected.key || generation > selected.generation) selected = { key, generation };
      return generation;
    },
    view() {
      const state = current();
      const shell = state.viewGeneration ?? 0;
      return selected.key === stateKey(state) ? Math.max(shell, selected.generation) : shell;
    },
  };
}

/**
 * The connection state store over the shell's state events, plus the two login startup settings, navigation and (when the shell
 * has them) server switching and the worker.
 */
export function desktopHost(
  native: DesktopNative,
  servers?: NativeServers,
  worker?: NativeWorker,
  teams?: NativeTeams,
): HostServices & { current(): HostState; view(): number } {
  let state = INITIAL_STATE;
  const listeners = new Set<(s: HostState) => void>();
  const set = (next: HostState) => {
    state = next;
    for (const l of listeners) l(next);
  };
  // Events first, then the snapshot, so no change is missed in between; a stale snapshot never wins.
  let seen = false;
  native.onState((s) => {
    seen = true;
    set(s);
  });
  void native.state().then((s) => {
    if (!seen) set(s);
  });

  const selection = teams === undefined ? undefined : desktopTeams(teams, () => state);
  return {
    current: () => state,
    view: () => selection?.view() ?? 0,
    connection: {
      current: () => state,
      subscribe(listener) {
        listeners.add(listener);
        return () => listeners.delete(listener);
      },
      retry: () => native.retry(),
      startServer: () => native.startServer(),
      restartServer: () => native.restartServer(),
      diagnostics: () => native.diagnostics(),
    },
    backgroundAtLogin: {
      get: () => native.backgroundAtLogin(),
      set: (enabled) => native.setBackgroundAtLogin(enabled),
    },
    openAppAtLogin: {
      get: () => native.appAtLogin(),
      set: (enabled) => native.setAppAtLogin(enabled),
    },
    ...(servers === undefined ? {} : { servers: desktopServers(servers) }),
    ...(worker === undefined ? {} : { worker: desktopWorker(worker) }),
    ...(selection === undefined ? {} : { teams: { hint: selection.hint, select: selection.select } }),
    onNavigate(listener) {
      const off = native.onNavigate(listener);
      void native.takeNavigation().then((path) => {
        if (path !== "") listener(path);
      });
      return off;
    },
  };
}

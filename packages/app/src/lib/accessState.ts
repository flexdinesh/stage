import { ApiError, type Api } from "../api/client.ts";
import type { AccessStatus, Account, TeamMembership } from "../api/types.ts";
import type { Platform } from "../platform/index.ts";
import { createSharedSession } from "./sharedSession.ts";
import { parseHint, parseMembership, parseMemberships, resolveEntry, sameMemberships, splitTeamPath, teamHintKey } from "./teamScope.ts";

type Session = ReturnType<typeof createSharedSession>;

/** Teams v1 facts of the signed-in account. Instance authority is separate: it grants no team. */
export interface Teams {
  instanceAdmin: boolean;
  memberships: TeamMembership[];
}

/** Why a Teams account has no mounted work. */
export type TeamStep =
  | { kind: "choose"; path: string; unnamed: boolean }
  | { kind: "forbidden"; path: string }
  | { kind: "lost"; team: TeamMembership }
  | { kind: "none" }
  | { kind: "opening"; team: TeamMembership }
  | { kind: "failed"; team: TeamMembership; path: string; error: unknown };

/** A location that would leave this tab's team, held before any of it is fetched. */
export type TeamPrompt = { kind: "confirm"; team: TeamMembership; path: string } | { kind: "forbidden"; path: string };

export type Access =
  | { kind: "checking" | "personal" | "setup_pending" | "signed_out" }
  | { kind: "error"; error: unknown }
  | {
    kind: "signed_in";
    account: Account;
    session: Session;
    generation: number;
    /** Null on servers without Teams v1 (and in production until cutover). */
    teams: Teams | null;
    /** The verified team this view's session is bound to; null without Teams. */
    team: TeamMembership | null;
    /** Where the new team's router opens, and whether the person switched (announce and focus). */
    entry: { path: string; switched: boolean } | null;
    prompt: TeamPrompt | null;
  }
  /** No team mounted. The account-only session reaches account and instance routes only. */
  | { kind: "teams"; account: Account; teams: Teams; step: TeamStep; session: Session };

export const CHECKING: Access = { kind: "checking" };
const RECHECK_MS = 30_000;

async function readAccessStatus(api: Api): Promise<AccessStatus> {
  try {
    return await api.accessStatus();
  } catch (error) {
    // An older compatible personal server can still be selected by a native host.
    if (!(error instanceof ApiError) || error.status !== 404) throw error;
    const health = await api.health();
    if (health.service !== "stage" || health.status !== "ok" || health.sharedAccess === true ||
        typeof health.instanceId !== "string" || health.instanceId === "") throw error;
    return { mode: "personal", installationId: health.instanceId };
  }
}

const accountOf = (view: Access): Account | null => view.kind === "signed_in" || view.kind === "teams" ? view.account : null;
const sessionOf = (view: Access): Session | null => view.kind === "signed_in" || view.kind === "teams" ? view.session : null;
const forbidden = (error: unknown) => error instanceof ApiError && error.status === 403;

interface ObserveOptions {
  /** The current full location (basename included); Teams resolve it once per sign-in. */
  location?: () => string;
}

/** Observe the installation, the human account and (Teams v1) this client's team, outside the protected query client. */
export function observeAccess(api: Api, platform: Platform, render: (view: Access, previous: Access) => void, options: ObserveOptions = {}) {
  const location = options.location ?? (() => "/");
  let view: Access = CHECKING;
  let installationId = "";
  let stopped = false;
  let suspended = false;
  let pending = false;
  let verifying = false;
  let generation = 0;
  let revision = 0;
  let hinted: { installationId: string; accountId: number } | null = null;

  const show = (next: Access) => {
    const previous = view;
    const before = sessionOf(previous);
    if (before !== null && before !== sessionOf(next)) {
      // A team change keeps the identity: only this view's work goes. An identity change also clears host-wide state.
      if (accountOf(next)?.id === accountOf(previous)?.id) before.retire();
      else before.close();
    }
    if (next.kind === "signed_out" && hinted !== null) {
      platform.storage.set(teamHintKey(hinted.installationId, hinted.accountId), null);
      hinted = null;
    }
    view = next;
    render(next, previous);
  };

  const hintKey = (account: Account) => teamHintKey(installationId, account.id);

  /** A team-less view keeps one account-only session per account across its steps. */
  const teamless = (account: Account, teams: Teams, step: TeamStep): Access => {
    if (view.kind === "teams" && view.account.id === account.id) return { kind: "teams", account, teams, step, session: view.session };
    const session: Session = createSharedSession(platform, () => {
      if (view.kind === "teams" && view.session === session) void check(true);
    }, () => void check(), "account");
    return { kind: "teams", account, teams, step, session };
  };

  /** Verifies a team and mounts a session bound to it. Every later selection or identity check makes this one stale. */
  async function select(account: Account, teams: Teams, team: TeamMembership, path: string, switched: boolean) {
    const ticket = ++revision;
    const current = () => !stopped && ticket === revision;
    pending = true;
    show(teamless(account, teams, { kind: "opening", team }));
    try {
      const checked = parseMembership(await api.team(team.id));
      if (!current()) return;
      if (checked === null || checked.id !== team.id) throw new Error("Stage could not verify this team.");
      platform.storage.set(hintKey(account), String(checked.id));
      hinted = { installationId, accountId: account.id };
      const memberships = teams.memberships.map((t) => t.id === checked.id ? checked : t);
      const session: Session = createSharedSession(platform, () => {
        if (view.kind === "signed_in" && view.session === session) void check(true);
      }, () => void check(), { id: checked.id, onDenied: () => void verifyActive(session) });
      show({
        kind: "signed_in", account, session, generation: ++generation, teams: { ...teams, memberships }, team: checked,
        entry: { path, switched }, prompt: null,
      });
    } catch (error) {
      if (!current()) return;
      if (error instanceof ApiError && error.code === "authentication_required") show({ kind: "signed_out" });
      else if (forbidden(error)) await lose(account, teams, team, ticket);
      else show(teamless(account, teams, { kind: "failed", team, path, error }));
    } finally {
      if (current()) pending = false;
    }
  }

  /** Membership ended (or a saved selection went stale): close the work now, then refresh the choices. */
  async function lose(account: Account, teams: Teams, team: TeamMembership, ticket = ++revision) {
    const current = () => !stopped && ticket === revision;
    const remaining = { ...teams, memberships: teams.memberships.filter((t) => t.id !== team.id) };
    if (parseHint(platform.storage.get(hintKey(account))) === team.id) platform.storage.set(hintKey(account), null);
    show(teamless(account, remaining, { kind: "lost", team }));
    try {
      const memberships = parseMemberships(await api.teams());
      if (!current() || memberships === null) return;
      show(teamless(account, { ...teams, memberships: memberships.filter((t) => t.id !== team.id) }, { kind: "lost", team }));
    } catch {
      // The rest of the choices refresh on the next check.
    }
  }

  /** A scoped request was refused: recheck this team. A route that is not yet team-scoped also refuses, so only a failed check ends access. */
  async function verifyActive(session: Session) {
    if (verifying || view.kind !== "signed_in" || view.session !== session || view.team === null || view.teams === null) return;
    const { account, teams, team } = view;
    verifying = true;
    try {
      await api.team(team.id);
    } catch (error) {
      if (view.kind === "signed_in" && view.session === session && forbidden(error)) await lose(account, teams, team);
    } finally {
      verifying = false;
    }
  }

  /** Resolve a Teams sign-in (or a location in a team-less view) without an active team. */
  function enter(account: Account, teams: Teams, path: string) {
    const key = hintKey(account);
    const hint = parseHint(platform.storage.get(key));
    if (hint !== null && !teams.memberships.some((t) => t.id === hint)) platform.storage.set(key, null);
    const entry = resolveEntry({ path, teams: teams.memberships, active: null, hint });
    switch (entry.kind) {
      case "open":
        void select(account, teams, entry.team, entry.path, false);
        return;
      case "choose":
        show(teamless(account, teams, { kind: "choose", path: entry.path, unnamed: entry.unnamed }));
        return;
      case "forbidden":
        show(teamless(account, teams, { kind: "forbidden", path: entry.path }));
        return;
      default:
        show(teamless(account, teams, { kind: "none" }));
    }
  }

  async function check(discard = false) {
    if (stopped || suspended || (!discard && pending)) return;
    if (discard) show(CHECKING);
    const ticket = ++revision;
    const current = () => !stopped && ticket === revision;
    pending = true;
    try {
      const access = await readAccessStatus(api);
      if (!current()) return;
      if (access.mode === "personal" || access.mode === "setup_pending") {
        if (view.kind !== access.mode) show({ kind: access.mode });
        return;
      }
      if (access.mode !== "claimed") {
        show({ kind: "error", error: new Error("Stage returned an unknown access mode.") });
        return;
      }
      const account = await api.account();
      if (!current()) return;
      if (account.status !== "active" || typeof account.email !== "string" || !["admin", "member"].includes(account.role)) {
        show({ kind: "error", error: new Error("Stage could not verify this account.") });
        return;
      }
      // Only a Teams v1 server reports instance authority; everything else keeps the pre-Teams flow and reads no team.
      const teamsMode = typeof account.instanceAdmin === "boolean";
      const known = accountOf(view);
      const sameIdentity = known !== null && access.installationId === installationId && known.id === account.id &&
        known.role === account.role && (view.kind === "teams" || (view.kind === "signed_in" && view.teams !== null)) === teamsMode;
      if (!teamsMode) {
        if (sameIdentity && view.kind === "signed_in") {
          if (view.account.displayName !== account.displayName || view.account.email !== account.email) show({ ...view, account });
          return;
        }
        installationId = access.installationId;
        const session: Session = createSharedSession(platform, () => {
          if (view.kind === "signed_in" && view.session === session) void check(true);
        }, () => void check());
        show({ kind: "signed_in", account, session, generation: ++generation, teams: null, team: null, entry: null, prompt: null });
        return;
      }
      const memberships = parseMemberships(await api.teams());
      if (!current()) return;
      if (memberships === null) {
        show({ kind: "error", error: new Error("Stage returned an unknown team list.") });
        return;
      }
      const teams: Teams = { instanceAdmin: account.instanceAdmin === true, memberships };
      if (sameIdentity && view.kind === "signed_in" && view.team !== null) {
        const active = view.team;
        const team = memberships.find((t) => t.id === active.id);
        if (team === undefined) {
          pending = false;
          await lose(account, teams, active);
          return;
        }
        if (view.account.displayName !== account.displayName || view.account.email !== account.email ||
            view.teams?.instanceAdmin !== teams.instanceAdmin || !sameMemberships(view.teams.memberships, memberships)) {
          show({ ...view, account, teams, team });
        }
        return;
      }
      if (sameIdentity && view.kind === "teams") {
        if (view.step.kind === "opening") return;
        if (view.step.kind === "none" && memberships.length > 0) {
          pending = false;
          enter(account, teams, location());
          return;
        }
        const lostTeam = view.step.kind === "lost" ? view.step.team.id : null;
        const kept = { ...teams, memberships: memberships.filter((t) => t.id !== lostTeam) };
        if (!sameMemberships(view.teams.memberships, kept.memberships) || view.teams.instanceAdmin !== kept.instanceAdmin ||
            view.account.displayName !== account.displayName) {
          show({ ...view, account, teams: kept });
        }
        return;
      }
      installationId = access.installationId;
      hinted = { installationId, accountId: account.id };
      pending = false;
      enter(account, teams, location());
    } catch (error) {
      if (!current()) return;
      if (error instanceof ApiError && error.code === "authentication_required") {
        if (view.kind !== "signed_out") show({ kind: "signed_out" });
      } else if (view.kind !== "signed_in" && view.kind !== "teams") {
        show({ kind: "error", error });
      }
    } finally {
      if (current()) pending = false;
    }
  }

  const teamsView = () => view.kind === "signed_in" && view.teams !== null ? view : null;

  const unsubscribe = platform.sessionLifecycle?.subscribe((event) => {
    if (view.kind === "personal" && event !== "resume") return;
    if (event === "suspend") {
      suspended = true;
      revision++;
      pending = false;
      show(CHECKING);
      return;
    }
    if (event === "resume") suspended = false;
    void check(event === "changed");
  });
  const timer = setInterval(() => {
    if (view.kind !== "personal") void check();
  }, RECHECK_MS);
  void check();
  return {
    check,
    /**
     * A location reached inside this tab (Back, Forward, a host deep link) that the mounted router cannot serve.
     * Returns a path to open in the current router instead, or null when a prompt or another view takes over.
     */
    locate(path: string): string | null {
      const active = teamsView();
      if (active !== null && active.team !== null) {
        const entry = resolveEntry({ path, teams: active.teams?.memberships ?? [], active: active.team, hint: null });
        if (entry.kind === "stay") return entry.path;
        if (entry.kind === "confirm") show({ ...active, prompt: { kind: "confirm", team: entry.team, path: entry.path } });
        else show({ ...active, prompt: { kind: "forbidden", path: entry.kind === "forbidden" ? entry.path : "/" } });
        return null;
      }
      if (view.kind === "teams" && view.step.kind !== "opening") {
        enter(view.account, view.teams, path);
        return null;
      }
      // Without Teams a team path is just its inner path. Before the account is known nothing is decided yet.
      if (view.kind === "personal" || view.kind === "signed_in") return splitTeamPath(path).rest;
      return null;
    },
    /** Switch this tab to another of the account's teams (the switcher). */
    switchTeam(id: number) {
      const active = teamsView();
      const team = active?.teams?.memberships.find((t) => t.id === id);
      if (active === null || team === undefined || active.teams === null) return;
      if (active.team?.id === id) return;
      void select(active.account, active.teams, team, "/", true);
    },
    /** Pick a team from a team-less view: opens the held path (or the Dashboard). */
    chooseTeam(id: number) {
      if (view.kind === "signed_in" && view.teams !== null && view.team?.id === id) {
        show({ ...view, prompt: null });
        return;
      }
      const teams = view.kind === "teams" || view.kind === "signed_in" ? view.teams : null;
      const account = accountOf(view);
      const team = teams?.memberships.find((t) => t.id === id);
      if (teams === null || account === null || team === undefined) return;
      const path = view.kind === "teams" && view.step.kind === "choose" ? view.step.path : "/";
      void select(account, teams, team, path, view.kind === "signed_in");
    },
    /** Accept the held confirmation: enter its team and open its path. */
    confirmSwitch() {
      const active = teamsView();
      if (active === null || active.teams === null || active.prompt?.kind !== "confirm") return;
      void select(active.account, active.teams, active.prompt.team, active.prompt.path, true);
    },
    /** Decline the held prompt: stay in this tab's team (the caller replaces the location with its Dashboard). */
    dismiss() {
      const active = teamsView();
      if (active !== null && active.prompt !== null) show({ ...active, prompt: null });
    },
    retry() {
      if (view.kind === "teams" && view.step.kind === "failed") void select(view.account, view.teams, view.step.team, view.step.path, false);
    },
    /**
     * Enter a team this account just joined (an accepted invitation): refresh the memberships first, then verify and
     * open its Dashboard. Null picks the only membership (a new account's first team). A later check or selection makes
     * this one stale; a team that is not listed falls back to the usual entry.
     */
    async join(id: number | null) {
      const account = accountOf(view);
      const known = view.kind === "teams" || view.kind === "signed_in" ? view.teams : null;
      if (account === null || known === null || stopped) return;
      const ticket = ++revision;
      const current = () => !stopped && ticket === revision;
      pending = true;
      try {
        const memberships = parseMemberships(await api.teams());
        if (!current()) return;
        if (memberships === null) throw new Error("Stage returned an unknown team list.");
        const teams: Teams = { ...known, memberships };
        const [only] = memberships;
        const team = id === null ? memberships.length === 1 ? only : undefined : memberships.find((t) => t.id === id);
        pending = false;
        if (team === undefined) enter(account, teams, "/");
        else void select(account, teams, team, "/", true);
      } catch (error) {
        if (!current()) return;
        pending = false;
        if (error instanceof ApiError && error.code === "authentication_required") show({ kind: "signed_out" });
        else void check(true);
      }
    },
    close() {
      stopped = true;
      unsubscribe?.();
      clearInterval(timer);
      sessionOf(view)?.close();
    },
  };
}

export type AccessObserver = ReturnType<typeof observeAccess>;

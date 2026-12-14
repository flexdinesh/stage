import { createContext, useContext } from "react";
import type { Account, GrantKind, TeamMembership, TeamRole } from "../../api/types.ts";
import type { Access } from "../../lib/accessState.ts";
import { adminScope, type AdminScope } from "../../lib/adminAccess.ts";

interface SharedAccount {
  account: Account;
  refresh: () => void;
  /** The server changed or revoked the browser session. */
  sessionChanged: () => void;
  /** Teams v1 instance authority (null without Teams). It grants no team access. */
  instanceAdmin: boolean | null;
}

export const SharedAccountContext = createContext<SharedAccount | null>(null);
export const useSharedAccount = () => useContext(SharedAccountContext);
export const useIsAdmin = () => useSharedAccount()?.account.role === "admin";

/** The verified team this view works in (Teams v1 only; null for personal and pre-Teams servers). */
export interface ActiveTeam {
  team: TeamMembership;
  /** Every active membership of the account, the current one included. */
  teams: readonly TeamMembership[];
  /** Changes with every entered team, so per-team state can key on it. */
  generation: number;
  /** The person switched into this team: announce it and focus the page heading once. */
  switched: boolean;
  /** Switch this tab (only) to another membership: retires this view first. */
  switchTeam: (id: number) => void;
}

export const ActiveTeamContext = createContext<ActiveTeam | null>(null);
/** The reusable active-team boundary: screens that scope by team read it; null means no team UI. */
export const useActiveTeam = () => useContext(ActiveTeamContext);

/** What this view may administer: hides controls and guards direct routes (the server decides every request). */
export function useAdminScope(): AdminScope {
  const shared = useSharedAccount();
  const active = useActiveTeam();
  return adminScope({ role: shared?.account.role ?? null, instanceAdmin: shared?.instanceAdmin ?? null, team: active?.team ?? null });
}

/** Account and administration pages render without team work while no team is selected. */
export const AccountOnlyContext = createContext(false);
export const useAccountOnly = () => useContext(AccountOnlyContext);

/** Access state and actions, owned above the router so team changes survive router swaps. */
export interface AccessControls {
  check: (discard?: boolean) => void;
  locate: (path: string) => string | null;
  switchTeam: (id: number) => void;
  chooseTeam: (id: number) => void;
  confirmSwitch: () => void;
  dismiss: () => void;
  retry: () => void;
  /** Enter a team just joined (null: the only membership), after refreshing the memberships. */
  join: (id: number | null) => void;
}

export const AccessContext = createContext<{ view: Access; controls: AccessControls } | null>(null);

export function useAccess() {
  const access = useContext(AccessContext);
  if (access === null) throw new Error("AccessRoot missing: render the router through StageApp");
  return access;
}

/**
 * A single-use link's secret, held above every router so it survives inline sign-in, the identity recheck and the
 * router swap into a team. `joined` is the membership an accepted invitation created (its team is null for a new
 * account: its only membership). A released hold keeps no secret and only marks the screen as leaving.
 */
export interface HeldGrant {
  kind: GrantKind;
  token: string;
  joined: { teamId: number | null; teamName: string; role: TeamRole } | null;
  released: boolean;
}

export interface GrantHold {
  held: HeldGrant | null;
  /** A link's fragment was read: replaces any earlier held link. */
  capture: (kind: GrantKind, token: string) => void;
  markJoined: (joined: NonNullable<HeldGrant["joined"]>) => void;
  /** Forget the secret now (completed, dismissed or abandoned); the screen stays blank while it navigates away. */
  release: () => void;
  /** The gate left the link's route: drop a released or spent hold. */
  forget: () => void;
}

const noop = () => {};
export const GrantHoldContext = createContext<GrantHold>({ held: null, capture: noop, markJoined: noop, release: noop, forget: noop });
export const useGrantHold = () => useContext(GrantHoldContext);

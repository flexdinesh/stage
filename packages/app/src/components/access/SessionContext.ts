import { createContext, useContext } from "react";
import type { Account, TeamMembership } from "../../api/types.ts";
import type { Access } from "../../lib/accessState.ts";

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
}

export const AccessContext = createContext<{ view: Access; controls: AccessControls } | null>(null);

export function useAccess() {
  const access = useContext(AccessContext);
  if (access === null) throw new Error("AccessRoot missing: render the router through StageApp");
  return access;
}

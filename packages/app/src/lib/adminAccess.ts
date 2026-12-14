// Who may open which administration area, and what a membership change outcome means (docs/adr/0033-teams-v1.md).
// Pure: no React, no platform. The server decides every request; these only hide controls and guard direct routes
// before anything is fetched.
import { ApiError } from "../api/client.ts";
import type { AccountRole, TeamMembership } from "../api/types.ts";

/** What the signed-in account may administer in this view. Personal mode has no account and administers nothing here. */
export interface AdminScope {
  /** Pre-Teams Stage admin: People and Invitations under Admin. */
  legacyAdmin: boolean;
  /** Teams v1 Instance Admin: teams, accounts and instance invitations. It grants no team access. */
  instanceAdmin: boolean;
  /** Team Admin of this tab's active team: its people and invitations. */
  teamAdmin: boolean;
}

export const NO_ADMIN: AdminScope = { legacyAdmin: false, instanceAdmin: false, teamAdmin: false };

/**
 * `role` is the account's instance role (null in personal mode); `instanceAdmin` is null on servers without Teams v1;
 * `team` is the verified active team (null without one).
 */
export function adminScope({ role, instanceAdmin, team }: {
  role: AccountRole | null;
  instanceAdmin: boolean | null;
  team: TeamMembership | null;
}): AdminScope {
  if (role === null) return NO_ADMIN;
  if (instanceAdmin === null) return { legacyAdmin: role === "admin", instanceAdmin: false, teamAdmin: false };
  return { legacyAdmin: false, instanceAdmin, teamAdmin: team?.role === "admin" };
}

export type AdminLink = "team" | "instance" | "admin";

/** Settings menu and More links, in order: the active team's administration, then instance administration. */
export function adminLinks(scope: AdminScope): AdminLink[] {
  if (scope.legacyAdmin) return ["admin"];
  const links: AdminLink[] = [];
  if (scope.teamAdmin) links.push("team");
  if (scope.instanceAdmin) links.push("instance");
  return links;
}

/**
 * Administration areas: the active team's (`team`), Teams v1 team creation (`teams`), and accounts and instance
 * invitations (`accounts`), which pre-Teams admins also reach.
 */
export type AdminArea = "team" | "teams" | "accounts";

export function canOpen(scope: AdminScope, area: AdminArea): boolean {
  switch (area) {
    case "team": return scope.teamAdmin;
    case "teams": return scope.instanceAdmin;
    default: return scope.instanceAdmin || scope.legacyAdmin;
  }
}

/** Where `/admin` opens. */
export function adminHome(scope: AdminScope): string {
  return scope.instanceAdmin ? "/admin/teams" : "/admin/people";
}

/**
 * A refused membership change. `last_admin`: the team needs another active Team Admin first (refresh the rows: the
 * server decided on newer facts). `forbidden`: this account no longer administers the team (recheck access).
 * `missing`: the membership or invitation changed meanwhile (refresh the rows).
 */
export function changeFailure(error: unknown): "last_admin" | "forbidden" | "missing" | null {
  if (!(error instanceof ApiError)) return null;
  if (error.status === 409 && error.code === "last_team_admin") return "last_admin";
  if (error.status === 403 && error.code === "team_forbidden") return "forbidden";
  if (error.status === 404) return "missing";
  return null;
}

export function lastAdminText(teamName: string): string {
  return `${teamName} needs at least one Team Admin. Make another member a Team Admin first, then try again.`;
}

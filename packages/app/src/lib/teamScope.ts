// Teams v1 client selection (docs/adr/0033-teams-v1.md, docs/api/access.md#team-selection). Pure: no React, no platform.
import type { TeamMembership, TeamRole } from "../api/types.ts";

/** Work routes of a selected team live under `/t/{teamId}`; personal and pre-Teams servers keep bare paths. */
const TEAM_PATH = /^\/t\/([1-9][0-9]{0,15})(?=\/|$|\?|#)/;

export function teamBasename(teamId: number): string {
  return `/t/${teamId}`;
}

/** A path's team and the path inside it. A malformed prefix (`/t/x`, `/t/0`) is not a team path. */
export function splitTeamPath(path: string): { teamId: number | null; rest: string } {
  const match = TEAM_PATH.exec(path);
  if (match === null) return { teamId: null, rest: path };
  const rest = path.slice(match[0].length);
  return { teamId: Number(match[1]), rest: rest.startsWith("/") ? rest : `/${rest}` };
}

/** Copyable app links carry the team; API and MCP endpoints do not. */
export function teamLink(teamId: number, path: string): string {
  if (!path.startsWith("/") || /^\/(api|mcp|auth)(?:\/|$|\?)/.test(path) || splitTeamPath(path).teamId !== null) return path;
  return teamBasename(teamId) + path;
}

const ROLES: readonly TeamRole[] = ["admin", "member"];

/** One `{id, name, role}` membership from the teams list; null when the server sent anything else. */
export function parseMembership(value: unknown): TeamMembership | null {
  if (typeof value !== "object" || value === null) return null;
  if (!("id" in value) || !("name" in value) || !("role" in value)) return null;
  const { id, name, role } = value;
  if (typeof id !== "number" || !Number.isSafeInteger(id) || id <= 0 || typeof name !== "string") return null;
  const known = ROLES.find((r) => r === role);
  return known === undefined ? null : { id, name, role: known };
}

export function parseMemberships(value: unknown): TeamMembership[] | null {
  if (!Array.isArray(value)) return null;
  const teams: TeamMembership[] = [];
  for (const item of value) {
    const team = parseMembership(item);
    if (team === null) return null;
    teams.push(team);
  }
  return teams;
}

/** The per-device startup hint: the team this account last entered on this installation. */
export function teamHintKey(installationId: string, accountId: number): string {
  return `stage-team:${installationId}:${accountId}`;
}

export function parseHint(value: string | null): number | null {
  if (value === null || !/^[1-9][0-9]{0,15}$/.test(value)) return null;
  return Number(value);
}

/** What a location asks of the team selection. */
export type TeamEntry =
  /** Verify and enter this team, then open the path inside it. */
  | { kind: "open"; team: TeamMembership; path: string }
  /** Already in that team: open the path. */
  | { kind: "stay"; path: string }
  /** Another team this account belongs to, reached from inside this tab's active team: ask first. */
  | { kind: "confirm"; team: TeamMembership; path: string }
  /** A team this account is not a member of (or that does not exist): nothing of it is fetched. */
  | { kind: "forbidden"; path: string }
  /** Several teams and nothing names one: the person picks, then the path opens there. */
  | { kind: "choose"; path: string; unnamed: boolean }
  | { kind: "none" };

export interface EntryInput {
  /** The full location (pathname, search and hash), basename included. */
  path: string;
  teams: readonly TeamMembership[];
  /** This tab's active team, if any. */
  active: TeamMembership | null;
  /** The saved startup hint; it never overrides a path's team. */
  hint: number | null;
}

/** Decides a location against the account's memberships. The caller verifies every `open` before mounting work. */
export function resolveEntry({ path, teams, active, hint }: EntryInput): TeamEntry {
  const { teamId, rest } = splitTeamPath(path);
  if (teams.length === 0) return { kind: "none" };
  if (teamId !== null) {
    const team = teams.find((t) => t.id === teamId);
    if (team === undefined) return { kind: "forbidden", path: rest };
    if (active === null) return { kind: "open", team, path: rest };
    return active.id === team.id ? { kind: "stay", path: rest } : { kind: "confirm", team, path: rest };
  }
  if (active !== null) return { kind: "stay", path: rest };
  const [only] = teams;
  if (teams.length === 1 && only !== undefined) return { kind: "open", team: only, path: rest };
  const hinted = teams.find((t) => t.id === hint);
  if (hinted !== undefined) return { kind: "open", team: hinted, path: rest };
  return { kind: "choose", path: rest, unnamed: rest !== "/" && rest !== "" };
}

export function sameMemberships(a: readonly TeamMembership[], b: readonly TeamMembership[]): boolean {
  return a.length === b.length && a.every((t, i) => t.id === b[i]?.id && t.name === b[i]?.name && t.role === b[i]?.role);
}

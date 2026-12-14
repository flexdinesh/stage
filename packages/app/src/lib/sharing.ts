// Teams v1 machine and connection sharing (docs/api.md "Machine and connection sharing", #906). Pure: no React, no
// platform. Personal and legacy servers send no `access`: every helper then answers as before sharing existed.
import type {
  AccessLoss, ConnectionAccess, Grant, GrantRecipient, GrantSubject, HarnessConnection, Machine, MachineAccess, MinimalConnection,
  MinimalMachine, ResourceSharing,
} from "../api/types.ts";

/** A machine as the UI reads it: a minimal (connection grants only) machine gets the fields the server omits, empty. */
export function fullMachine(m: Machine | MinimalMachine): Machine {
  if ("createdAt" in m) return m;
  return {
    lastSeenAt: null, version: null, os: null, cli: "", cliInferred: false, createdBy: 0, createdAt: "", build: null, update: null, ...m,
  };
}

/** A connection as the UI reads it: a minimal (use only) connection gets no settings and no counts. */
export function fullConnection(c: HarnessConnection | MinimalConnection): HarnessConnection {
  if ("tasks" in c) return c;
  return { autoComplete: false, forgottenAt: null, tasks: 0, bindings: 0, newTaskConfig: null, ...c };
}

/** Reached only through grants on some of its connections: its rows, nothing else (no setup, inventory or owner actions). */
export const connectionOnly = (m: Pick<Machine, "access">): boolean => m.access !== undefined && !m.access.use;

/** Owner operations (rename, remove, update, disconnect, retire): everyone before Teams, else the owner in person. */
export const ownsMachine = (m: Pick<Machine, "access">): boolean => m.access === undefined || m.access.share;

/** Harness setup reads, Add connection and configuration: everyone before Teams, else the owner or a machine grant. */
export const configuresMachine = (m: Pick<Machine, "access">): boolean => m.access === undefined || m.access.addConnections;

/** Owner operations on a connection (forget or retire): everyone before Teams, else its registration's owner. */
export const ownsConnection = (c: Pick<HarnessConnection, "access">): boolean => c.access === undefined || c.access.sources.includes("owner");

/** A connection's settings and setup. */
export const configuresConnection = (c: Pick<HarnessConnection, "access">): boolean => c.access === undefined || c.access.configure;

/** The Share button: Teams v1 servers only, for the registration's owner in person. */
export const sharesMachine = (m: Pick<Machine, "access">): boolean => m.access?.share === true;

const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"}`;

const anyShared = (s: ResourceSharing | undefined): boolean => s !== undefined && (s.team || s.members > 0);

/** "team", "2 members", "team, 2 members". */
function sharedWith(s: ResourceSharing): string {
  return [s.team ? "team" : null, s.members > 0 ? plural(s.members, "member") : null].filter((p) => p !== null).join(", ");
}

const ownerName = (a: MachineAccess | ConnectionAccess): string => a.owner?.displayName || "another member";

/**
 * The machine header's neutral metadata: owner and how the viewer has access. Null before Teams.
 * "owner you · private", "owner you · shared with team, 2 members", "owner Dana · shared with you",
 * "owner Dana · 1 connection shared with you".
 */
export function machineAccessLine(m: Pick<Machine, "access" | "connections">): string | null {
  const a = m.access;
  if (a === undefined) return null;
  if (a.share) return `owner you · ${anyShared(a.shared) && a.shared !== undefined ? `shared with ${sharedWith(a.shared)}` : "private"}`;
  const owner = `owner ${ownerName(a)}`;
  if (!a.use) return `${owner} · ${plural(m.connections.length, "connection")} shared with you`;
  const member = a.sources.includes("machine_member");
  const team = a.sources.includes("machine_team");
  return `${owner} · shared with ${member && team ? "you and team" : member ? "you" : "team"}`;
}

/**
 * A connection row's neutral metadata. The owner reads its sharing, its machine's included; a grantee reads where its
 * access comes from, overlaps included. Null before Teams. Without the connection's own record (GET /connections lists
 * an active connection only while it runs), a grantee's line follows from its machine access; the owner's is left
 * out rather than guessing whether the connection has grants of its own.
 */
export function connectionAccessLine(c: Pick<HarnessConnection, "access"> | undefined, machine: Pick<Machine, "access"> | undefined): string | null {
  const a = c?.access;
  if (a === undefined) {
    const m = machine?.access;
    if (m === undefined || m.share) return null;
    return `owner ${ownerName(m)} · ${m.use ? "via machine" : "this connection only"}`;
  }
  if (a.sources.includes("owner")) {
    const viaMachine = anyShared(machine?.access?.shared);
    const own = anyShared(a.shared) && a.shared !== undefined ? a.shared : null;
    const text = viaMachine && own !== null ? `shared via machine, + ${sharedWith(own)}`
      : viaMachine ? "shared via machine"
      : own !== null ? `shared with ${sharedWith(own)}`
      : "private";
    return `owner you · ${text}`;
  }
  const viaMachine = a.sources.some((s) => s === "machine_team" || s === "machine_member");
  const direct = a.sources.some((s) => s === "connection_team" || s === "connection_member");
  return `owner ${ownerName(a)} · ${viaMachine && direct ? "via machine + this connection" : viaMachine ? "via machine" : "this connection only"}`;
}

/** Who a subject names, as the drawer lists them. */
export const subjectName = (s: GrantSubject): string => (s.kind === "team" ? "Entire team" : s.displayName || `Member #${s.userId}`);

export interface AccessRow {
  key: string;
  who: string;
  /** owner, a grant on this resource, or one inherited from the connection's machine. */
  via: "owner" | "direct" | "machine";
  /** Present for grants: what Remove access revokes (direct rows only). */
  grant: Grant | null;
  /** The migrated team-wide grant. */
  legacy: boolean;
  /** Another grant also covers this subject: removing this row leaves that access. */
  overlap: string | null;
}

const byWho = (a: Grant, b: Grant) =>
  a.subject.kind === b.subject.kind ? subjectName(a.subject).localeCompare(subjectName(b.subject)) : a.subject.kind === "team" ? -1 : 1;

const sameMember = (a: GrantSubject, b: GrantSubject) => a.kind === "member" && b.kind === "member" && a.userId === b.userId;

/** Another grant that also covers g's subject: `same` on the same resource, `other` on the other one (`where` names it). */
function overlapNote(g: Grant, same: readonly Grant[], other: readonly Grant[], where: string | null): string | null {
  const otherTeam = other.some((o) => o.subject.kind === "team");
  if (g.subject.kind === "team") return where !== null && otherTeam ? `also granted on ${where}` : null;
  if (where !== null && otherTeam) return `also covered by Entire team on ${where}`;
  if (where !== null && other.some((o) => sameMember(o.subject, g.subject))) return `also granted on ${where}`;
  if (same.some((o) => o.subject.kind === "team")) return "also covered by Entire team";
  return null;
}

const grantRow = (g: Grant, via: "direct" | "machine", same: readonly Grant[], other: readonly Grant[], where: string | null): AccessRow => ({
  key: `${via}:${g.id}`, who: subjectName(g.subject), via, grant: g, legacy: g.origin === "legacy", overlap: overlapNote(g, same, other, where),
});

/**
 * Everyone with access, sources together: you (owner), this resource's grants (removable), then for a connection the
 * grants it inherits from its machine. A subject covered twice carries an overlap note on each row.
 */
export function accessRows(resource: "machine" | "connection", own: readonly Grant[], machine: readonly Grant[] = []): AccessRow[] {
  const inherited = resource === "connection" ? machine : [];
  return [
    { key: "owner", who: "You", via: "owner", grant: null, legacy: false, overlap: null },
    ...own.toSorted(byWho).map((g) => grantRow(g, "direct", own, inherited, resource === "connection" ? "the machine" : null)),
    ...inherited.toSorted(byWho).map((g) => grantRow(g, "machine", inherited, own, "this connection")),
  ];
}

/** Members the owner can still grant this resource to: those without a direct member grant on it. */
export function recipientOptions(recipients: readonly GrantRecipient[], own: readonly Grant[]): GrantRecipient[] {
  const granted = new Set(own.flatMap((g) => (g.subject.kind === "member" ? [g.subject.userId] : [])));
  return recipients.filter((r) => !granted.has(r.userId)).toSorted((a, b) => a.displayName.localeCompare(b.displayName));
}

export const hasTeamGrant = (grants: readonly Grant[]): boolean => grants.some((g) => g.subject.kind === "team");

/** What a share permits, said before Share. */
export function shareExplanation(resource: "machine" | "connection", who: string, destination: string, team: string | null): string {
  const inTeam = team === null ? "" : ` in ${team}`;
  return resource === "machine"
    ? `${who} can use every current and future connection on ${destination}${inTeam}, and add connections to it. Only you can share it or change its owner settings.`
    : `${who} can start work on ${destination} only: not its machine, its other connections or its settings.`;
}

/**
 * The confirmation for Remove access, naming any access that remains. `own` are the resource's grants (the removed one
 * included), `machine` its machine's (connections only).
 */
export function removalPrompt(resource: "machine" | "connection", grant: Grant, own: readonly Grant[], machine: readonly Grant[], destination: string): string[] {
  const rest = own.filter((g) => g.id !== grant.id);
  if (grant.subject.kind === "team") {
    const keeps = [...rest, ...(resource === "connection" ? machine : [])]
      .flatMap((g) => (g.subject.kind === "member" ? [subjectName(g.subject)] : []));
    const lines = [`Remove the entire team's access to ${destination}?`];
    if (resource === "connection" && hasTeamGrant(machine)) lines.push("Everyone keeps it through the machine's Entire team grant.");
    else lines.push(`Members without their own grant lose use of ${resource === "machine" ? `${destination} and its connections` : destination}.`);
    if (keeps.length > 0) lines.push(`Keep access through their own grant: ${[...new Set(keeps)].join(", ")}.`);
    return lines;
  }
  const name = subjectName(grant.subject);
  const userId = grant.subject.userId;
  const lines = [`Remove ${name}'s access to ${destination}?`];
  if (resource === "machine") {
    lines.push(hasTeamGrant(rest) ? `${name} keeps access through Entire team.` : `${name} loses use of its connections, except any shared with them directly.`);
    return lines;
  }
  if (machine.some((g) => g.subject.kind === "member" && g.subject.userId === userId)) lines.push(`${name} keeps it through their machine grant.`);
  else if (hasTeamGrant(machine)) lines.push(`${name} keeps it through the machine's Entire team grant.`);
  else if (hasTeamGrant(rest)) lines.push(`${name} keeps it through Entire team.`);
  else lines.push(`${name} loses use of ${destination}.`);
  return lines;
}

/** The announcement after a revocation, from the server's account of who actually lost use. */
export function revokeResult(loss: AccessLoss, names: ReadonlyMap<number, string>, destination: string): string {
  if (loss.users.length === 0) return `Access removed. No one lost use of ${destination}: other grants still cover them.`;
  const known = loss.users.map((id) => names.get(id)).filter((n) => n !== undefined);
  if (known.length === loss.users.length && known.length <= 3) return `Access removed. ${known.join(", ")} lost use of ${destination}.`;
  return `Access removed. ${plural(loss.users.length, "member")} lost use of ${destination}.`;
}

/** The announcement after Share. */
export function shareResult(who: string, created: boolean, destination: string): string {
  return created ? `${who} can now use ${destination}.` : `${who} already had this access to ${destination}.`;
}

/** A sharing failure: what to say, and whether the drawer should refresh its rows before any retry. */
export interface SharingFailure { text: string; refresh: boolean }

/** Maps a grant route error (ApiError-like) to its message; null for anything not specific to sharing. */
export function sharingFailure(err: unknown): SharingFailure | null {
  if (typeof err !== "object" || err === null || !("code" in err)) return null;
  const details = "details" in err ? err.details : null;
  switch (err.code) {
    case "revocation_disposition_required": {
      const runs = typeof details === "object" && details !== null && "affectedRuns" in details && typeof details.affectedRuns === "number" ? details.affectedRuns : 0;
      const what = runs > 0 ? `${plural(runs, "active run")} would lose access.` : "Active runs would lose access.";
      return { text: `${what} Stage can't ask what happens to them here yet, so access is unchanged. Let them finish or stop them, then remove access again.`, refresh: true };
    }
    case "connection_retired":
      return { text: "This connection was replaced. Share its current connection instead.", refresh: true };
    case "grant_unavailable":
      return { text: "That access was already removed.", refresh: true };
    case "invalid_subject":
      return { text: "That member can't receive access now. The list was refreshed.", refresh: true };
    case "sharing_forbidden":
      return { text: "Only its owner can share it.", refresh: true };
    case "resource_unavailable":
      return { text: "It's no longer available to you.", refresh: true };
    default:
      return null;
  }
}

// Single-use access links (setup, invitation, reset) and Teams v1 invitation redemption (docs/adr/0033-teams-v1.md
// "Invitations and membership"). Pure: no React, no platform.
import { ApiError } from "../api/client.ts";
import type { GrantInfo, GrantKind, TeamInvitation, TeamRole } from "../api/types.ts";

export const TEAM_ROLE_LABEL: Record<TeamRole, string> = { admin: "Team Admin", member: "Member" };

/** The team a link names: a Teams v1 invitation, or the default team a Teams v1 setup claimant administers. */
export function linkTeam(info: GrantInfo): { teamName: string; role: TeamRole } | null {
  if (typeof info.teamName !== "string" || info.teamName === "") return null;
  return { teamName: info.teamName, role: info.role === "admin" ? "admin" : "member" };
}

/** Login addresses compare case-insensitively (the server normalizes them the same way). */
export function sameAddress(a: string | null, b: string | null): boolean {
  return a !== null && b !== null && a.trim().toLowerCase() === b.trim().toLowerCase();
}

/** How a signed-out person redeems a team invitation: a new account, or an existing one signing in first. */
export type RedeemMode = "register" | "sign_in" | "existing";

/**
 * What a Teams v1 invitation screen offers. Signed out: create the account and membership together, or sign in.
 * Signed in: explicit acceptance, only as the invited account; anyone else signs out first.
 */
export type InviteStage =
  | { kind: "register" }
  | { kind: "sign_in"; existing: boolean }
  | { kind: "accept" }
  | { kind: "mismatch"; invited: string; signedIn: string };

export function inviteStage(invited: string | null, signedIn: string | null, mode: RedeemMode): InviteStage {
  if (signedIn === null) return mode === "register" ? { kind: "register" } : { kind: "sign_in", existing: mode === "existing" };
  if (invited === null || sameAddress(invited, signedIn)) return { kind: "accept" };
  return { kind: "mismatch", invited, signedIn };
}

/**
 * A redemption failure the screen handles itself: the link is spent, replaced, revoked or expired (or addressed to
 * another account), or the address already has an account that must sign in. Anything else is a form problem.
 */
export function grantFailure(error: unknown): "unavailable" | "sign_in" | null {
  if (!(error instanceof ApiError)) return null;
  if (error.code === "grant_unavailable" || error.code === "setup_pending") return "unavailable";
  if (error.code === "invite_sign_in") return "sign_in";
  return null;
}

/**
 * Recovery for a link that no longer works: who issues a new one. Owner commands run on the server over the local
 * owner socket (docs/runtime.md "Owner recovery").
 */
export const GRANT_GUIDANCE: Record<GrantKind, { text: string; command: string | null }> = {
  setup: { text: "The installation owner can create a new setup link on the server:", command: "stage owner reissue-setup" },
  invite: { text: "Invitations can expire, be replaced or be revoked. Ask the person who invited you for a new link.", command: null },
  reset: {
    text: "Ask an admin for a new reset link. If no admin can sign in, the installation owner can restore admin access on the server:",
    command: "stage owner recover-admin --email EMAIL",
  },
};

/** Teams v1 invitation history status, in words. A replaced invitation reads as revoked. */
export const INVITE_STATUS_LABEL: Record<TeamInvitation["status"], string> = {
  pending: "Pending", used: "Accepted", revoked: "Revoked", expired: "Expired",
};

/** Replace issues a new link (the old one stops working); revoke only closes an open one. */
export function inviteActions(status: TeamInvitation["status"]): { replace: boolean; revoke: boolean } {
  return { replace: status === "pending" || status === "expired", revoke: status === "pending" };
}

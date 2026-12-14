import type { TeamMembership } from "../api/types.ts";

/**
 * Which agent credential the Account settings panel manages (docs/api.md "Team selection").
 * - account: personal and pre-Teams shared servers, one credential per account (no team in the request).
 * - team: a Teams v1 server with an active team; the credential is issued and revoked for that team only.
 * - choose: a Teams v1 server with no active team; credentials are per team, so nothing can be issued here.
 */
export type AgentCredentialScope =
  | { kind: "account" }
  | { kind: "team"; teamId: number; teamName: string }
  | { kind: "choose" };

export function agentCredentialScope(input: {
  /** Teams v1 instance authority from /api/me: null on personal and pre-Teams servers. */
  instanceAdmin: boolean | null;
  /** The view's verified team, null without one. */
  team: TeamMembership | null;
}): AgentCredentialScope {
  if (input.team !== null) return { kind: "team", teamId: input.team.id, teamName: input.team.name };
  if (input.instanceAdmin !== null) return { kind: "choose" };
  return { kind: "account" };
}

/** The panel's copy for scope; the team name is the person's own membership. */
export function agentCredentialCopy(scope: AgentCredentialScope): {
  description: string;
  issueConfirm: string;
  revokeConfirm: string;
} {
  if (scope.kind === "team") {
    return {
      description: `Agents using this credential act as you in ${scope.teamName} only, for Stage MCP and agent API requests.`,
      issueConfirm: `Issuing replaces your agent credential for ${scope.teamName}. Your credentials for other teams stay.`,
      revokeConfirm: `Agents using your ${scope.teamName} credential will lose access.`,
    };
  }
  if (scope.kind === "choose") {
    return {
      description: "Agent credentials belong to one team. Choose a team to issue or revoke one.",
      issueConfirm: "",
      revokeConfirm: "",
    };
  }
  return {
    description: "Use this credential for Stage MCP and agent API requests on this server.",
    issueConfirm: "Issuing a credential replaces any existing agent credential for your account.",
    revokeConfirm: "Agents using this credential will lose access to this server.",
  };
}

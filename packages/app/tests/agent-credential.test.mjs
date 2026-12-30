import assert from "node:assert/strict";
import { test } from "node:test";
import { createApi } from "../src/api/client.ts";
import { agentCredentialCopy, agentCredentialScope } from "../src/lib/agentCredential.ts";

const red = { id: 7, name: "Red", role: "member" };

function recordingApi(answer) {
  const calls = [];
  const transport = {
    request: async (path, init) => {
      calls.push({ path, method: init.method ?? "GET", body: init.body === undefined ? undefined : JSON.parse(init.body) });
      return answer();
    },
    assetUrl: (path) => path,
    subscribe: () => ({ close: () => {} }),
  };
  return { api: createApi(transport), calls };
}

test("personal and pre-Teams servers keep one account credential with the original copy", () => {
  const scope = agentCredentialScope({ instanceAdmin: null, team: null });
  assert.deepEqual(scope, { kind: "account" });
  const copy = agentCredentialCopy(scope);
  assert.equal(copy.description, "Use this credential for Stage MCP and agent API requests on this server.");
  assert.equal(copy.issueConfirm, "Issuing a credential replaces any existing agent credential for your account.");
  assert.equal(copy.revokeConfirm, "Agents using this credential will lose access to this server.");
});

test("a Teams view manages the active team's credential and names that team", () => {
  for (const instanceAdmin of [false, true]) {
    const scope = agentCredentialScope({ instanceAdmin, team: red });
    assert.deepEqual(scope, { kind: "team", teamId: 7, teamName: "Red" });
    const copy = agentCredentialCopy(scope);
    assert.match(copy.description, /act as you in Red only/);
    assert.match(copy.issueConfirm, /replaces your agent credential for Red\. Your credentials for other teams stay\./);
    assert.match(copy.revokeConfirm, /your Red credential will lose access/);
  }
});

test("a Teams account view without a team explains that credentials are per team and offers nothing to issue", () => {
  for (const instanceAdmin of [false, true]) {
    const scope = agentCredentialScope({ instanceAdmin, team: null });
    assert.deepEqual(scope, { kind: "choose" });
    assert.equal(agentCredentialCopy(scope).description, "Agent credentials belong to one team. Choose a team to issue or revoke one.");
  }
});

test("issue and revoke send the team in the body on Teams and no body otherwise", async () => {
  const { api, calls } = recordingApi(() => Response.json({ token: "stage_agent_x", expiresAt: "2027-01-01T00:00:00Z", installationId: "i", userId: 3, teamId: 7 }));
  const issued = await api.issueAgentCredential(7);
  assert.equal(issued.teamId, 7);
  await api.issueAgentCredential();
  const revoke = recordingApi(() => new Response(null, { status: 204 }));
  await revoke.api.revokeAgentCredential(7);
  await revoke.api.revokeAgentCredential();
  assert.deepEqual(calls, [
    { path: "/account/agent-credential", method: "POST", body: { teamId: 7 } },
    { path: "/account/agent-credential", method: "POST", body: undefined },
  ]);
  assert.deepEqual(revoke.calls, [
    { path: "/account/agent-credential", method: "DELETE", body: { teamId: 7 } },
    { path: "/account/agent-credential", method: "DELETE", body: undefined },
  ]);
});

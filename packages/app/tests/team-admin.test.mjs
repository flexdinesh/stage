import assert from "node:assert/strict";
import { test } from "node:test";
import { ApiError } from "../src/api/client.ts";
import { adminHome, adminLinks, adminScope, canOpen, changeFailure, lastAdminText, NO_ADMIN } from "../src/lib/adminAccess.ts";
import { GRANT_GUIDANCE, grantFailure, inviteActions, inviteStage, linkTeam, sameAddress, TEAM_ROLE_LABEL } from "../src/lib/invitation.ts";

// Fixture identities in two teams (docs/adr/0033-teams-v1.md matrix): Bob administers Red and is a Member of Blue,
// Ivan is an Instance Admin in no team.
const RED = { id: 2, name: "Red", role: "admin" };
const BLUE = { id: 5, name: "Blue", role: "member" };

test("personal mode and pre-Teams members get no administration links", () => {
  assert.deepEqual(adminScope({ role: null, instanceAdmin: null, team: null }), NO_ADMIN);
  assert.deepEqual(adminLinks(adminScope({ role: null, instanceAdmin: null, team: null })), []);
  assert.deepEqual(adminLinks(adminScope({ role: "member", instanceAdmin: null, team: null })), []);
  const legacy = adminScope({ role: "admin", instanceAdmin: null, team: null });
  assert.deepEqual(adminLinks(legacy), ["admin"]);
  assert.equal(canOpen(legacy, "accounts"), true);
  assert.equal(canOpen(legacy, "teams"), false, "team creation needs Teams v1");
  assert.equal(canOpen(legacy, "team"), false);
  assert.equal(adminHome(legacy), "/admin/people");
});

test("team administration follows the active team's role, not the account's other memberships", () => {
  const inRed = adminScope({ role: "member", instanceAdmin: false, team: RED });
  const inBlue = adminScope({ role: "member", instanceAdmin: false, team: BLUE });
  assert.deepEqual(adminLinks(inRed), ["team"]);
  assert.equal(canOpen(inRed, "team"), true);
  assert.deepEqual(adminLinks(inBlue), [], "a Member of Blue sees no Manage team link there");
  assert.equal(canOpen(inBlue, "team"), false, "and the direct route is unavailable");
  assert.equal(canOpen(inRed, "teams"), false);
  assert.equal(canOpen(inRed, "accounts"), false, "a Team Admin gets no account-wide controls");
});

test("an Instance Admin with no membership reaches instance routes only; with a membership both appear", () => {
  const ivan = adminScope({ role: "admin", instanceAdmin: true, team: null });
  assert.deepEqual(adminLinks(ivan), ["instance"]);
  assert.equal(canOpen(ivan, "teams"), true);
  assert.equal(canOpen(ivan, "accounts"), true);
  assert.equal(canOpen(ivan, "team"), false, "instance authority grants no team access");
  assert.equal(adminHome(ivan), "/admin/teams");
  assert.deepEqual(adminLinks(adminScope({ role: "admin", instanceAdmin: true, team: RED })), ["team", "instance"]);
  assert.deepEqual(adminLinks(adminScope({ role: "admin", instanceAdmin: true, team: BLUE })), ["instance"]);
});

test("membership change refusals: last Team Admin, lost authority and stale rows; anything else is a form problem", () => {
  assert.equal(changeFailure(new ApiError(409, "last admin", "last_team_admin")), "last_admin");
  assert.equal(changeFailure(new ApiError(403, "no", "team_forbidden")), "forbidden");
  assert.equal(changeFailure(new ApiError(404, "gone", "not_found")), "missing");
  assert.equal(changeFailure(new ApiError(409, "already a member", "account_conflict")), null);
  assert.equal(changeFailure(new ApiError(403, "no", "principal_forbidden")), null);
  assert.equal(changeFailure(new TypeError("offline")), null);
  assert.match(lastAdminText("Red"), /^Red needs at least one Team Admin\. Make another member a Team Admin first/);
});

test("only Teams v1 links name a team; the role defaults to Member", () => {
  assert.equal(linkTeam({ email: "a@x.test", expiresAt: "2026-12-14T10:00:00Z" }), null);
  assert.equal(linkTeam({ email: "a@x.test", expiresAt: "2026-12-14T10:00:00Z", teamName: "" }), null);
  assert.deepEqual(linkTeam({ email: null, expiresAt: "t", teamName: "Default", role: "admin" }), { teamName: "Default", role: "admin" });
  assert.deepEqual(linkTeam({ email: null, expiresAt: "t", teamName: "Blue", role: "member" }), { teamName: "Blue", role: "member" });
  assert.deepEqual(linkTeam({ email: null, expiresAt: "t", teamName: "Blue" }), { teamName: "Blue", role: "member" });
  assert.deepEqual(TEAM_ROLE_LABEL, { admin: "Team Admin", member: "Member" });
});

test("redemption: signed out registers or signs in; signed in accepts only as the invited account", () => {
  assert.deepEqual(inviteStage("bob@x.test", null, "register"), { kind: "register" });
  assert.deepEqual(inviteStage("bob@x.test", null, "sign_in"), { kind: "sign_in", existing: false });
  assert.deepEqual(inviteStage("bob@x.test", null, "existing"), { kind: "sign_in", existing: true });
  assert.deepEqual(inviteStage("Bob@X.test", " bob@x.test", "register"), { kind: "accept" }, "addresses compare case-insensitively");
  assert.deepEqual(inviteStage("bob@x.test", "carol@x.test", "register"),
    { kind: "mismatch", invited: "bob@x.test", signedIn: "carol@x.test" }, "a wrong account signs out first");
  assert.deepEqual(inviteStage(null, "carol@x.test", "register"), { kind: "accept" }, "the server decides an unaddressed link");
  assert.equal(sameAddress(null, null), false);
});

test("spent, replaced, revoked, expired and concurrently claimed links read as unavailable; an existing address signs in", () => {
  assert.equal(grantFailure(new ApiError(403, "This link is invalid, expired, or already used.", "grant_unavailable")), "unavailable");
  assert.equal(grantFailure(new ApiError(403, "Setup is pending.", "setup_pending")), "unavailable");
  assert.equal(grantFailure(new ApiError(409, "Sign in to accept.", "invite_sign_in")), "sign_in");
  assert.equal(grantFailure(new ApiError(409, "already a member", "account_conflict")), null);
  assert.equal(grantFailure(new TypeError("offline")), null);
});

test("unavailable links point to who can issue a new one, with the owner recovery commands", () => {
  assert.equal(GRANT_GUIDANCE.setup.command, "stage owner reissue-setup");
  assert.equal(GRANT_GUIDANCE.reset.command, "stage owner recover-admin --email EMAIL");
  assert.equal(GRANT_GUIDANCE.invite.command, null);
  assert.match(GRANT_GUIDANCE.invite.text, /person who invited you/);
});

test("history actions: replace an open or expired invitation, revoke only an open one", () => {
  assert.deepEqual(inviteActions("pending"), { replace: true, revoke: true });
  assert.deepEqual(inviteActions("expired"), { replace: true, revoke: false });
  assert.deepEqual(inviteActions("used"), { replace: false, revoke: false });
  assert.deepEqual(inviteActions("revoked"), { replace: false, revoke: false }, "a replaced invitation reads as revoked");
});

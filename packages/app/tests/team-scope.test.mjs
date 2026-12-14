import assert from "node:assert/strict";
import { test } from "node:test";
import { parseHint, parseMemberships, resolveEntry, splitTeamPath, teamHintKey, teamLink } from "../src/lib/teamScope.ts";

const red = { id: 2, name: "Red", role: "admin" };
const blue = { id: 5, name: "Blue", role: "member" };
const both = [red, blue];

test("team paths split into the team and the path inside it; malformed prefixes are not teams", () => {
  assert.deepEqual(splitTeamPath("/t/5/tasks/3?x=1#a"), { teamId: 5, rest: "/tasks/3?x=1#a" });
  assert.deepEqual(splitTeamPath("/t/5"), { teamId: 5, rest: "/" });
  assert.deepEqual(splitTeamPath("/t/5?inbox"), { teamId: 5, rest: "/?inbox" });
  for (const path of ["/t/0/tasks", "/t/x/tasks", "/t/-1", "/t/05/x", "/tasks/3", "/team/5", "/t/5x"]) {
    assert.equal(splitTeamPath(path).teamId, null, path);
  }
});

test("copied app links carry the team; API, MCP, auth and already scoped links do not change", () => {
  assert.equal(teamLink(5, "/tasks/3"), "/t/5/tasks/3");
  assert.equal(teamLink(5, "/"), "/t/5/");
  for (const path of ["/mcp", "/api/tasks/3", "/auth/login", "/t/2/tasks/1", "https://x.test/tasks"]) assert.equal(teamLink(5, path), path);
});

test("memberships and hints parse strictly", () => {
  assert.deepEqual(parseMemberships([red, blue]), both);
  assert.equal(parseMemberships([{ id: 1, name: "A", role: "owner" }]), null);
  assert.equal(parseMemberships([{ id: "1", name: "A", role: "admin" }]), null);
  assert.equal(parseMemberships({ teams: [] }), null);
  assert.equal(parseHint("5"), 5);
  for (const raw of [null, "", "0", "-1", "5x", "05"]) assert.equal(parseHint(raw), null, String(raw));
  assert.equal(teamHintKey("inst", 7), "stage-team:inst:7");
});

test("a fresh tab opens a link's team directly, even when the saved team differs", () => {
  assert.deepEqual(resolveEntry({ path: "/t/5/tasks/3", teams: both, active: null, hint: 2 }), { kind: "open", team: blue, path: "/tasks/3" });
});

test("a link to a team the account is not in is refused before anything of it is read", () => {
  assert.deepEqual(resolveEntry({ path: "/t/9/tasks/3", teams: both, active: null, hint: 2 }), { kind: "forbidden", path: "/tasks/3" });
  assert.deepEqual(resolveEntry({ path: "/t/9/tasks/3", teams: both, active: red, hint: null }), { kind: "forbidden", path: "/tasks/3" });
});

test("inside an active team, another member team asks first and the same team stays", () => {
  assert.deepEqual(resolveEntry({ path: "/t/5/trees/1", teams: both, active: red, hint: null }), { kind: "confirm", team: blue, path: "/trees/1" });
  assert.deepEqual(resolveEntry({ path: "/t/2/trees/1", teams: both, active: red, hint: null }), { kind: "stay", path: "/trees/1" });
  assert.deepEqual(resolveEntry({ path: "/trees/1", teams: both, active: red, hint: null }), { kind: "stay", path: "/trees/1" });
});

test("a bare path opens the only team or a valid saved team; otherwise the person chooses and the path is kept", () => {
  assert.deepEqual(resolveEntry({ path: "/tasks/3", teams: [red], active: null, hint: null }), { kind: "open", team: red, path: "/tasks/3" });
  assert.deepEqual(resolveEntry({ path: "/tasks/3", teams: both, active: null, hint: 5 }), { kind: "open", team: blue, path: "/tasks/3" });
  assert.deepEqual(resolveEntry({ path: "/tasks/3", teams: both, active: null, hint: 9 }), { kind: "choose", path: "/tasks/3", unnamed: true });
  assert.deepEqual(resolveEntry({ path: "/", teams: both, active: null, hint: null }), { kind: "choose", path: "/", unnamed: false });
  assert.deepEqual(resolveEntry({ path: "/t/2/x", teams: [], active: null, hint: 2 }), { kind: "none" });
});

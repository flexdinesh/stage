import assert from "node:assert/strict";
import { test } from "node:test";
import {
  accessRows, configuresConnection, configuresMachine, connectionAccessLine, connectionOnly, machineAccessLine, ownsConnection, ownsMachine,
  recipientOptions, removalPrompt, revokeResult, shareExplanation, shareResult, sharesMachine, sharingFailure,
} from "../src/lib/sharing.ts";
import { canRequestStop, DISPOSITIONS, dispositionResult, impactLine, runMeta, runName, runStarter, stopLabel, stopNotice, stopPrompt, stopWord } from "../src/lib/runs.ts";

const dana = { userId: 3, displayName: "Dana" };
const machine = (access, connections = [{ id: 11, harness: "codex", label: "" }]) => ({ id: 4, label: "studio", connections, access });
const owner = (shared = { team: false, members: 0 }) => ({ use: true, addConnections: true, share: true, sources: ["owner"], owner: { userId: 1, displayName: "Me" }, shared });
const grantee = (sources) => ({ use: true, addConnections: true, share: false, sources, owner: dana });
const connectionOnlyAccess = { use: false, addConnections: false, share: false, sources: [], owner: dana };
const conn = (access) => ({ access });
const grant = (id, subject, extra = {}) => ({ id, resource: { kind: "machine", id: 4 }, machineId: 4, subject, origin: "explicit", grantedBy: 1, createdAt: "", ...extra });
const team = (id, extra) => grant(id, { kind: "team" }, extra);
const member = (id, userId, displayName) => grant(id, { kind: "member", userId, displayName });
const ownConn = (shared) => conn({ use: true, configure: true, sources: ["owner"], owner: { userId: 1, displayName: "Me" }, shared });
const loss = (users) => ({ teamId: 2, machineId: 4, users, connections: [], affectedRuns: 0, disposition: null });

test("before Teams (no access field) every helper answers as before sharing existed", () => {
  const legacy = { id: 1, label: "server", connections: [] };
  assert.equal(machineAccessLine(legacy), null);
  assert.equal(connectionAccessLine({}, legacy), null);
  assert.equal(ownsMachine(legacy), true);
  assert.equal(configuresMachine(legacy), true);
  assert.equal(connectionOnly(legacy), false);
  assert.equal(sharesMachine(legacy), false, "no Share button without Teams");
  assert.equal(ownsConnection({}), true);
  assert.equal(configuresConnection({}), true);
});

test("owner: Private only when no grant applies; summaries name team and member counts", () => {
  assert.equal(machineAccessLine(machine(owner())), "owner you · private");
  assert.equal(machineAccessLine(machine(owner({ team: true, members: 0 }))), "owner you · shared with team");
  assert.equal(machineAccessLine(machine(owner({ team: false, members: 1 }))), "owner you · shared with 1 member");
  assert.equal(machineAccessLine(machine(owner({ team: true, members: 2 }))), "owner you · shared with team, 2 members");
  const m = machine(owner());
  assert.equal(ownsMachine(m) && sharesMachine(m) && configuresMachine(m), true);
});

test("owner's connection rows include sharing inherited from the machine", () => {
  assert.equal(connectionAccessLine(ownConn({ team: false, members: 0 }), machine(owner())), "owner you · private");
  assert.equal(connectionAccessLine(ownConn({ team: false, members: 0 }), machine(owner({ team: true, members: 0 }))), "owner you · shared via machine",
    "a connection with no grants of its own is not private while its machine is shared");
  assert.equal(connectionAccessLine(ownConn({ team: false, members: 2 }), machine(owner())), "owner you · shared with 2 members");
  assert.equal(connectionAccessLine(ownConn({ team: true, members: 1 }), machine(owner({ team: false, members: 1 }))), "owner you · shared via machine, + team, 1 member");
});

test("machine grantee: configures, never owns or shares; the line names the owner and the source", () => {
  const m = machine(grantee(["machine_member"]));
  assert.equal(machineAccessLine(m), "owner Dana · shared with you");
  assert.equal(machineAccessLine(machine(grantee(["machine_team"]))), "owner Dana · shared with team");
  assert.equal(machineAccessLine(machine(grantee(["machine_team", "machine_member"]))), "owner Dana · shared with you and team");
  assert.deepEqual([ownsMachine(m), sharesMachine(m), configuresMachine(m), connectionOnly(m)], [false, false, true, false]);
  const c = conn({ use: true, configure: true, sources: ["machine_member"], owner: dana });
  assert.equal(connectionAccessLine(c, m), "owner Dana · via machine");
  assert.equal(ownsConnection(c), false, "a grantee cannot forget or retire it (Previous connections hides it)");
});

test("connection-only recipient: the machine reads as its granted connections, no setup or ownership", () => {
  const m = machine(connectionOnlyAccess, [{ id: 11, harness: "codex", label: "" }]);
  assert.equal(machineAccessLine(m), "owner Dana · 1 connection shared with you");
  assert.equal(machineAccessLine(machine(connectionOnlyAccess, [{ id: 11 }, { id: 12 }])), "owner Dana · 2 connections shared with you");
  assert.deepEqual([connectionOnly(m), configuresMachine(m), ownsMachine(m), sharesMachine(m)], [true, false, false, false]);
  const c = conn({ use: true, configure: false, sources: ["connection_member"], owner: dana });
  assert.equal(connectionAccessLine(c, m), "owner Dana · this connection only");
  assert.equal(configuresConnection(c), false, "no settings, setup or workspace add");
});

test("overlapping grants: a connection reached through its machine and directly says both", () => {
  const c = conn({ use: true, configure: true, sources: ["machine_team", "connection_member"], owner: dana });
  assert.equal(connectionAccessLine(c, machine(grantee(["machine_team"]))), "owner Dana · via machine + this connection");
});

test("access never depends on presence: an offline machine keeps its line and its Share", () => {
  const offline = { ...machine(owner({ team: true, members: 0 })), online: false, status: "offline" };
  assert.equal(machineAccessLine(offline), "owner you · shared with team");
  assert.equal(sharesMachine(offline), true);
});

test("a missing owner name reads as another member, never blank", () => {
  assert.equal(machineAccessLine(machine({ ...grantee(["machine_team"]), owner: { userId: 9, displayName: "" } })), "owner another member · shared with team");
});

test("access rows: owner first, direct grants (team first, then members by name), then inherited machine grants", () => {
  const rows = accessRows("connection", [member(5, 8, "Zed"), member(6, 7, "Bob")], [team(1), member(2, 8, "Zed")]);
  assert.deepEqual(rows.map((r) => [r.who, r.via, r.overlap]), [
    ["You", "owner", null],
    ["Bob", "direct", "also covered by Entire team on the machine"],
    ["Zed", "direct", "also covered by Entire team on the machine"],
    ["Entire team", "machine", null],
    ["Zed", "machine", "also granted on this connection"],
  ]);
  assert.ok(rows.filter((r) => r.via === "direct").every((r) => r.grant !== null), "direct rows carry what Remove access revokes");
});

test("access rows: machine grants list themselves only; a member overlapping a team grant is noted; legacy is marked", () => {
  const rows = accessRows("machine", [team(1, { origin: "legacy" }), member(2, 7, "Bob")], [member(9, 7, "Bob")]);
  assert.deepEqual(rows.map((r) => [r.who, r.via, r.legacy, r.overlap]), [
    ["You", "owner", false, null],
    ["Entire team", "direct", true, null],
    ["Bob", "direct", false, "also covered by Entire team"],
  ], "a machine drawer never lists connection grants");
  assert.deepEqual(accessRows("machine", []).map((r) => r.who), ["You"], "private: the owner alone");
});

test("recipients leave out members who already hold a direct grant, sorted by name", () => {
  const recipients = [{ userId: 7, displayName: "Bob" }, { userId: 9, displayName: "Ann" }, { userId: 8, displayName: "Zed" }];
  assert.deepEqual(recipientOptions(recipients, [member(1, 7, "Bob"), team(2)]).map((r) => r.displayName), ["Ann", "Zed"]);
});

test("explanations say what each kind of share permits before Share", () => {
  assert.equal(shareExplanation("machine", "Bob", "studio", "Red"),
    "Bob can use every current and future connection on studio in Red, and add connections to it. Only you can share it or change its owner settings.");
  assert.equal(shareExplanation("connection", "Everyone in Red", "Codex on studio", "Red"),
    "Everyone in Red can start work on Codex on studio only: not its machine, its other connections or its settings.");
});

test("removal prompts name remaining access", () => {
  const bob = member(2, 7, "Bob");
  assert.deepEqual(removalPrompt("machine", bob, [team(1), bob], [], "studio"), ["Remove Bob's access to studio?", "Bob keeps access through Entire team."]);
  assert.deepEqual(removalPrompt("machine", bob, [bob], [], "studio"), ["Remove Bob's access to studio?", "Bob loses use of its connections, except any shared with them directly."]);
  assert.deepEqual(removalPrompt("connection", bob, [bob], [member(5, 7, "Bob")], "Codex on studio"), ["Remove Bob's access to Codex on studio?", "Bob keeps it through their machine grant."]);
  assert.deepEqual(removalPrompt("connection", bob, [bob], [team(5)], "Codex on studio"), ["Remove Bob's access to Codex on studio?", "Bob keeps it through the machine's Entire team grant."]);
  assert.deepEqual(removalPrompt("connection", bob, [bob], [], "Codex on studio"), ["Remove Bob's access to Codex on studio?", "Bob loses use of Codex on studio."]);
  assert.deepEqual(removalPrompt("machine", team(1), [team(1), bob], [], "studio"), [
    "Remove the entire team's access to studio?",
    "Members without their own grant lose use of studio and its connections.",
    "Keep access through their own grant: Bob.",
  ]);
  assert.deepEqual(removalPrompt("connection", team(1), [team(1)], [team(4)], "Codex on studio"), [
    "Remove the entire team's access to Codex on studio?", "Everyone keeps it through the machine's Entire team grant.",
  ]);
});

test("revocation results come from the server's account of who actually lost use", () => {
  const names = new Map([[7, "Bob"], [8, "Zed"]]);
  assert.equal(revokeResult(loss([]), names, "studio"), "Access removed. No one lost use of studio: other grants still cover them.");
  assert.equal(revokeResult(loss([7]), names, "studio"), "Access removed. Bob lost use of studio.");
  assert.equal(revokeResult(loss([7, 99]), names, "studio"), "Access removed. 2 members lost use of studio.");
  assert.equal(shareResult("Bob", true, "studio"), "Bob can now use studio.");
  assert.equal(shareResult("Bob", false, "studio"), "Bob already had this access to studio.");
});

test("sharing failures: a needed or stale run choice is the confirm's own (#908); other codes explain themselves", () => {
  assert.equal(sharingFailure({ code: "revocation_disposition_required", details: { affectedRuns: 2 } }), null, "the confirm reads the impact again and asks");
  assert.equal(sharingFailure({ code: "revocation_impact_stale", details: { affectedRuns: 1 } }), null, "the confirm shows the current impact");
  assert.equal(sharingFailure({ code: "connection_retired" })?.refresh, true);
  assert.equal(sharingFailure({ code: "sharing_forbidden" })?.text, "Only its owner can share it.");
  assert.equal(sharingFailure({ code: "team_forbidden" }), null, "team refusals belong to the team boundary");
  assert.equal(sharingFailure(new Error("x")), null);
});

test("a connection missing from GET /connections (not running) reads its line from the machine, never guessing the owner's", () => {
  assert.equal(connectionAccessLine(undefined, machine(connectionOnlyAccess)), "owner Dana · this connection only");
  assert.equal(connectionAccessLine(undefined, machine(grantee(["machine_team"]))), "owner Dana · via machine");
  assert.equal(connectionAccessLine(undefined, machine(owner())), null, "the owner's sharing of it is unknown: say nothing rather than 'private'");
  assert.equal(connectionAccessLine(undefined, { access: undefined }), null);
});


const stop = (state) => ({ state, requestedAt: null, updatedAt: null });

test("the owner's run rows name only work the owner sees; a private run says nothing about itself", () => {
  const hidden = { handle: "run_x", connectionId: 7, state: "running", startedAt: null, stop: null };
  const seen = { ...hidden, task: { id: 12, title: "Ship API" }, initiator: { userId: 3, displayName: "Bob" } };
  assert.equal(runName(hidden), "Private run");
  assert.deepEqual(runMeta(hidden, "Codex"), ["Codex", "running"], "no task or handle for hidden work");
  assert.equal(runStarter(hidden), null, "nor who started it");
  assert.equal(runName(seen), "Ship API");
  assert.deepEqual(runMeta({ ...seen, state: "needs_input" }, "Codex"), ["Codex", "needs input"]);
  assert.equal(runStarter(seen), "by Bob");
  assert.equal(runStarter({ initiator: { userId: 4, displayName: "" } }), "by a former member");
  assert.match(stopPrompt(hidden), /you won't see its session/);
  assert.doesNotMatch(stopPrompt(hidden), /run_x/);
});

test("stops: offered until requested, retried after a refusal, and pending reads as unconfirmed (maybe offline)", () => {
  assert.equal(canRequestStop({ stop: null }), true);
  for (const s of ["pending", "acknowledged", "stopped"]) assert.equal(canRequestStop({ stop: stop(s) }), false, s);
  for (const s of ["failed", "unsupported"]) {
    assert.equal(canRequestStop({ stop: stop(s) }), true, s);
    assert.equal(stopLabel({ stop: stop(s) }), "Retry stop");
  }
  assert.equal(stopLabel({ stop: null }), "Stop");
  assert.equal(stopWord(stop("pending")), "stop not confirmed");
  assert.match(stopNotice(stop("pending")).text, /may be offline/);
  assert.equal(stopNotice(stop("failed")).tone, "bad");
  assert.equal(stopNotice(null), null);
});

const names = (id) => (id === 7 ? "Codex" : "T3");

test("a revocation with affected runs offers Let runs finish or Stop runs, neither preselected, and words the outcome separately", () => {
  assert.deepEqual(DISPOSITIONS.map((d) => d.label), ["Let runs finish", "Stop runs"]);
  assert.equal(impactLine({ affectedRuns: 2, runs: [{ handle: "run_a", connectionId: 7 }, { handle: "run_b", connectionId: 7 }] }, names), "2 active runs on Codex would lose access.");
  assert.equal(impactLine({ affectedRuns: 1, runs: [] }, names), "1 active run would lose access.");
  assert.equal(dispositionResult("stop", 2), "Stop requested for 2 runs; follow them under Active runs.");
  assert.equal(dispositionResult("finish", 1), "1 run keeps running until done.");
  assert.equal(dispositionResult(null, 0), null);
});

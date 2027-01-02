import assert from "node:assert/strict";
import { test } from "node:test";
import { addConnectionOptions, addConnectionReason, connectShortcuts, connectedElsewhere, connectedRows, connectionRows, emptyConnectionsHint, listNames, machineLive, machineRole } from "../src/lib/connectionRows.ts";

const main = { id: 1, label: "workstation", kind: "local", status: "online", connections: [] };
const studio = { id: 2, label: "studio", kind: "remote", status: "online", connections: [] };
const KINDS = [
  { kind: "t3", name: "T3 Code", localProcesses: false, sessions: "machine", available: true, connectable: true },
  { kind: "opencode", name: "OpenCode", localProcesses: false, sessions: "machine", available: true, connectable: true },
  { kind: "remote", name: "Remote", localProcesses: false, sessions: "cloud", available: true, connectable: false },
];
const WHY = "Proc runs only where Stage runs on your computer: use the desktop app, or start stage serve with --local-harnesses.";
const hosted = (over = {}) => ({ kind: "proc", name: "Proc", localProcesses: true, sessions: "machine", available: true, connectable: true, ...over });

test("the main machine is main, every other machine a worker", () => {
  assert.equal(machineRole(main), "main");
  assert.equal(machineRole(studio), "worker");
});

test("setup runs on the main machine and on online workers only", () => {
  assert.equal(machineLive(main), true);
  assert.equal(machineLive({ ...main, status: "offline" }), true);
  assert.equal(machineLive(studio), true);
  assert.equal(machineLive({ ...studio, status: "offline" }), false);
  assert.equal(machineLive({ ...studio, status: "negotiating" }), false);
  assert.equal(machineLive({ ...studio, status: "needs_update" }), false);
});

test("rows: set-up connections, and disconnected ones that were set up or hold history; a never-set-up one is not a row; unknown ones count", () => {
  const m = {
    connections: [
      { id: 1, harness: "t3", label: "devbox" },
      { id: 2, harness: "opencode", label: "" },
      { id: 9, harness: "opencode", label: "vps:4096" },
      { id: 4, harness: "t3", label: "desk" },
    ],
  };
  const known = {
    1: { active: true, configured: true, label: "devbox", tasks: 0, bindings: 0 },
    2: { active: true, configured: false, label: "", tasks: 0, bindings: 0 },
    4: { active: true, configured: false, label: "desk", tasks: 400, bindings: 27 },
  };
  const rows = connectionRows(m, (id) => known[id]);
  assert.deepEqual(rows, [
    { id: 1, harness: "t3", label: "devbox", disconnected: false },
    { id: 9, harness: "opencode", label: "vps:4096", disconnected: false },
    { id: 4, harness: "t3", label: "desk", disconnected: true },
  ]);
  assert.deepEqual(connectedRows(rows).map((r) => r.id), [1, 9]);
  assert.deepEqual(connectionRows({ connections: [] }, () => undefined), []);
});

test("add options: connectable harnesses are listed and existing ones are disabled", () => {
  assert.deepEqual(addConnectionOptions(KINDS, [{ harness: "t3" }]), [
    { kind: "t3", name: "T3 Code", reason: "already connected", detail: null, note: null, localReason: null },
    { kind: "opencode", name: "OpenCode", reason: null, detail: null, note: null, localReason: null },
  ]);
  assert.deepEqual(addConnectionOptions(KINDS, [{ harness: "t3", disconnected: true }])[0], { kind: "t3", name: "T3 Code", reason: "disconnected; reconnect it", detail: null, note: null, localReason: null });
  assert.deepEqual(connectShortcuts(addConnectionOptions(KINDS, [{ harness: "t3", disconnected: true }])), [{ kind: "opencode", name: "OpenCode", label: "Connect OpenCode", reason: null }]);
});

test("Add harness is disabled when a machine cannot serve setup or has nothing to add", () => {
  const some = addConnectionOptions(KINDS, [{ harness: "t3" }]);
  const all = addConnectionOptions(KINDS, [{ harness: "t3" }, { harness: "opencode" }]);
  assert.equal(addConnectionReason(main, some), null);
  assert.equal(addConnectionReason(main, all), "every harness is connected");
  assert.equal(addConnectionReason(main, null), "checking harnesses");
  assert.equal(addConnectionReason(main, []), "no harness to connect");
  assert.equal(addConnectionReason({ ...studio, status: "offline" }, some), "studio is offline");
  assert.equal(addConnectionReason({ ...studio, status: "negotiating", statusReason: "Waiting for studio to finish connecting." }, some), "Waiting for studio to finish connecting.");
  assert.equal(addConnectionReason({ ...studio, status: "needs_update", statusReason: "Update Stage on the main machine." }, some), "Update Stage on the main machine.");
});

test("add options: harnesses requiring local processes are listed in either session placement", () => {
  assert.deepEqual(addConnectionOptions([hosted()], []), [{ kind: "proc", name: "Proc", reason: null, detail: null, note: null, localReason: null }], "allowed and set up: connect it");
  assert.deepEqual(addConnectionOptions([hosted({ sessions: "cloud", available: false, connectable: false, reason: WHY })], []), [{ kind: "proc", name: "Proc", reason: "unavailable here", detail: WHY, note: null, localReason: null }]);
  assert.deepEqual(
    addConnectionOptions([hosted({ available: false, connectable: false })], [])[0].detail,
    "Proc can't run on this machine.",
    "a missing server reason still explains it",
  );
  assert.deepEqual(addConnectionOptions([hosted({ connectable: false })], []), [{ kind: "proc", name: "Proc", reason: "no connection setup here", detail: null, note: null, localReason: null }]);
  // Unavailable wins over a row left from a machine profile that allowed it.
  assert.equal(addConnectionOptions([hosted({ available: false, connectable: false, reason: WHY })], [{ harness: "proc" }])[0].reason, "unavailable here");
  assert.deepEqual(connectShortcuts(addConnectionOptions([...KINDS, hosted({ available: false, connectable: false, reason: WHY })], [])), [
    { kind: "t3", name: "T3 Code", label: "Connect T3 Code", reason: null },
    { kind: "opencode", name: "OpenCode", label: "Connect OpenCode", reason: null },
  ], "an unavailable harness gets no shortcut");
});

test("Add harness stays openable while an unavailable harness explains itself", () => {
  const unavailable = hosted({ available: false, connectable: false, reason: WHY });
  const connected = [{ harness: "t3" }, { harness: "opencode" }];
  assert.equal(addConnectionReason(main, addConnectionOptions([...KINDS, unavailable], connected)), null);
  assert.equal(addConnectionReason(main, addConnectionOptions([...KINDS, hosted({ connectable: false })], connected)), "no harness to connect");
  assert.equal(addConnectionReason(main, addConnectionOptions(KINDS, connected)), "every harness is connected");
});

test("empty machine: a Connect button per harness it can add, none while options load", () => {
  assert.deepEqual(connectShortcuts(addConnectionOptions(KINDS, [])), [
    { kind: "t3", name: "T3 Code", label: "Connect T3 Code", reason: null },
    { kind: "opencode", name: "OpenCode", label: "Connect OpenCode", reason: null },
  ]);
  assert.deepEqual(connectShortcuts(addConnectionOptions(KINDS, [{ harness: "t3" }])), [{ kind: "opencode", name: "OpenCode", label: "Connect OpenCode", reason: null }], "a connected harness is not offered");
  assert.deepEqual(connectShortcuts(null), [], "options loading: text only");
  assert.deepEqual(connectShortcuts([]), []);
});

test("an empty worker says its harnesses are set up here and run on it", () => {
  assert.equal(emptyConnectionsHint(main), "No connections. Connect a harness to run tasks here.");
  assert.equal(
    emptyConnectionsHint(studio),
    "Set up connections here. Harnesses run and sign in on studio.",
  );
});

const LOCAL_WHY = "auto-pair needs the t3 CLI, which was not found on this machine (set T3_BIN); pair with a code from `t3 pair`";
const elsewhere = (kind) => (kind === "t3" ? ["devbox", "travelbook"] : []);
const local = (kind, available, reason) => KINDS.map((k) => (k.kind === kind ? { ...k, localSetup: available ? { available } : { available, reason } } : k));

test("names list with and/or", () => {
  assert.equal(listNames([]), "");
  assert.equal(listNames(["a"]), "a");
  assert.equal(listNames(["a", "b"]), "a and b");
  assert.equal(listNames(["a", "b", "c"], "or"), "a, b or c");
});

test("local setup: a harness whose one-click setup can't run here stays addable, noted manual setup, its shortcut disabled with the reason", () => {
  const opts = addConnectionOptions(local("t3", false, LOCAL_WHY), []);
  assert.deepEqual(opts[0], { kind: "t3", name: "T3 Code", reason: null, detail: LOCAL_WHY, note: "manual setup", localReason: LOCAL_WHY });
  assert.deepEqual(connectShortcuts(opts), [
    { kind: "t3", name: "T3 Code", label: "Connect T3 Code", reason: LOCAL_WHY },
    { kind: "opencode", name: "OpenCode", label: "Connect OpenCode", reason: null },
  ]);
  assert.equal(addConnectionOptions(local("t3", false, ""), [])[0].localReason, "T3 Code can't connect automatically on this machine.", "a missing reason still explains it");
  assert.deepEqual(addConnectionOptions(local("t3", true), [])[0], { kind: "t3", name: "T3 Code", reason: null, detail: null, note: null, localReason: null });
  assert.equal(addConnectionOptions(local("t3", false, LOCAL_WHY), [{ harness: "t3" }])[0].localReason, null, "a row here wins: no shortcut to disable");
});

test("elsewhere: an addable harness names the other machines it is already connected on, alongside setup restrictions", () => {
  const opts = addConnectionOptions(local("t3", false, LOCAL_WHY), [], elsewhere);
  assert.deepEqual(opts[0], {
    kind: "t3",
    name: "T3 Code",
    reason: null,
    detail: `${LOCAL_WHY} T3 Code is already connected on devbox and travelbook.`,
    note: "manual setup · on devbox and travelbook",
    localReason: LOCAL_WHY,
  });
  assert.equal(opts[1].note, null);
  assert.equal(addConnectionOptions(KINDS, [{ harness: "t3" }], elsewhere)[0].reason, "already connected", "connected here: the row reason, not elsewhere");
  assert.equal(addConnectionReason(main, opts), null);
});

test("other machines exclude this one, disconnected history and never-configured rows", () => {
  const machines = ["main", "devbox", "travelbook", "studio"].map((label, i) => ({
    id: i + 1, label, connections: [{ id: i + 1, harness: "t3", label }],
  }));
  const configured = new Set([1, 2]);
  const lookup = (id) => ({ active: true, configured: configured.has(id), label: "", tasks: id === 3 ? 1 : 0, bindings: 0 });
  assert.deepEqual(connectedElsewhere(machines, 1, lookup, "t3"), ["devbox"]);
  assert.deepEqual(connectedElsewhere(machines, 1, lookup, "opencode"), []);
});

test("container offers remote pairing even when another machine already has the harness", () => {
  const opts = addConnectionOptions(local("t3", false, "Local setup is unavailable."), [], elsewhere, true);
  assert.equal(opts[0].note, "remote only · on devbox and travelbook");
  assert.equal(opts[0].reason, null);
  assert.equal(connectShortcuts(opts)[0].reason, "Local setup is unavailable.");
  assert.equal(emptyConnectionsHint(main, true, ["devbox", "travelbook"]), "Local setup is unavailable in this container. Use devbox or travelbook, or pair a remote service from Add harness.");
  assert.equal(emptyConnectionsHint(main, true), "Local setup is unavailable in this container. Add a worker, or pair a remote service from Add harness.");
});

test("automatic setup failures name only affected harnesses without claiming they are missing", () => {
  assert.equal(emptyConnectionsHint(studio, false, [], ["T3", "OpenCode"]), "Automatic setup for T3 and OpenCode is unavailable on studio. Use Add harness to pair manually.");
  assert.equal(emptyConnectionsHint(main, false, [], ["OpenCode"]), "Automatic setup for OpenCode is unavailable on workstation. Use Add harness to pair manually.");
});

test("Teams: a connection-only recipient's rows are its granted connections, read as set up; owner rows hide from grantees' Previous connections", async () => {
  const { fullConnection, ownsConnection } = await import("../src/lib/sharing.ts");
  const granted = fullConnection({ id: 11, machineId: 4, harness: "codex", label: "env", active: true, configured: true, retiredAt: null,
    access: { use: true, configure: false, sources: ["connection_member"] } });
  const lookup = (id) => (id === 11 ? granted : undefined);
  assert.deepEqual(connectionRows({ connections: [{ id: 11, harness: "codex", label: "env" }] }, lookup), [{ id: 11, harness: "codex", label: "env", disconnected: false }]);
  assert.equal(ownsConnection(granted), false);
  assert.equal(ownsConnection({ ...granted, access: { ...granted.access, sources: ["owner"] } }), true);
});

test("Teams: one laptop paired with two teams is two machines, each listed only in its own team", () => {
  const red = { id: 4, label: "laptop", kind: "remote", connections: [{ id: 11, harness: "codex", label: "" }] };
  const blue = { id: 9, label: "laptop", kind: "remote", connections: [{ id: 21, harness: "codex", label: "" }] };
  // Each team's GET /api/machines returns its own registration; nothing in one team's rows names the other.
  assert.deepEqual(connectionRows(red, unknown).map((r) => r.id), [11]);
  assert.deepEqual(connectionRows(blue, unknown).map((r) => r.id), [21]);
  assert.deepEqual(connectedElsewhere([red], red.id, unknown, "codex"), [], "another team's laptop never counts as connected elsewhere");
});

function unknown() {
  return undefined;
}

test("a harness whose package needs a step first stays addable, though its local setup can't run yet", () => {
  const t3 = (needs) => addConnectionOptions(local("t3", false, LOCAL_WHY), [], undefined, false, () => needs)[0];
  assert.deepEqual([t3("not installed").note, t3("not installed").localReason], ["not installed", null]);
  assert.equal(connectShortcuts([t3("not installed")])[0].reason, null, "its shortcut opens the steps");
  assert.equal(t3(undefined).localReason, null, "being read");
  assert.equal(t3(null).localReason, LOCAL_WHY, "nothing known: as without packages");
});

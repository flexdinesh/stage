import assert from "node:assert/strict";
import { test } from "node:test";
import {
  LOCAL_MACHINE_ID,
  connectionOptions,
  machineKey,
  machineSetupAlert,
  machineSetupState,
  machinePresence,
  STALE_AFTER_MS,
  offlineGuide,
  pairingEndedText,
  pairingPhase,
  pairingSteps,
  pairingTeamHint,
  removePrompt,
  resumeLabel,
  resumeMachine,
  setupCopy,
  shortRef,
  targetHint,
  rowUpdateAction,
  problemText,
  updateNeedsUser,
  updateProblem,
  updateRetry,
  updateView,
} from "../src/lib/machines.ts";

const NOW = Date.parse("2026-11-22T10:00:00Z");
const kindName = (k) => ({ t3: "T3", opencode: "OpenCode" })[k] ?? k;
const local = { id: 1, label: "This computer", kind: "local", online: true, status: "online", lastSeenAt: null, version: "v1.6.0", connections: [] };
const desk = { id: 2, label: "desk", kind: "remote", online: false, status: "offline", lastSeenAt: "2026-11-22T09:56:00Z", os: "linux", version: "v1.5.0", connections: [] };
const conn = (id, harness, machineId) => ({ id, harness, machineId });

const ago = (ms) => new Date(NOW - ms).toISOString();

test("presence: online, connecting and version mismatch read as before", () => {
  assert.deepEqual(machinePresence(local, NOW), { kind: "online", tone: "ok", chip: "online", since: null });
  assert.deepEqual(machinePresence({ ...desk, online: true, status: "online" }, NOW), { kind: "online", tone: "ok", chip: "online", since: null });
  assert.deepEqual(machinePresence({ ...desk, status: "negotiating" }, NOW), { kind: "negotiating", tone: "idle", chip: "Negotiating", since: null });
  assert.deepEqual(machinePresence({ ...desk, status: "needs_update" }, NOW), { kind: "needs_update", tone: "bad", chip: "needs update", since: null });
});

test("presence: offline is grey while recent, yellow from 3 days or when its worker never connected", () => {
  assert.equal(STALE_AFTER_MS, 3 * 86_400_000);
  assert.deepEqual(machinePresence(desk, NOW), { kind: "away", tone: "idle", chip: "offline · 4m", since: "4m" });
  assert.deepEqual(machinePresence({ ...desk, lastSeenAt: ago(0) }, NOW), { kind: "away", tone: "idle", chip: "offline · 0s", since: "0s" });
  assert.equal(machinePresence({ ...desk, lastSeenAt: ago(STALE_AFTER_MS - 1) }, NOW).kind, "away");
  assert.deepEqual(machinePresence({ ...desk, lastSeenAt: ago(STALE_AFTER_MS) }, NOW), { kind: "stale", tone: "need", chip: "offline · 3d", since: "3d" });
  assert.equal(machinePresence({ ...desk, lastSeenAt: ago(4 * 86_400_000 + 3_600_000) }, NOW).chip, "offline · 4d");
  assert.deepEqual(machinePresence({ ...desk, lastSeenAt: null }, NOW), { kind: "never", tone: "need", chip: "not connected yet", since: null });
  // Joined (lastSeenAt set) but never connected: no OS reported yet.
  assert.equal(machinePresence({ ...desk, os: null }, NOW).kind, "never");
});

test("pairing phase: server joined/expired win; waiting expires by the clock", () => {
  const exp = "2026-11-22T10:05:00Z";
  assert.equal(pairingPhase(undefined, exp, NOW), "waiting");
  assert.equal(pairingPhase({ state: "waiting" }, exp, NOW), "waiting");
  assert.equal(pairingPhase({ state: "waiting" }, exp, Date.parse(exp)), "expired");
  assert.equal(pairingPhase({ state: "joined" }, exp, Date.parse(exp) + 1000), "joined");
  assert.equal(pairingPhase({ state: "expired" }, exp, NOW), "expired");
});

test("remove prompt names each connection's usage and what happens to tasks", () => {
  const lines = removePrompt(desk, [
    { harness: "t3", label: "env a", tasks: 12, bindings: 2 },
    { harness: "opencode", label: "", tasks: 1, bindings: 0 },
  ], kindName);
  assert.equal(lines[0], "Remove desk? Its worker is signed out at its next request and stops.");
  assert.match(lines[1], /^T3 env a \(12 tasks · 2 bindings\), OpenCode \(1 task · 0 bindings\) become read-only history/);
  assert.match(lines[1], /no longer launches on or follows them, including tasks running there/);
  assert.match(lines[2], /Backlog tasks and schedules .* stay until you move them/);
  assert.match(lines.at(-1), /joins again, the machine comes back with its id and tasks/);
  const one = removePrompt(desk, [{ harness: "t3", label: "", tasks: 0, bindings: 1 }], kindName);
  assert.match(one[1], /^T3 \(0 tasks · 1 binding\) becomes read-only history: .* follows it,/);
  const unknown = removePrompt(desk, [{ harness: "t3", label: "env b" }], kindName);
  assert.match(unknown[1], /^T3 env b becomes read-only history/);
  const none = removePrompt(desk, [], kindName);
  assert.deepEqual(none.slice(1, 2), ["It has no harness connections."]);
});

test("resume command names the remote machine it must run on, never the local one", () => {
  assert.equal(resumeMachine([local, desk], 2), "desk");
  assert.equal(resumeMachine([local, desk], LOCAL_MACHINE_ID), undefined);
  assert.equal(resumeMachine([desk], 2), undefined);
  assert.equal(resumeLabel(undefined), "Copy resume command");
  assert.equal(resumeLabel("desk"), "Copy resume command for desk");
});

test("connection options: one machine reads as today (no tag, no reorder)", () => {
  const opts = connectionOptions([conn(4, "opencode", 1), conn(3, "t3", 1)], [local], kindName);
  assert.deepEqual(opts, [
    { value: "4", label: "OpenCode", tag: undefined },
    { value: "3", label: "T3", tag: undefined },
  ]);
});

test("connection options: several machines tag each by machine, local first", () => {
  const opts = connectionOptions([conn(7, "t3", 2), conn(1, "t3", 1), conn(5, "opencode", 1)], [local, desk], kindName);
  assert.deepEqual(opts.map((o) => [o.value, o.label, o.tag]), [
    ["1", "T3", "This computer"],
    ["5", "OpenCode", "This computer"],
    ["7", "T3", "desk"],
  ]);
});

test("machine setup defers to channel status and uses the server's update direction", () => {
  const old = { ...desk, status: "needs_update", statusReason: "Update Stage on desk." };
  const negotiating = { ...old, status: "negotiating", statusReason: "Waiting for desk to advertise its harness capabilities." };
  const online = { ...old, online: true, status: "online" };
  assert.equal(machineSetupState(online), "ready");
  assert.equal(machineSetupState(local), "ready");
  assert.equal(machineSetupAlert(online), null);
  assert.equal(machineSetupState(desk), "offline");
  assert.match(machineSetupAlert(desk), /^desk is offline\. Its harness setup returns when its worker reconnects/);
  assert.equal(machineSetupState(negotiating), "negotiating");
  assert.equal(machineSetupAlert(negotiating), negotiating.statusReason);
  assert.match(machineSetupAlert({ ...negotiating, statusReason: undefined }), /Waiting for the worker to finish connecting/);
  assert.equal(machineSetupState(old), "needs_update");
  assert.equal(machineSetupAlert(old), "Update Stage on desk.");
  assert.equal(machineSetupAlert({ ...old, statusReason: "Update Stage on the main machine." }), "Update Stage on the main machine.");
  assert.match(machineSetupAlert({ ...old, statusReason: undefined }), /compatible Stage versions/);
});

test("setup copy names the remote machine; locally it is this machine", () => {
  assert.deepEqual(setupCopy(null), { machine: "this machine" });
  assert.deepEqual(setupCopy("desk"), { machine: "desk" });
});

test("harness query keys: the local machine keeps its keys, a remote machine's are its own", () => {
  assert.deepEqual(machineKey(null, ["t3Status"]), ["t3Status"]);
  assert.deepEqual(machineKey(2, ["harness-status", "x"]), ["machine", 2, "harness-status", "x"]);
  assert.equal(LOCAL_MACHINE_ID, 1);
});

const SHA = "1111111111111111111111111111111111111111";
const devBuild = { identity: "stage-dev", version: "0.0.0-dev.g222222222222", commit: "2".repeat(40), channel: "dev", mode: "worker", updatable: true };
const updateRun = (state) => ({ target: SHA, state, startedAt: "", exit: 0, channel: "dev" });
const upd = (over) => ({ policy: "notify", status: "behind", target: SHA, last: null, ...over });

test("update view: none for the local machine", () => {
  assert.equal(updateView({ update: null, build: devBuild }), null);
});

test("update view: behind offers Update now only when the worker can update itself", () => {
  const v = updateView({ update: upd(), build: devBuild });
  assert.deepEqual(v, { line: "Behind the main machine (111111111111)", tone: "need", running: false, canUpdate: true, canPick: true });
  const stuck = updateView({ update: upd(), build: { ...devBuild, updatable: false, reason: "The worker runs in the foreground." } });
  assert.equal(stuck.line, "Behind the main machine (111111111111). The worker runs in the foreground.");
  assert.equal(stuck.canUpdate, false);
  assert.equal(stuck.canPick, false);
  // An older worker reports no build: nothing to offer.
  assert.equal(updateView({ update: upd({ status: "unsupported", target: null, reason: "update by hand once" }), build: null }).canPick, false);
});

test("a machine's row offers its update unless the policy is Off, it is away or one is running", () => {
  const m = (update = {}, rest = {}) => ({ status: "online", label: "desk", build: devBuild, update: { ...upd(update) }, ...rest });
  const cannot = { build: { ...devBuild, updatable: false } };
  for (const policy of ["notify", "auto"]) {
    assert.equal(rowUpdateAction(m({ policy })), "update");
    assert.equal(rowUpdateAction(m({ policy, last: updateRun("failed") })), "retry");
    assert.equal(rowUpdateAction(m({ policy, last: updateRun("running") })), null);
    assert.equal(rowUpdateAction(m({ policy, status: "up_to_date" })), null);
    assert.equal(rowUpdateAction(m({ policy }, { status: "offline" })), null);
  }
  assert.equal(rowUpdateAction(m({ policy: "off" })), null);
  assert.equal(rowUpdateAction(m({ policy: "auto" }, cannot)), "fix");
  assert.equal(rowUpdateAction(m({ policy: "notify" }, cannot)), null);
  assert.equal(rowUpdateAction(m({}, { update: null })), null);
});

const diskFull = { summary: "not enough disk space", message: "120 MiB are free.", fix: "Free some disk space" };
const inMinutes = (n) => new Date(NOW + n * 60_000).toISOString();

test("an update Stage retries says when and asks for nothing", () => {
  const retry = { at: inMinutes(4), attempt: 2, attempts: 6 };
  const problem = { summary: "couldn't download from GitHub", message: "Cannot reach GitHub." };
  const m = { status: "online", label: "desk", build: devBuild, update: upd({ policy: "auto", last: updateRun("failed"), problem, retry }) };
  const v = updateView(m, NOW);
  assert.equal(v.line, "Couldn't download from GitHub. Trying again in 4 minutes.");
  assert.deepEqual([v.tone, v.canUpdate], ["idle", true]);
  assert.equal(updateRetry(m, NOW).detail, "Try 2 of 6. desk keeps running its version until then.");
  assert.equal(updateRetry(m, NOW + 3.5 * 60_000).when, "Trying again in 1 minute.");
  assert.equal(updateRetry(m, NOW + 5 * 60_000).when, "Trying again now.");
  assert.deepEqual([updateProblem(m), updateNeedsUser(m), rowUpdateAction(m)], [null, null, null]);
  assert.equal(updateRetry({ ...m, status: "offline" }, NOW), null);
});

test("a stuck update needs the user under Auto or once it was tried, and points at its fix", () => {
  const m = (update, build = {}) => ({ status: "online", label: "desk", build: { ...devBuild, updatable: false, ...build }, update: upd({ problem: diskFull, ...update }) });
  assert.equal(updateNeedsUser(m({ policy: "auto" })), diskFull);
  assert.equal(rowUpdateAction(m({ policy: "auto" })), "fix");
  // Nobody asked for this update: its settings explain, nothing calls for attention.
  assert.deepEqual([updateNeedsUser(m({ policy: "notify" })), updateProblem(m({ policy: "notify" }))], [null, diskFull]);
  assert.equal(updateNeedsUser(m({ policy: "notify", last: updateRun("failed") }, { updatable: true })), diskFull);
  // A retry the user started replaces the problem.
  assert.equal(updateProblem(m({ policy: "auto", last: updateRun("running") })), null);
});

test("a problem's fix leads into its command", () => {
  assert.deepEqual(problemText({ summary: "mise is missing", message: "Needs mise.", fix: "Install mise with", command: "curl x | sh" }),
    { title: "Mise is missing", message: "Needs mise.", fix: "Install mise with:" });
  assert.equal(problemText(diskFull).fix, "Free some disk space.");
  assert.equal(problemText({ summary: "a", message: "b" }).fix, null);
});

test("update view: a running update hides the actions; a failed run of the target is named", () => {
  const running = updateView({ update: upd({ last: { target: SHA, state: "running", startedAt: "", exit: 0, channel: "dev" } }), build: devBuild });
  assert.equal(running.line, "Updating to 111111111111…");
  assert.equal(running.tone, "run");
  assert.equal(running.canUpdate || running.canPick, false);
  const failed = updateView({ update: upd({ last: { target: SHA, state: "rolled_back", message: "did not start", startedAt: "", exit: 12, channel: "dev" } }), build: devBuild });
  assert.equal(failed.line, "Behind the main machine (111111111111). Last update rolled back: did not start");
  assert.equal(failed.canUpdate, true);
  // A failed run of another target is old news.
  const other = updateView({ update: upd({ last: { target: "3".repeat(40), state: "failed", startedAt: "", exit: 1, channel: "dev" } }), build: devBuild });
  assert.equal(other.line, "Behind the main machine (111111111111)");
});

test("update view: an offline worker's check waits for it, without repeating that it is offline", () => {
  const v = updateView({ update: upd({ status: "unknown", target: null, reason: "The machine is offline." }), build: null, status: "offline", label: "travelbook" });
  assert.deepEqual([v.line, v.tone, v.canUpdate], ["Checks when travelbook is back.", "idle", false]);
  // A running update still reads as running.
  const running = updateView({ update: upd({ last: { target: SHA, state: "running", startedAt: "", exit: 0, channel: "dev" } }), build: devBuild, status: "offline", label: "travelbook" });
  assert.equal(running.tone, "run");
});

test("update view: other statuses read the server's reason", () => {
  assert.equal(updateView({ update: upd({ status: "up_to_date" }), build: devBuild }).tone, "ok");
  const unknown = updateView({ update: upd({ status: "unknown", target: null, reason: "The machine is offline." }), build: null });
  assert.equal(unknown.line, "The machine is offline.");
  assert.equal(unknown.canUpdate, false);
  assert.equal(updateView({ update: upd({ status: "ahead", reason: "" }), build: devBuild }).line, "Newer than the main machine");
});

test("refs and target hints", () => {
  assert.equal(shortRef(SHA), "111111111111");
  assert.equal(shortRef("0.4.1"), "0.4.1");
  assert.match(targetHint("dev"), /40-hex commit/);
  assert.match(targetHint("stable"), /X\.Y\.Z/);
});

test("an offline worker's guide starts its service with the CLI it reported", () => {
  const travelbook = { ...desk, label: "travelbook", os: "linux", cli: "stage-dev", cliInferred: false };
  const guide = offlineGuide(travelbook, NOW);
  assert.equal(guide.start, "stage-dev worker service start");
  assert.equal(guide.startLead, "If its worker stopped, start it on travelbook:");
  assert.deepEqual(guide.more.map((c) => c.command), [
    "stage-dev worker service status",
    "stage-dev worker service logs",
    "stage-dev worker run",
    "stage-dev worker service linger on",
  ]);
  assert.match(guide.reach, /can't reach the main machine\. It reconnects on its own\.$/);
  assert.equal(guide.caveat, null);
});

test("a recently offline worker reads as likely off: calm lead, start command folded under Not coming back?", () => {
  const guide = offlineGuide({ ...desk, label: "travelbook", cli: "stage", cliInferred: false }, NOW);
  assert.equal(guide.kind, "away");
  assert.equal(guide.lead, "New work for travelbook waits in the backlog and starts when it is back.");
  assert.deepEqual([guide.folded, guide.toggle, guide.open, guide.offerRemove], [true, "Not coming back?", false, false]);
});

test("a worker offline 3 days shows the start command, keeps checks closed and offers Remove", () => {
  const guide = offlineGuide({ ...desk, label: "travelbook", lastSeenAt: ago(4 * 86_400_000 + 60_000), cli: "stage", cliInferred: false }, NOW);
  assert.equal(guide.kind, "stale");
  assert.equal(guide.lead, "travelbook hasn't connected in 4 days. If it should be on, start its worker there:");
  assert.deepEqual([guide.folded, guide.toggle, guide.open, guide.offerRemove], [false, "Still offline?", false, true]);
});

test("the offline guide opens for a worker that never connected, flags a guessed CLI and skips linger off Linux", () => {
  const mac = { ...desk, lastSeenAt: null, os: "macos", cli: "stage", cliInferred: true };
  const guide = offlineGuide(mac, NOW);
  assert.equal(guide.kind, "never");
  assert.equal(guide.lead, "desk joined but its worker never connected. Start it on desk:");
  assert.deepEqual([guide.folded, guide.toggle, guide.open, guide.offerRemove], [false, "Still offline?", true, false]);
  // Joined (lastSeenAt set) but never connected: no OS reported yet.
  assert.equal(offlineGuide({ ...desk, os: null, cli: "stage", cliInferred: true }, NOW).open, true);
  assert.match(guide.caveat, /^Assumes Stage's CLI is stage on desk\./);
  assert.equal(guide.more.some((c) => c.command.includes("linger")), false);
  // An OS never reported may be Linux: linger stays.
  assert.equal(offlineGuide({ ...mac, os: null }).more.some((c) => c.command.includes("linger")), true);
});

test("only an offline worker has an offline guide", () => {
  const base = { cli: "stage", cliInferred: false, os: "linux" };
  assert.equal(offlineGuide({ ...local, ...base }), null);
  assert.equal(offlineGuide({ ...desk, ...base, status: "online" }), null);
  assert.equal(offlineGuide({ ...desk, ...base, status: "needs_update" }), null);
  assert.notEqual(offlineGuide({ ...desk, ...base }), null);
});

test("pairing steps install the pinned worker when the server gives one, then start it", () => {
  const install = "curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install-worker.sh | sh -s -- --version 1.4.0";
  assert.deepEqual(pairingSteps({ cli: "stage", install }), {
    install,
    start: "stage worker service start",
    linger: "stage worker service linger on",
  });
  assert.equal(pairingSteps({ cli: "stage-dev", install: "" }).install, null);
  assert.equal(pairingSteps({ cli: "stage-dev", install: "" }).start, "stage-dev worker service start");
});

test("Teams pairing: the sheet names the team, and a code the server no longer knows here reads as unusable, never another team's", () => {
  assert.equal(pairingTeamHint("Red"), "It joins Red as yours, private until you share it. A computer already paired with another team joins again as a separate machine: run each team's worker under its own OS account.");
  assert.equal(pairingEndedText(false, "Red"), "The link was not used in time. Create a new link to try again.");
  assert.equal(pairingEndedText(true, "Red"), "This link no longer works in Red: it was revoked, expired, or created in another team. Create a new link to try again.");
  assert.equal(pairingEndedText(true, null), "This link no longer works: it was revoked or expired. Create a new link to try again.", "personal mode names no team");
  // A 404 on the status poll (revoked, pruned, or another team's code) ends waiting at once.
  assert.equal(pairingPhase({ state: "expired" }, "2026-11-22T10:05:00Z", NOW), "expired");
});

test("Teams: a connection-only machine (filled-in minimal view) has no update line, offline guide or setup", async () => {
  const { fullMachine, connectionOnly, ownsMachine, configuresMachine } = await import("../src/lib/sharing.ts");
  const m = fullMachine({ id: 4, label: "studio", kind: "remote", online: false, status: "offline", connections: [],
    access: { use: false, addConnections: false, share: false, sources: [] } });
  assert.equal(updateView(m), null, "no update state reaches a recipient");
  assert.deepEqual([connectionOnly(m), ownsMachine(m), configuresMachine(m)], [true, false, false]);
  assert.equal(m.lastSeenAt, null);
});

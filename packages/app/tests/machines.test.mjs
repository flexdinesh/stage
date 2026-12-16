import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import {
  LOCAL_MACHINE_ID,
  MACHINE_COLORS,
  MACHINE_ICONS,
  MACHINE_ICON_LABEL,
  connectionOptions,
  countdown,
  machineColorClass,
  machineIcon,
  machineKey,
  machineSetupAlert,
  machineSetupState,
  machinePresence,
  STALE_AFTER_MS,
  osLabel,
  removedMachineOption,
  machineTag,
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
  updateView,
  withMachine,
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

test("countdown is m:ss and stops at 0:00", () => {
  assert.equal(countdown("2026-11-22T10:10:00Z", NOW), "10:00");
  assert.equal(countdown("2026-11-22T10:00:59.200Z", NOW), "1:00");
  assert.equal(countdown("2026-11-22T10:00:05Z", NOW), "0:05");
  assert.equal(countdown("2026-11-22T09:59:00Z", NOW), "0:00");
  assert.equal(countdown("not a date", NOW), "0:00");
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

test("machine tag only with more than one machine", () => {
  assert.equal(machineTag([local], 1), undefined);
  assert.equal(machineTag([local, desk], 2), "desk");
  assert.equal(machineTag([local, desk], 9), undefined);
  assert.equal(withMachine("T3", undefined), "T3");
  assert.equal(withMachine("T3", "desk"), "T3 · desk");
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
const devBuild = { identity: "stage-dev", version: "0.0.0-dev.g222222222222", commit: "2".repeat(40), channel: "dev", mode: "headless", updatable: true };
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
  const v = updateView({ update: upd({ status: "unknown", target: null, reason: "The machine is offline." }), build: null, status: "offline", label: "airbox" });
  assert.deepEqual([v.line, v.tone, v.canUpdate], ["Checks when airbox is back.", "idle", false]);
  // A running update still reads as running.
  const running = updateView({ update: upd({ last: { target: SHA, state: "running", startedAt: "", exit: 0, channel: "dev" } }), build: devBuild, status: "offline", label: "airbox" });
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

test("OS label names each OS and says when it is unknown", () => {
  assert.equal(osLabel("macos"), "macOS");
  assert.equal(osLabel("linux"), "Linux");
  assert.equal(osLabel("other"), "Other OS");
  assert.equal(osLabel(null), "OS unknown");
  assert.equal(osLabel(""), "OS unknown");
  assert.equal(osLabel("linux", "arch"), "Arch Linux");
  assert.equal(osLabel("linux", "ubuntu"), "Ubuntu");
  assert.equal(osLabel("linux", "fedora"), "Linux", "a distribution without an icon");
  assert.equal(osLabel("macos", "arch"), "macOS");
});

test("machine icon: the server's choice, an older server's form factor, else the monitor", () => {
  for (const icon of MACHINE_ICONS.flat().filter((i) => i !== "auto")) {
    assert.equal(machineIcon({ icon, formFactor: "laptop" }), icon);
    assert.ok(MACHINE_ICON_LABEL[icon], `${icon} has words`);
  }
  assert.equal(machineIcon({ formFactor: "server" }), "server", "an older server sends no icon");
  assert.equal(machineIcon({ icon: null, formFactor: null }), null);
  assert.equal(machineIcon({ icon: "fedora" }), null, "a newer server's icon this app does not know");
  assert.equal(machineIcon({ icon: "fedora", formFactor: "laptop" }), "laptop");
  assert.equal(machineIcon(undefined), null);
});

test("removed machine option shows its OS and last contact", () => {
  const seen = removedMachineOption({ id: 7, label: "mac-mini", os: "macos", lastSeenAt: new Date(NOW - 3 * 86_400_000).toISOString(), removedAt: new Date(NOW).toISOString() }, NOW);
  assert.deepEqual(seen, { value: "7", label: "mac-mini", detail: "macOS · last seen 3d ago" });
  const never = removedMachineOption({ id: 8, label: "box", os: "", lastSeenAt: null, removedAt: new Date(NOW).toISOString() }, NOW);
  assert.equal(never.detail, "OS unknown · never seen");
});

test("an offline worker's guide starts its service with the CLI it reported", () => {
  const airbox = { ...desk, label: "airbox", os: "linux", cli: "stage-dev", cliInferred: false };
  const guide = offlineGuide(airbox, NOW);
  assert.equal(guide.start, "stage-dev worker service start");
  assert.equal(guide.startLead, "If its worker stopped, start it on airbox:");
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
  const guide = offlineGuide({ ...desk, label: "airbox", cli: "stage", cliInferred: false }, NOW);
  assert.equal(guide.kind, "away");
  assert.equal(guide.lead, "New work for airbox waits in the backlog and starts when it is back.");
  assert.deepEqual([guide.folded, guide.toggle, guide.open, guide.offerRemove], [true, "Not coming back?", false, false]);
});

test("a worker offline 3 days shows the start command, keeps checks closed and offers Remove", () => {
  const guide = offlineGuide({ ...desk, label: "airbox", lastSeenAt: ago(4 * 86_400_000 + 60_000), cli: "stage", cliInferred: false }, NOW);
  assert.equal(guide.kind, "stale");
  assert.equal(guide.lead, "airbox hasn't connected in 4 days. If it should be on, start its worker there:");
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
  const install = "curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/install.sh | sh -s -- --headless --no-service --version 0.1.15";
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

const luminance = (hex) => {
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (a, b) => {
  const [hi, lo] = [luminance(a), luminance(b)].toSorted((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
};

test("machine colors: every preset has its own values, and its edge reads at 3:1 on every ground in both themes", () => {
  const css = readFileSync(new URL("../src/index.css", import.meta.url), "utf8");
  const grounds = { light: ["#ffffff", "#f6f7f9", "#f3f4f7"], dark: ["#1a1d23", "#1f2229", "#252830", "#282b34"] };
  for (const ground of [...grounds.light, ...grounds.dark]) assert.ok(css.includes(ground), `${ground} is still a ground`);
  const presets = MACHINE_COLORS.filter((c) => c !== "auto");
  assert.equal(new Set(presets).size, 12);
  const seen = new Set();
  for (const preset of presets) {
    const rule = new RegExp(`\\.${machineColorClass(preset)} \\{ color: light-dark\\((#\\w{6}), (#\\w{6})\\); --machine-fill: light-dark\\(#\\w{6}, #\\w{6}\\); \\}`).exec(css);
    assert.ok(rule, `${preset} has a rule`);
    const [, light, dark] = rule;
    seen.add(light).add(dark);
    for (const g of grounds.light) assert.ok(contrast(light, g) >= 3, `${preset} light on ${g}`);
    for (const g of grounds.dark) assert.ok(contrast(dark, g) >= 3, `${preset} dark on ${g}`);
  }
  assert.equal(seen.size, 24);
});

test("machine colors: a preset this app does not know draws the icon in the text color", () => {
  assert.equal(machineColorClass("teal"), undefined);
  assert.equal(machineColorClass(undefined), undefined);
});

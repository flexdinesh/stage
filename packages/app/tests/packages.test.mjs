// Packages of a machine: a link from a command's output opens only on the declared site, and a command that runs already is
// found again, so nobody starts it twice. The machine's answer decides, not the exit code.
import assert from "node:assert/strict";
import { test } from "node:test";
import { lastEnded, packageRun, packageStep, packageView, runMissed, signInAsk, siteLink } from "../src/lib/packages.ts";

const at = "2026-01-01T10:00:00Z";
const now = Date.parse(at) + 60_000;
const installer = "curl -fsSL https://acme.test/install.sh | sh";
const pkg = (state, extra) => ({
  id: "acme", name: "Acme", maker: "Acme", kind: "acme", note: "", state, problem: "", path: "", version: "",
  steps: { install: { command: installer }, update: state === "missing" ? null : { command: installer }, start: null,
    signIn: { command: state === "missing" ? "" : "/home/user/.local/bin/acme login", how: "device", host: "acme.test", code: "\\b[A-Z0-9]{4}-[A-Z0-9]{4}\\b" } },
  ...extra,
});
const ended = (p, state) => packageRun(p, [command(installer, state)], now);
const command = (line, state, extra) => ({
  id: "c1", taskId: null, machineId: 2, command: line, root: false, user: "user", dir: "/home/user", reason: "", state, rejected: false, offline: false,
  overtime: false, prompt: null, output: "", exitCode: null, createdAt: at, expiresAt: at, startedAt: at, endedAt: state === "running" ? null : at, ...extra,
});

test("only an https link to the declared site, or below it, opens from the output", () => {
  for (const ok of ["https://acme.test/device", "https://auth.acme.test/x?a=1", "https://acme.test/device."]) assert.ok(siteLink(ok, "acme.test"), ok);
  for (const bad of [
    "http://acme.test/device", "https://acme.test.example.com/", "https://notacme.test/", "https://acme.test@example.com/", "https://user@acme.test/",
    "https://acme.test:8443/", "https://example.com/?next=https://acme.test/", "javascript:alert(1)", "https://",
  ]) assert.equal(siteLink(bad, "acme.test"), null, bad);
  assert.equal(siteLink("https://example.com/", ""), null);
});

test("a sign-in is recognized by its link and its code; anything else stays plain output", () => {
  const { signIn } = pkg("signed_out").steps;
  const printed = "Open https://acme.test/device?id=AAAA-AAAA and enter 7C2D-4F19\n";
  assert.deepEqual(signInAsk(signIn, printed), { link: "https://acme.test/device?id=AAAA-AAAA", code: "7C2D-4F19" });
  assert.equal(signInAsk(signIn, printed.replace("acme.test", "example.com")), null);
  assert.equal(signInAsk(signIn, "Open https://acme.test/device\n"), null);
  assert.equal(signInAsk({ ...signIn, code: "(" }, printed), null);
  assert.deepEqual(signInAsk({ ...signIn, how: "paste", code: "" }, printed), { link: "https://acme.test/device?id=AAAA-AAAA", code: null });
});

test("an open command of the person is its step running, whatever ended after it started", () => {
  const p = pkg("missing");
  const run = packageRun(p, [command(installer, "failed", { id: "c2" }), command(installer, "running")], now);
  assert.equal(run?.command.id, "c1");
  assert.equal(packageStep(p, run, false, null), "install");
  assert.equal(packageView(p, run, { connected: false, checking: false }).text, "installing");
  // Another command, a task's, or one as root is not the step. Nor is a typed blank the sign-in of a missing package.
  for (const other of [command("ls", "running"), command(installer, "running", { taskId: 7 }), command(installer, "running", { root: true }), command("", "running")]) assert.equal(packageRun(p, [other], now), null);
});

test("what the machine has decides, not how the command ended", () => {
  const missing = pkg("missing");
  assert.equal(runMissed(missing, ended(missing, "succeeded")), true);
  assert.equal(packageView(missing, ended(missing, "succeeded"), { connected: false, checking: false }).text, "not found");
  assert.equal(packageView(missing, ended(missing, "succeeded"), { connected: false, checking: true }).text, "checking");
  const found = pkg("signed_out");
  assert.equal(packageView(found, ended(found, "failed"), { connected: false, checking: false }).text, "not signed in");
  // A custom command path: connected, though the check finds nothing.
  assert.equal(packageView(missing, null, { connected: true, checking: false }).text, "connected");
  assert.equal(packageStep(missing, null, true, null), null);
});

test("the command that ended last is by its end, not its start", () => {
  const late = command(installer, "failed", { id: "late", endedAt: "2026-01-01T10:00:02.5Z" });
  assert.equal(lastEnded([command("ls", "succeeded", { endedAt: "2026-01-01T10:00:02Z" }), late, command("ls", "running")])?.id, "late");
  assert.equal(lastEnded([command("ls", "running")]), null);
});

test("a harness installed elsewhere can go straight to Connect", () => {
  for (const state of ["missing", "stopped", "signed_out", "unknown"]) assert.equal(packageStep(pkg(state), null, false, "connect"), "connect", state);
});

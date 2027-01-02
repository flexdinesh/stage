// Elevated commands: no password field where the connection would expose it, and a hidden question never gets a visible field.
import assert from "node:assert/strict";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { runnerImport } from "vite";
import { commandBy, commandOwn, commandShown } from "../src/lib/elevated.ts";

const { module } = await runnerImport(fileURLToPath(new URL("../src/components/ElevatedRun.tsx", import.meta.url)), { configFile: false });
const at = "2026-01-01T10:00:00Z";
const now = Date.parse(at) + 60_000;
const command = (extra) => ({
  id: "c1", taskId: 7, machineId: 2, command: "sudo apt install ripgrep", root: true, user: "user", dir: "/home/user", reason: "to search",
  state: "pending", rejected: false, offline: false, overtime: false, prompt: null, output: "", exitCode: null,
  createdAt: at, expiresAt: "2026-01-02T10:00:00Z", startedAt: null, endedAt: null, ...extra,
});
const actions = { busy: false, error: null, onRun() {}, onDeny() {}, onReply() {}, onStop() {} };
const html = (extra, answerable = true) => renderToStaticMarkup(createElement(module.ElevatedRunPanel, {
  command: command(extra), machine: { label: "devbox", look: undefined }, answerable, now, actions,
}));

const ask = (hidden) => html({ state: "asking", startedAt: at, prompt: { text: "Passphrase:", hidden, confirm: false } });

test("an approval takes the password only where the connection keeps it private", () => {
  assert.match(html({}), /type="password"/);
  const refused = html({}, false);
  assert.doesNotMatch(refused, /<input|Run once/);
  assert.match(refused, /HTTPS/);
});

test("a question for a secret gets a masked field and nothing to unmask it", () => {
  assert.match(ask(true), /type="password"/);
  assert.doesNotMatch(ask(true), /Show what I type/);
  assert.doesNotMatch(ask(false), /type="password"/);
});

test("an open command shows before a later one that ended; an old one is gone", () => {
  const ended = command({ id: "c2", state: "denied", endedAt: at });
  assert.equal(commandShown([ended, command({})], now)?.id, "c1");
  assert.equal(commandShown([ended], now)?.id, "c2");
  assert.equal(commandShown([ended], now + 2 * 3_600_000), null);
});

test("a machine's owner reads whose command it is, never \"You\" for someone else's", () => {
  const by = (extra) => commandBy(command({ taskId: null, ...extra }), 1);
  assert.equal(by({}), "You");
  assert.equal(by({ by: { userId: 1, displayName: "Sam" } }), "You");
  assert.equal(by({ by: { userId: 2, displayName: "Alex" } }), "Alex");
  assert.equal(by({ private: true }), "Private run");
  assert.equal(commandOwn(command({ private: true }), 1), false);
});

test("an approval names the command's machine, and says when that is not its task's", () => {
  const here = html({});
  assert.match(here, /Password for user on devbox/);
  assert.doesNotMatch(here, /another machine/);
  const there = renderToStaticMarkup(createElement(module.ElevatedRunPanel, {
    command: command({}), machine: { label: "devbox", look: undefined }, taskMachine: "studio", answerable: true, now, actions,
  }));
  assert.match(there, /Password for user on devbox/);
  assert.match(there, /another machine\. The task runs on <bdi>studio/);
});

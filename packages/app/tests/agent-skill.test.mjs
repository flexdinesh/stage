// Agents in Settings: which machines ask for the user, and which stay out of the list.
import assert from "node:assert/strict";
import { test } from "node:test";
import { skillRow } from "../src/lib/agentSkill.ts";

const machine = (skill, extra = {}) => ({ online: true, status: "online", skill, ...extra });
const place = (status, problem) => ({ dir: "~/.claude/skills/stage", agents: ["claude"], status, ...(problem === undefined ? {} : { problem }) });

const tone = (status) => skillRow(machine({ status, places: [] }))?.tone;

test("only an edited skill and a failed install ask for the user", () => {
  assert.deepEqual(["edited", "failed"].map(tone), ["need", "need"]);
  assert.deepEqual(["removed", "none", "worker_outdated"].map(tone), ["idle", "idle", "idle"]);
  assert.equal(tone("current"), "ok");
});

test("a failed install says why, and for which agents", () => {
  const row = skillRow(machine({ status: "failed", places: [place("current"), place("failed", { summary: "no permission to write", message: "…" })] }));
  assert.equal(row?.detail, "no permission to write");
  assert.deepEqual(row?.agents, ["claude", "claude"]);
});

test("a machine whose Stage manages no skill is left out; an offline one is not", () => {
  assert.equal(skillRow(machine(null)), null);
  assert.equal(skillRow(machine(undefined)), null);
  assert.equal(skillRow(machine(null, { online: false, status: "offline" }))?.state, "offline");
});

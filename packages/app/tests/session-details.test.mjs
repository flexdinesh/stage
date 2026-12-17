import assert from "node:assert/strict";
import { test } from "node:test";
import { launchChoices } from "../src/lib/capabilities.ts";
import { sessionDetails } from "../src/lib/sessionDetails.ts";
import { usageRows } from "../src/lib/usage.ts";

const fact = (id, label, value, more = {}) => ({ id, label, value, ...more });
const shown = (details) => details.map((d) => [d.label, d.value, ...(d.chosen ? ["chosen"] : [])]);

test("session details keep the harness's words and put where it works after how it runs", () => {
  const details = sessionDetails({
    facts: [
      fact("provider", "Provider", "Codex"),
      fact("model", "Model", "gpt-6.2-sol"),
      fact("permission", "Runtime mode", "full-access"),
      fact("runs", "Runs", "3"),
      fact("pullRequest1", "Pull request", "dee/octo#212 open", { link: "https://github.com/dee/octo/pull/212" }),
    ],
    reported: { branch: "main", directory: "/src/octo", model: '["codex","gpt-6.2-sol"]', permission: "full-access" },
    choices: [
      { id: "model", label: "Model", value: "GPT" },
      { id: "reasoningEffort", label: "Reasoning effort", value: "high" },
      { id: "branch", label: "Branch", value: "requested" },
    ],
  });
  assert.deepEqual(shown(details), [
    ["Provider", "Codex"],
    ["Model", "gpt-6.2-sol"],
    ["Runtime mode", "full-access"],
    ["Reasoning effort", "high", "chosen"],
    ["Branch", "main"],
    ["Directory", "/src/octo"],
    ["Runs", "3"],
    ["Pull request", "dee/octo#212 open"],
  ]);
  assert.equal(details.at(-1).link, "https://github.com/dee/octo/pull/212");
});

test("a session without facts falls back to the settings its harness reported", () => {
  assert.deepEqual(shown(sessionDetails({
    reported: { model: '["claudeAgent","claude-opus-5-5"]', permission: "auto", mode: "build", branch: "main" },
    modeLabel: "Agent",
  })), [["Model", "claude-opus-5-5"], ["Permission", "auto"], ["Agent", "build"], ["Branch", "main"]]);
  assert.deepEqual(sessionDetails({}), []);
});

test("launch choices carry the IDs that facts replace", () => {
  const config = { model: "m", options: [{ id: "effort", value: "high" }], permission: "auto", mode: "plan" };
  assert.deepEqual(launchChoices(config, undefined).map((c) => c.id), ["model", "effort", "permission", "mode"]);
});

test("usage leaves out a turn count the harness does not keep", () => {
  const usage = { turns: 0, inputTokens: 10, cacheReadTokens: 0, cacheWriteTokens: 0, outputTokens: 5, workingMs: 0, costUsd: null };
  assert.deepEqual(usageRows(usage).map((row) => row.label), ["Input tokens", "Output tokens"]);
});

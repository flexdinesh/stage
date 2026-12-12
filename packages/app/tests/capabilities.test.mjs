import { test } from "node:test";
import assert from "node:assert/strict";
import { OPERATION_LABELS, capabilityLines, configParts, launchParts, modelEffortSummary, optionsFor, prefillConfig, configChosen, runSummary, runTitle } from "../src/lib/capabilities.ts";

test("tree card model and effort distinguish a saved choice from an inherited default", () => {
  const caps = {
    models: [{ id: "m1", label: "Model One", options: [{ id: "effort", label: "Reasoning effort", values: ["medium"], valueLabels: { medium: "Medium" }, default: "medium" }] }],
  };
  const config = { model: "m1", options: [{ id: "worktree", value: true }], permission: "full", mode: "plan" };
  assert.deepEqual(modelEffortSummary(config, caps), {
    model: "Model One", effort: null, detail: "Model: Model One · Reasoning effort: Medium (default)",
  });
  assert.deepEqual(modelEffortSummary({ ...config, options: [{ id: "effort", value: "medium" }] }, caps), {
    model: "Model One", effort: "Medium", detail: "Model: Model One · Reasoning effort: Medium",
  });
  assert.deepEqual(modelEffortSummary({ ...config, model: "" }, caps), {
    model: null, effort: null, detail: "Model: Harness default · Effort: Harness default",
  });
});

test("tree card model and effort work with harness-wide choices and unavailable capabilities", () => {
  const config = { model: "", options: [{ id: "effort", value: "xhigh" }], permission: "", mode: "" };
  assert.deepEqual(modelEffortSummary(config, { options: [{ id: "effort", label: "Effort", values: ["xhigh"], valueLabels: { xhigh: "Extra high" } }] }), {
    model: null, effort: "Extra high", detail: "Model: Harness default · Effort: Extra high",
  });
  assert.deepEqual(modelEffortSummary({ ...config, model: '["provider","model"]', options: [{ id: "variant", value: "high" }] }, undefined), {
    model: "model", effort: "high", detail: "Model: model · Variant: high",
  });
  assert.deepEqual(modelEffortSummary(null, undefined), {
    model: null, effort: null, detail: "Model: Harness default · Effort: Harness default",
  });
});

test("config parts: the launch parts, led by the harness default when no model was chosen", () => {
  const caps = {
    models: [{ id: "m1", label: "Model One", group: "", available: true, options: [{ id: "effort", label: "Reasoning effort", values: ["low", "high"], default: "low" }], permissions: null }],
    permissions: [{ id: "full", label: "Full access", available: true }],
    modes: null,
  };
  assert.deepEqual(configParts({ model: "m1", options: [{ id: "effort", value: "high" }], permission: "full", mode: "" }, caps), [
    { label: "Model", value: "Model One" },
    { label: "Reasoning effort", value: "high" },
    { label: "Permission", value: "Full access" },
  ]);
  assert.deepEqual(configParts({ model: "", options: [], permission: "full", mode: "" }, caps), [
    { label: "Model", value: "Harness default" },
    { label: "Permission", value: "Full access" },
  ]);
  assert.deepEqual(configParts(null, caps), [{ label: "Model", value: "Harness default" }]);
  assert.deepEqual(configParts(undefined, undefined), [{ label: "Model", value: "Harness default" }]);
});

test("run summary: short values in launch order, a muted default model, the whole config for hover", () => {
  const caps = {
    models: [{ id: "m1", label: "Model One", group: "", available: true, options: [{ id: "effort", label: "Reasoning effort", values: ["low", "high"], valueLabels: { high: "High" }, default: "low" }], permissions: null }],
    options: [{ id: "worktree", kind: "boolean", label: "Worktree", values: [true, false], default: false }],
    permissions: [{ id: "full", label: "Full access", available: true }],
    modes: [{ id: "plan", label: "Plan", available: true }],
    modeLabel: "Agent",
  };
  const config = { model: "m1", options: [{ id: "effort", value: "high" }, { id: "worktree", value: true }], permission: "full", mode: "plan" };
  assert.deepEqual(runSummary(config, caps), {
    values: ["Model One", "Worktree on", "High", "Full access", "Plan"],
    defaultModel: false,
    detail: "Model: Model One · Worktree: On · Reasoning effort: High · Permission: Full access · Agent: Plan",
  });
  // A default choice is no choice; the harness's default model leads, muted, and the tooltip says so.
  assert.deepEqual(runSummary({ model: "m1", options: [{ id: "effort", value: "low" }], permission: "", mode: "" }, caps).values, ["Model One"]);
  assert.deepEqual(runSummary({ model: "", options: [], permission: "full", mode: "" }, caps), {
    values: ["Full access"],
    defaultModel: true,
    detail: "Model: Harness default · Permission: Full access",
  });
  assert.deepEqual(runSummary(null, caps), { values: [], defaultModel: true, detail: "Model: Harness default" });
});

test("run summary: raw ids before capabilities answer", () => {
  const config = { model: '["anthropic","claude-opus-5-5"]', options: [{ id: "effort", value: "max" }], permission: "", mode: "" };
  assert.deepEqual(runSummary(config, undefined), {
    values: ["claude-opus-5-5", "max"],
    defaultModel: false,
    detail: "Model: claude-opus-5-5 · effort: max",
  });
});

test("options are the harness-wide ones, then the model's own", () => {
  const sandbox = { id: "sandbox", values: ["read-only", "workspace"] };
  const effort = { id: "effort", values: ["low", "high"] };
  assert.deepEqual(optionsFor({ options: [sandbox] }, { options: [effort] }), [sandbox, effort]);
  assert.deepEqual(optionsFor({ options: [sandbox] }, undefined), [sandbox]);
  assert.deepEqual(optionsFor({}, { options: null }), []);
  assert.deepEqual(optionsFor(undefined, { options: [effort] }), [effort]);
});

test("prefill is the connection's pin: model and options, never mode or permission", () => {
  assert.equal(prefillConfig(undefined), undefined);
  assert.equal(prefillConfig({ newTaskConfig: null }), undefined);
  const pin = { model: '["claude","haiku"]', options: [{ id: "effort", value: "high" }], permission: "auto", mode: "plan" };
  assert.deepEqual(prefillConfig({ newTaskConfig: pin }), { model: pin.model, options: pin.options, permission: "", mode: "" });
});

test("capability lines: declared operations in Stage's order and words, with the harness's reason when unavailable", () => {
  const lines = capabilityLines({
    send: { available: false, reason: "Sessions take follow-ups in their own client." },
    launch: { available: true },
    images: { available: false },
    stop: { available: true, reason: "ignored while available" },
    sessionRename: { available: false, reason: "Claude Code has no rename interface." },
    activity: { available: false, reason: "Recent activity is in the harness." },
    queue: { available: true },
    queueManage: { available: true },
    queueEdit: { available: true },
    queueReorder: { available: false, reason: "OpenCode delivers queued messages in the order they were sent." },
    steer: { available: false, reason: "Steer in the harness." },
  });
  assert.deepEqual(lines, [
    { op: "launch", label: OPERATION_LABELS.launch, available: true, reason: null },
    { op: "stop", label: OPERATION_LABELS.stop, available: true, reason: null },
    { op: "images", label: OPERATION_LABELS.images, available: false, reason: null },
    { op: "send", label: OPERATION_LABELS.send, available: false, reason: "Sessions take follow-ups in their own client." },
    { op: "steer", label: "Steer running sessions", available: false, reason: "Steer in the harness." },
    { op: "queue", label: "Queue messages", available: true, reason: null },
    { op: "queueManage", label: "Manage queued messages", available: true, reason: null },
    { op: "queueEdit", label: "Edit queued messages", available: true, reason: null },
    { op: "queueReorder", label: "Reorder queued messages", available: false, reason: "OpenCode delivers queued messages in the order they were sent." },
    { op: "activity", label: "Recent activity", available: false, reason: "Recent activity is in the harness." },
    { op: "sessionRename", label: "Rename sessions with the task title", available: false, reason: "Claude Code has no rename interface." },
  ]);
  assert.deepEqual(capabilityLines({}), []);
});

test("launch parts show labelled choices and explicit boolean overrides in declaration order", () => {
  const caps = {
    models: [{ id: "m1", label: "Model One", available: true, options: [{ id: "effort", label: "Reasoning effort", kind: "choice", values: ["low", "high"], valueLabels: { high: "High effort" }, default: "low" }] }],
    options: [{ id: "fast", label: "Fast mode", kind: "boolean", values: [true, false], default: false }],
    permissions: [{ id: "full", label: "Full access", available: true }],
    modes: [{ id: "plan", label: "Plan", available: true }],
    modeLabel: "Agent mode",
  };
  const config = { model: "m1", options: [{ id: "effort", value: "high" }, { id: "fast", value: true }, { id: "extra", value: "x" }], permission: "full", mode: "plan" };
  assert.deepEqual(launchParts(config, caps), [
    { label: "Model", value: "Model One" },
    { label: "Fast mode", value: "On" },
    { label: "Reasoning effort", value: "High effort" },
    { label: "extra", value: "x" },
    { label: "Permission", value: "Full access" },
    { label: "Agent mode", value: "Plan" },
  ]);
  const defaults = { model: "m1", options: [{ id: "effort", value: "low" }, { id: "fast", value: false }], permission: "", mode: "" };
  assert.deepEqual(launchParts(defaults, caps), [
    { label: "Model", value: "Model One" },
    { label: "Fast mode", value: "Off" },
  ], "an explicit Off survives even when Off is the harness default");
  assert.deepEqual(launchParts({ model: "", options: [], permission: "", mode: "" }, caps), []);
  assert.deepEqual(launchParts(null, caps), []);
  assert.deepEqual(launchParts({ model: "custom", options: null, permission: "", mode: "" }, caps), [
    { label: "Model", value: "custom" },
  ]);
  assert.deepEqual(launchParts({ model: "gone", options: [], permission: "auto", mode: "" }, undefined), [
    { label: "Model", value: "gone" },
    { label: "Permission", value: "auto" },
  ], "without capabilities: the saved ids");
});

test("runTitle names the harness, its connection when given, the run detail, then the machine", () => {
  assert.equal(runTitle({ harness: "T3 Code" }), "T3 Code");
  assert.equal(runTitle({ harness: "T3 Code", machine: "studio" }), "T3 Code on studio");
  assert.equal(
    runTitle({ harness: "Claude Code", detail: "Model: Opus 5.5 · Reasoning effort: High", machine: "studio" }),
    "Claude Code · Model: Opus 5.5 · Reasoning effort: High on studio",
  );
  assert.equal(runTitle({ harness: "T3 Code", connection: "work", detail: "Model: Harness default" }), "T3 Code 'work' · Model: Harness default");
});

test("configChosen: only a config with a model, option, permission or mode has labels to read", () => {
  assert.equal(configChosen(null), false);
  assert.equal(configChosen(undefined), false);
  assert.equal(configChosen({ model: "", options: [], permission: "", mode: "" }), false);
  assert.equal(configChosen({ model: "m1", options: [], permission: "", mode: "" }), true);
  assert.equal(configChosen({ model: "", options: [{ id: "effort", value: "low" }], permission: "", mode: "" }), true);
  assert.equal(configChosen({ model: "", options: [], permission: "full", mode: "" }), true);
});

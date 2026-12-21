import { test } from "node:test";
import assert from "node:assert/strict";
import {
  anyDeclaration,
  choiceField,
  fitToModel,
  groupOptions,
  incompatibleSettings,
  optionAccepts,
  optionApplies,
  optionKind,
  optionLabel,
  optionNote,
  optionPick,
  optionShown,
  optionUnavailable,
  optionValue,
  optionValueLabel,
  setOption,
  shownOptions,
} from "../src/lib/options.ts";
import { offeredDefaults, runSummary } from "../src/lib/capabilities.ts";

// A harness that declares a worktree with a base ref and branch, as T3 does; HarnessFields renders them by kind.
const worktree = { id: "worktree", kind: "boolean", label: "New worktree", values: [true, false], default: false };
const baseRef = { id: "baseRef", kind: "text", label: "Base ref", values: [], default: null, dependsOn: { option: "worktree", value: true } };
const branch = { id: "branch", kind: "text", label: "Branch", values: [], dependsOn: { option: "worktree", value: true } };
const effort = { id: "effort", kind: "choice", label: "Effort", values: ["low", "high"] };
const all = [worktree, baseRef, branch, effort];
const config = (options, model = "m") => ({ model, options, permission: "", mode: "" });

test("only an explicitly empty model catalog offers recovery with the harness default", () => {
  const reason = "No enabled models.";
  assert.equal(choiceField([], ""), null);
  const field = choiceField([], "", reason);
  assert.equal(field.hint, reason);
  assert.equal(field.retryable, true);
  assert.deepEqual(field.options, [{ value: "", label: "Harness default" }]);
  assert.deepEqual(incompatibleSettings(config([], ""), { models: null, modelListEmptyReason: reason }), []);
});

test("a Stage default leads the model picker beside the harness default", () => {
  const models = [{ id: "m1", label: "Model One", group: "provider", available: true }];
  const field = choiceField(models, "m1", undefined, { label: "Stage default", tag: "Model One" });
  assert.deepEqual(field.options[0], { value: "__stage_default__", label: "Stage default", tag: "Model One" });
  assert.deepEqual(field.options[1], { value: "", label: "Harness default" });
  assert.equal(choiceField(models, "m1").options[0].value, "");
});

test("an empty catalog keeps the saved model and variant until they can be checked again", () => {
  const saved = config([{ id: "variant", value: "high" }], "provider/m");
  const missing = choiceField([], saved.model, "No enabled models.");
  assert.deepEqual(missing.options[1], { value: saved.model, label: "provider/m (unavailable)", disabled: true });
  assert.deepEqual(incompatibleSettings(saved, { models: null }), ["model", "variant"]);
  const models = [{ id: saved.model, label: "Model", group: "provider", available: true, options: [{ ...effort, id: "variant" }] }];
  const ready = choiceField(models, saved.model);
  assert.equal(ready.retryable, false);
  assert.deepEqual(ready.options[1], { value: saved.model, label: "Model", tag: "provider" });
  assert.deepEqual(incompatibleSettings(saved, { models }), []);
});

const offering = (id, options) => ({ models: [{ id, label: id, group: "provider", available: true, options }] });

test("Stage defaults apply only where the destination offers them", () => {
  const saved = config([{ id: "variant", value: "high" }], "provider/m");
  const variant = { ...effort, id: "variant" };
  assert.equal(offeredDefaults(saved, offering("provider/m", [variant])), saved);
  assert.equal(offeredDefaults(saved, undefined), saved, "kept until the capabilities answer");
  assert.equal(offeredDefaults(saved, offering("provider/other", [variant])), undefined);
  assert.equal(offeredDefaults(saved, offering("provider/m", [])), undefined);
  assert.equal(offeredDefaults(undefined, offering("provider/m", [variant])), undefined);
});

test("kind: declared, else boolean when every value is boolean, else choice", () => {
  assert.equal(optionKind(baseRef), "text");
  assert.equal(optionKind({ values: [true, false] }), "boolean");
  assert.equal(optionKind({ values: ["low", true] }), "choice");
  assert.equal(optionKind({ values: [] }), "choice");
});

test("label: the harness's words, else the id", () => {
  assert.equal(optionLabel(worktree), "New worktree");
  assert.equal(optionLabel({ id: "fast" }), "fast");
  assert.equal(optionLabel({ id: "fast", label: "" }), "fast");
});

test("option values preserve raw ids and display only declared labels", () => {
  const option = { valueLabels: { xhigh: "Extra high", low: "" } };
  assert.equal(optionValueLabel(option, "xhigh"), "Extra high");
  assert.equal(optionValueLabel(option, "low"), "low");
  assert.equal(optionValueLabel(option, "toString"), "toString");
  assert.equal(optionValueLabel(option, false), "Off");
});

test("clearing a boolean override omits the key while Off stays explicit", () => {
  const off = setOption([], all, "worktree", false);
  assert.deepEqual(off, [{ id: "worktree", value: false }]);
  assert.deepEqual(setOption(off, all, "worktree", undefined), []);
});

test("value: the selection, else the default", () => {
  assert.equal(optionValue(worktree, []), false);
  assert.equal(optionValue(worktree, [{ id: "worktree", value: true }]), true);
  assert.equal(optionValue(baseRef, []), undefined);
});

test("dependsOn: an option applies only while its dependency has the value, selected or by default", () => {
  assert.equal(optionApplies(effort, [], all), true);
  assert.equal(optionApplies(baseRef, [], all), false, "worktree defaults to off");
  assert.equal(optionApplies(baseRef, [{ id: "worktree", value: true }], all), true);
  assert.equal(optionApplies(baseRef, [{ id: "worktree", value: false }], all), false);
  assert.equal(optionApplies(baseRef, [{ id: "worktree", value: true }], [baseRef]), false, "an undeclared dependency never applies");
  const onByDefault = { ...worktree, default: true };
  assert.equal(optionApplies(branch, [], [onByDefault, branch]), true);
});

test("accepts: a choice's values, booleans, non-empty text", () => {
  assert.equal(optionAccepts(effort, "low"), true);
  assert.equal(optionAccepts(effort, "max"), false);
  assert.equal(optionAccepts(worktree, true), true);
  assert.equal(optionAccepts(worktree, "true"), false);
  assert.equal(optionAccepts(baseRef, "origin/main"), true);
  assert.equal(optionAccepts(baseRef, "  "), false);
  assert.equal(optionAccepts(baseRef, true), false);
  assert.equal(optionAccepts({ id: "fast", values: [true, false] }, false), true, "an inferred boolean");
});

test("setOption trims text, clears empty text, and drops options whose dependency turned off", () => {
  let sel = setOption([], all, "worktree", true);
  assert.deepEqual(sel, [{ id: "worktree", value: true }]);
  sel = setOption(sel, all, "baseRef", "  origin/main ");
  sel = setOption(sel, all, "branch", "feat/x");
  sel = setOption(sel, all, "effort", "high");
  assert.deepEqual(sel, [
    { id: "worktree", value: true },
    { id: "baseRef", value: "origin/main" },
    { id: "branch", value: "feat/x" },
    { id: "effort", value: "high" },
  ]);
  assert.deepEqual(setOption(sel, all, "branch", ""), [
    { id: "worktree", value: true },
    { id: "baseRef", value: "origin/main" },
    { id: "effort", value: "high" },
  ]);
  assert.deepEqual(setOption(sel, all, "worktree", false), [
    { id: "effort", value: "high" },
    { id: "worktree", value: false },
  ]);
  assert.deepEqual(setOption(sel, all, "worktree", undefined), [{ id: "effort", value: "high" }], "cleared: the default (off) applies");
});

test("setOption keeps options the harness does not declare (the form offers to clear them)", () => {
  assert.deepEqual(setOption([{ id: "legacy", value: "x" }], all, "effort", "low"), [
    { id: "legacy", value: "x" },
    { id: "effort", value: "low" },
  ]);
});

test("shownOptions: in declared order; text and branch appear once worktree is on", () => {
  assert.deepEqual(shownOptions(all, []).map((o) => o.id), ["worktree", "effort"]);
  assert.deepEqual(shownOptions(all, [{ id: "worktree", value: true }]).map((o) => o.id), ["worktree", "baseRef", "branch", "effort"]);
});

const groupedIds = (options, selection) => {
  const { session, placement } = groupOptions(options, selection);
  return [session.map((o) => o.id), placement.map((o) => o.id)];
};

test("groupOptions: what HarnessFields renders; fixed options and their dependents go last, whatever the declared order", () => {
  const tree = { ...worktree, fixed: true };
  const on = [{ id: "worktree", value: true }];
  assert.deepEqual(groupedIds([tree, baseRef, branch, effort], []), [["effort"], ["worktree"]], "T3: harness-wide before the model's own");
  assert.deepEqual(groupedIds([tree, baseRef, branch, effort], on), [["effort"], ["worktree", "baseRef", "branch"]]);
  assert.deepEqual(groupedIds([branch, effort, tree], on), [["effort"], ["branch", "worktree"]], "a dependent declared first");
  assert.deepEqual(groupedIds([tree, { ...effort, id: "variant" }], []), [["variant"], ["worktree"]], "OpenCode");
  assert.deepEqual(groupedIds([effort, tree, continueIn("desktop")], []), [["effort"], ["worktree", "continueIn"]], "Claude Code");
  assert.deepEqual(groupedIds([effort], []), [["effort"], []], "Codex: nothing to place");
});

test("runSummary follows the form's order: launch placement last", () => {
  const caps = {
    options: [{ ...worktree, fixed: true }, baseRef],
    models: [{ id: "m", label: "M", available: true, group: "", options: [effort], permissions: null }],
    permissions: [{ id: "full", label: "Full access", available: true }],
    modes: [{ id: "plan", label: "Plan", available: true }],
  };
  const chosen = { model: "m", permission: "full", mode: "plan", options: [{ id: "worktree", value: true }, { id: "baseRef", value: "main" }, { id: "gone", value: "x" }, { id: "effort", value: "high" }] };
  assert.deepEqual(runSummary(chosen, caps).values, ["M", "high", "x", "Full access", "Plan", "New worktree on", "main"]);
  assert.deepEqual(runSummary(chosen, undefined).values.slice(1), ["worktree on", "main", "x", "high", "full", "plan"], "undeclared: as saved");
});

test("incompatibleSettings flags undeclared options, values an option does not take, and unmet dependencies", () => {
  const caps = { options: [worktree, baseRef, branch], operations: {}, models: [{ id: "m", label: "M", available: true, group: "", options: [effort], permissions: null }], modes: [] };
  assert.deepEqual(incompatibleSettings(config([{ id: "worktree", value: true }, { id: "baseRef", value: "origin/main" }, { id: "effort", value: "low" }]), caps), []);
  assert.deepEqual(incompatibleSettings(config([{ id: "baseRef", value: "origin/main" }]), caps), ["baseRef"]);
  assert.deepEqual(incompatibleSettings(config([{ id: "worktree", value: "yes" }]), caps), ["worktree"]);
  assert.deepEqual(incompatibleSettings(config([{ id: "effort", value: "low" }], ""), caps), ["effort"], "a model's option without its model");
  assert.deepEqual(incompatibleSettings(config([{ id: "sandbox", value: "x" }]), caps), ["sandbox"]);
  assert.deepEqual(incompatibleSettings(config([]), undefined), []);
});

// Claude Code's Continue in: the adapter decides (fixed), Desktop has a note, and it is unavailable until ready.
const note = "Stage starts it in the Claude Code CLI first.";
const continueIn = (def, unavailable) => ({
  id: "continueIn",
  kind: "choice",
  label: "Continue in",
  values: ["cli", "desktop"],
  default: def,
  fixed: true,
  valueNotes: { desktop: note },
  ...(unavailable === undefined ? {} : { unavailableValues: { desktop: unavailable } }),
});

test("fixed option: shows its default when omitted; an unfixed one shows Harness default", () => {
  assert.equal(optionShown(continueIn("desktop"), []), "desktop");
  assert.equal(optionShown(continueIn("desktop"), [{ id: "continueIn", value: "cli" }]), "cli");
  assert.equal(optionShown({ ...worktree, fixed: true }, []), false);
  assert.equal(optionShown(worktree, []), undefined);
  assert.equal(optionShown(effort, []), undefined);
});

test("fixed option: picking its default clears the selection; other picks and unfixed options store", () => {
  assert.equal(optionPick(continueIn("desktop"), "desktop"), undefined);
  assert.equal(optionPick(continueIn("desktop"), "cli"), "cli");
  assert.equal(optionPick({ ...worktree, fixed: true }, false), undefined);
  assert.equal(optionPick({ ...worktree, fixed: true }, true), true);
  assert.equal(optionPick(worktree, false), false);
});

test("note: the harness's note on the shown value only", () => {
  assert.equal(optionNote(continueIn("desktop"), []), note);
  assert.equal(optionNote(continueIn("desktop"), [{ id: "continueIn", value: "cli" }]), undefined);
  assert.equal(optionNote(continueIn("cli"), []), undefined);
  assert.equal(optionNote(continueIn("cli"), [{ id: "continueIn", value: "desktop" }]), note);
  assert.equal(optionNote({ ...effort, valueNotes: { low: "Fast" } }, []), undefined);
});

test("unavailable value: listed with its reason, never accepted, and a saved pick is incompatible", () => {
  const reason = "Not installed where Claude Code runs.";
  const o = continueIn("cli", reason);
  assert.equal(optionUnavailable(o, "desktop"), reason);
  assert.equal(optionUnavailable(o, "cli"), undefined);
  assert.equal(optionAccepts(o, "desktop"), false);
  assert.equal(optionAccepts(o, "cli"), true);
  const caps = { options: [o], models: [{ id: "m", available: true, options: null, permissions: null }] };
  assert.deepEqual(incompatibleSettings(config([{ id: "continueIn", value: "desktop" }]), caps), ["continueIn"]);
  assert.deepEqual(incompatibleSettings(config([]), caps), []);
});

// T3 declares options per model: Claude models take effort and fastMode, GPT models reasoningEffort, and each
// provider its own permissions. The harness-wide worktree applies to both.
const t3 = {
  options: [worktree, baseRef],
  permissions: [{ id: "full-access", label: "full-access", available: true }],
  modes: [{ id: "plan", label: "Plan", available: true }],
  models: [
    { id: "opus", label: "Opus", available: true, options: [{ ...effort, values: ["low", "high", "max"] }, { id: "fastMode", kind: "boolean", values: [false, true] }],
      permissions: [{ id: "full-access", label: "full-access", available: true }, { id: "approval-required", label: "approval-required", available: true }] },
    { id: "sonnet", label: "Sonnet", available: true, options: [effort], permissions: [{ id: "full-access", label: "full-access", available: true }] },
    { id: "gpt", label: "gpt-6.3-astra", available: true, options: [{ id: "reasoningEffort", kind: "choice", label: "Reasoning effort", values: ["low", "high"] }],
      permissions: [{ id: "full-access", label: "full-access", available: true }] },
  ],
};

test("picking another model drops the options and permission it does not offer, so nothing blocks the save", () => {
  const claude = {
    model: "opus",
    options: [{ id: "worktree", value: true }, { id: "baseRef", value: "origin/main" }, { id: "effort", value: "high" }, { id: "fastMode", value: false }],
    permission: "approval-required",
    mode: "plan",
  };
  const gpt = fitToModel({ ...claude, model: "gpt" }, t3);
  assert.deepEqual(gpt, { model: "gpt", options: [{ id: "worktree", value: true }, { id: "baseRef", value: "origin/main" }], permission: "", mode: "plan" });
  assert.deepEqual(incompatibleSettings(gpt, t3), []);
});

const pickSonnet = (options) => fitToModel({ model: "sonnet", options, permission: "full-access", mode: "" }, t3);

test("a model that takes the same option and value keeps it; a value it does not take is cleared", () => {
  assert.deepEqual(pickSonnet([{ id: "effort", value: "high" }, { id: "fastMode", value: true }]).options, [{ id: "effort", value: "high" }]);
  assert.deepEqual(pickSonnet([{ id: "effort", value: "max" }]).options, []);
  assert.equal(pickSonnet([]).permission, "full-access");
});

test("a model pick drops options whose dependency it no longer keeps", () => {
  const caps = { models: [{ id: "a", label: "A", available: true, options: [worktree, baseRef] }, { id: "b", label: "B", available: true, options: [baseRef] }] };
  const fit = fitToModel({ model: "b", options: [{ id: "worktree", value: true }, { id: "baseRef", value: "main" }], permission: "", mode: "" }, caps);
  assert.deepEqual(fit.options, [], "baseRef needs worktree, which model b does not declare");
});

test("the harness default model keeps only harness-wide options; unknown capabilities keep everything", () => {
  const saved = { model: "opus", options: [{ id: "worktree", value: true }, { id: "effort", value: "high" }], permission: "", mode: "" };
  assert.deepEqual(fitToModel({ ...saved, model: "" }, t3).options, [{ id: "worktree", value: true }]);
  assert.deepEqual(fitToModel({ ...saved, model: "gpt" }, undefined), { ...saved, model: "gpt" });
});

test("a leftover option is named by any model's declaration", () => {
  assert.equal(anyDeclaration(t3, "worktree")?.label, "New worktree");
  assert.equal(anyDeclaration(t3, "effort")?.label, "Effort");
  assert.equal(anyDeclaration(t3, "nope"), undefined);
  assert.equal(anyDeclaration(undefined, "effort"), undefined);
});

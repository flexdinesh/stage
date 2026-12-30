import { test } from "node:test";
import assert from "node:assert/strict";
import {
  AUTO_MACHINE,
  changeTarget,
  currentTarget,
  effortOption,
  fitTarget,
  missingField,
  missingReason,
  resolveWorkspace,
  sameTarget,
  sharedValue,
  targetConnection,
  targetUpdate,
  offersAuto,
} from "../src/lib/runTarget.ts";

// laptop (1) runs claude (11), codex (12); studio (2) runs claude (21), opencode (23).
const connections = [
  { id: 11, machineId: 1, harness: "claude" },
  { id: 12, machineId: 1, harness: "codex" },
  { id: 21, machineId: 2, harness: "claude" },
  { id: 23, machineId: 2, harness: "opencode" },
];
const effort = (values, label = "Effort") => ({ id: "effort", kind: "choice", label, values });
const worktree = { id: "worktree", kind: "boolean", label: "Worktree", values: [true, false], default: false };
const model = (id, options = null, extra = {}) => ({ id, label: id, available: true, group: "", options, permissions: null, ...extra });
const claude = {
  operations: {},
  options: [effort(["low", "high"]), worktree],
  models: [model("opus"), model("sonnet")],
  modes: [],
  permissions: [{ id: "acceptEdits", label: "Accept edits", available: true }],
};
// Studio's Claude lacks opus; Codex's effort is per model; OpenCode declares a Variant per model.
const claudeStudio = { ...claude, models: [model("sonnet")] };
const codex = { operations: {}, options: [], models: [model("gpt", [effort(["low", "xhigh"], "Reasoning effort")])], modes: [] };
const opencode = { operations: {}, options: [], models: [model("glm", [{ id: "variant", kind: "choice", label: "Variant", values: ["low", "max"] }])], modes: [] };
const caps = { 11: claude, 12: codex, 21: claudeStudio, 23: opencode };
const world = { connections, caps: (id) => caps[id] };
const start = { machineId: 1, harness: "claude", workspace: "ws_a", model: "opus", effort: "high" };

test("current target reads machine, harness, workspace, model and the model's effort", () => {
  const task = { connectionId: 11, workspaceId: "ws_a", executionConfig: { model: "opus", options: [{ id: "effort", value: "high" }, { id: "worktree", value: true }], permission: "", mode: "" } };
  assert.deepEqual(currentTarget(task, world), start);
  assert.deepEqual(currentTarget({ connectionId: null, executionConfig: null }, world), { machineId: null, harness: null, workspace: null, model: "", effort: "" });
});

test("effort is the model's first undependent choice option, in the harness's label", () => {
  assert.equal(effortOption(claude, "opus")?.label, "Effort");
  assert.equal(effortOption(codex, "gpt")?.label, "Reasoning effort");
  assert.equal(effortOption(opencode, "glm")?.id, "variant");
  assert.equal(effortOption(codex, ""), undefined);
});

test("machine change keeps the harness it has and re-resolves the workspace", () => {
  const next = changeTarget({ ...start, model: "sonnet" }, "machine", 2, world);
  assert.deepEqual(next, { machineId: 2, harness: "claude", workspace: "auto", model: "sonnet", effort: "high" });
});

test("machine change clears a model the new connection lacks, keeps the rest", () => {
  const next = changeTarget(start, "machine", 2, world);
  assert.equal(next.model, null);
  assert.equal(next.harness, "claude");
  assert.equal(missingField(resolveWorkspace(next, "ws_s")), "model");
});

test("machine without the harness clears the harness; picking one there completes the connection", () => {
  const next = changeTarget({ ...start, harness: "codex", model: "gpt", effort: "xhigh" }, "machine", 2, world);
  assert.equal(next.harness, null);
  assert.equal(next.model, "gpt");
  assert.equal(missingField(next), "harness");
  const done = changeTarget(next, "harness", "opencode", world);
  assert.equal(done.machineId, 2);
  assert.equal(done.model, null);
  assert.equal(targetConnection(done, connections)?.id, 23);
});

test("harness change keeps the machine when it runs the harness, else clears it", () => {
  const codexHere = changeTarget(start, "harness", "codex", world);
  assert.equal(codexHere.machineId, 1);
  assert.equal(codexHere.model, null);
  const opencodeAway = changeTarget(start, "harness", "opencode", world);
  assert.equal(opencodeAway.machineId, null);
  assert.equal(missingField(opencodeAway), "machine");
});

test("a box with nothing to keep takes the only match: the sole machine for a harness, the sole harness on a machine", () => {
  const none = { machineId: null, harness: null, workspace: null, model: "", effort: "" };
  assert.deepEqual(changeTarget(none, "harness", "codex", world), { machineId: 1, harness: "codex", workspace: "auto", model: "", effort: "" });
  assert.equal(changeTarget(none, "harness", "claude", world).machineId, null);
  const lone = { connections: [...connections, { id: 31, machineId: 3, harness: "codex" }], caps: world.caps };
  assert.equal(changeTarget(none, "machine", 3, lone).harness, "codex");
  assert.equal(changeTarget(none, "machine", 1, world).harness, null);
});

test("harness default model stays valid everywhere; effort drops to default when the model declares none", () => {
  const next = changeTarget({ ...start, model: "", effort: "" }, "harness", "codex", world);
  assert.equal(next.model, "");
  assert.equal(next.effort, "");
});

test("model change keeps an effort the new model takes, clears one it does not", () => {
  const onCodex = { machineId: 1, harness: "codex", workspace: "ws_c", model: "", effort: "" };
  assert.equal(changeTarget(onCodex, "model", "gpt", world).effort, "");
  const withEffort = { ...start, effort: "low" };
  assert.equal(changeTarget(withEffort, "model", "sonnet", world).effort, "low");
  const odd = { ...start, effort: "max" };
  assert.equal(changeTarget(odd, "model", "sonnet", world).effort, null);
});

test("the same connection keeps its workspace; a new one resolves to the project's one workspace or asks", () => {
  assert.equal(changeTarget(start, "model", "sonnet", world).workspace, "ws_a");
  const moved = changeTarget({ ...start, model: "sonnet" }, "machine", 2, world);
  assert.equal(resolveWorkspace(moved, "ws_s").workspace, "ws_s");
  assert.equal(resolveWorkspace(moved, undefined).workspace, null);
  assert.equal(missingReason(resolveWorkspace(moved, undefined)), "Choose a workspace to start");
});

test("missing reasons name the box, effort in the harness's words", () => {
  assert.equal(missingReason({ ...start, model: null }), "Choose a model to start");
  assert.equal(missingReason({ ...start, effort: null }, "Reasoning effort"), "Choose reasoning effort to start");
  assert.equal(missingReason(start), null);
});

test("update body: new connection, accepted options kept, effort replaced, unknown permission cleared", () => {
  const saved = { model: "opus", options: [{ id: "effort", value: "high" }, { id: "worktree", value: true }, { id: "gone", value: "x" }], permission: "acceptEdits", mode: "" };
  const target = { machineId: 2, harness: "claude", workspace: "ws_s", model: "sonnet", effort: "low" };
  assert.deepEqual(targetUpdate(target, saved, world), {
    connectionId: 21,
    workspaceId: "ws_s",
    executionConfig: { model: "sonnet", options: [{ id: "worktree", value: true }, { id: "effort", value: "low" }], permission: "acceptEdits", mode: "" },
  });
  const toCodex = { machineId: 1, harness: "codex", workspace: "ws_c", model: "gpt", effort: "" };
  assert.deepEqual(targetUpdate(toCodex, saved, world)?.executionConfig, { model: "gpt", options: [], permission: "", mode: "" });
  assert.equal(targetUpdate({ ...target, model: null }, saved, world), null);
});

test("update body keeps every option while the connection's capabilities are unknown (offline)", () => {
  const offline = { connections, caps: () => undefined };
  const saved = { model: "opus", options: [{ id: "worktree", value: true }], permission: "acceptEdits", mode: "plan" };
  const body = targetUpdate({ machineId: 2, harness: "claude", workspace: "ws_s", model: "opus", effort: "" }, saved, offline);
  assert.deepEqual(body?.executionConfig, { model: "opus", options: [{ id: "worktree", value: true }], permission: "acceptEdits", mode: "plan" });
});

test("fitting a target to its connection clears what it lacks (a tree skip's draft), keeps it when unknown", () => {
  assert.deepEqual(fitTarget({ ...start, machineId: 2, workspace: null }, world), { machineId: 2, harness: "claude", workspace: null, model: null, effort: "high" });
  assert.deepEqual(fitTarget({ ...start, harness: "codex", workspace: null }, world), { machineId: 1, harness: "codex", workspace: null, model: null, effort: "high" });
  const offline = { connections, caps: () => undefined };
  assert.deepEqual(fitTarget({ ...start, machineId: 2 }, offline), { ...start, machineId: 2 });
});

test("shared value across members", () => {
  assert.equal(sharedValue([]), null);
  assert.equal(sharedValue([1, 1]), 1);
  assert.equal(sharedValue([1, 2]), "mixed");
});

test("Auto keeps the harness, model and effort, saves with the task, and ends when a machine is picked", () => {
  assert.equal(offersAuto("claude", world.connections), true);
  assert.equal(offersAuto("codex", world.connections), false);
  const auto = changeTarget(start, "machine", AUTO_MACHINE, world);
  assert.deepEqual(auto, { ...start, auto: true });
  assert.equal(sameTarget(auto, start), false);
  assert.equal(targetUpdate(auto, null, world)?.autoMachine, true);
  const pinned = changeTarget(auto, "machine", "1", world);
  assert.deepEqual(pinned, start);
  assert.equal("autoMachine" in (targetUpdate(pinned, null, world) ?? {}), false);
});

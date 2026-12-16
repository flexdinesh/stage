import assert from "node:assert/strict";
import { test } from "node:test";
import { agentSetupTabs, agentSetupView } from "../src/lib/agentSetup.ts";

const machines = [
  { kind: "local", label: "dee-desktop" },
  { kind: "remote", label: "vps-1" },
  { kind: "remote", label: "mini" },
];

test("names the server machine and the workers; never claims this device in a browser", () => {
  const v = agentSetupView({ machines, shared: false, desktopLocal: false, mcpLink: "https://stage.example.ts.net/mcp" });
  assert.equal(v.where, "the server's machine (dee-desktop) or a worker (vps-1, mini)");
  assert.deepEqual(v.machines, ["dee-desktop", "vps-1", "mini"]);
  assert.equal(v.thisMachine, false);
});

test("the desktop app on its local server is this machine", () => {
  const v = agentSetupView({ machines: machines.slice(0, 1), shared: false, desktopLocal: true, mcpLink: "stage://mcp" });
  assert.equal(v.where, "this machine");
  assert.deepEqual(v.machines, []);
  assert.equal(v.thisMachine, true);
  assert.equal(v.http, null, "a deep link is no HTTP MCP address");
});

test("without the machine list it still says where", () => {
  const v = agentSetupView({ machines: [], shared: false, desktopLocal: false, mcpLink: "http://127.0.0.1:7380/mcp" });
  assert.equal(v.where, "the server's machine");
});

test("personal mode at an http(s) address offers HTTP MCP with add commands", () => {
  const v = agentSetupView({ machines, shared: false, desktopLocal: false, mcpLink: "http://127.0.0.1:7380/mcp/" });
  assert.deepEqual(v.http, {
    url: "http://127.0.0.1:7380/mcp",
    claudeCommand: "claude mcp add --scope user --transport http stage http://127.0.0.1:7380/mcp",
    codexCommand: "codex mcp add stage --url http://127.0.0.1:7380/mcp",
  });
});

test("shared mode hides HTTP MCP", () => {
  const v = agentSetupView({ machines, shared: true, desktopLocal: false, mcpLink: "https://stage.example.com/mcp" });
  assert.equal(v.http, null);
  assert.equal(v.shared, true);
});

test("an address with shell characters is quoted", () => {
  const v = agentSetupView({ machines, shared: false, desktopLocal: false, mcpLink: "https://host/a b/mcp" });
  assert.equal(v.http?.claudeCommand, "claude mcp add --scope user --transport http stage 'https://host/a b/mcp'");
});

const hostsAt = (ms, desktopLocal) => agentSetupView({ machines: ms, shared: false, desktopLocal, mcpLink: "http://h/mcp" }).hosts;

test("the method list's short where: server, this machine, and workers when any", () => {
  assert.equal(hostsAt(machines, false), "server · workers");
  assert.equal(hostsAt(machines.slice(0, 1), false), "server");
  assert.equal(hostsAt([], false), "server");
  assert.equal(hostsAt(machines.slice(0, 1), true), "this machine");
  assert.equal(hostsAt(machines, true), "this machine · workers");
});

const setup = {
  cli: "stage",
  skillCommand: "npx skills add flexdinesh/stage -g",
  skillUpdateCommand: "npx skills update",
  snippet: "## Stage (tasks for future sessions)\n",
  instructionFiles: ["~/.claude/CLAUDE.md", "~/.codex/AGENTS.md"],
  mcpCommand: "stage setup --mcp",
  opencodeMcpCommand: "opencode mcp add stage -- stage mcp",
};

const pairs = (tabs) => tabs.map((t) => [t.label, t.command]);

test("tabs list each distinct command once, named by who it serves", () => {
  const view = agentSetupView({ machines, shared: false, desktopLocal: false, mcpLink: "https://stage.example.ts.net/mcp" });
  const tabs = agentSetupTabs(setup, view);
  assert.deepEqual(pairs(tabs.instructions), [
    ["~/.claude/CLAUDE.md", setup.snippet],
    ["~/.codex/AGENTS.md", setup.snippet],
  ]);
  assert.deepEqual(pairs(tabs.http ?? []), [
    ["Claude Code", "claude mcp add --scope user --transport http stage https://stage.example.ts.net/mcp"],
    ["Codex", "codex mcp add stage --url https://stage.example.ts.net/mcp"],
    ["URL", "https://stage.example.ts.net/mcp"],
  ]);
  assert.deepEqual(pairs(tabs.stdio), [
    ["Claude Code + Codex", "stage setup --mcp"],
    ["OpenCode", "opencode mcp add stage -- stage mcp"],
  ]);
  for (const block of [tabs.instructions, tabs.http ?? [], tabs.stdio]) {
    assert.equal(new Set(block.map((t) => t.id)).size, block.length, "tab ids are unique within a block");
  }
});

test("no HTTP tabs without an HTTP address; stdio stays", () => {
  for (const input of [
    { shared: true, desktopLocal: false, mcpLink: "https://stage.example.com/mcp" },
    { shared: false, desktopLocal: true, mcpLink: "stage://mcp" },
  ]) {
    const tabs = agentSetupTabs(setup, agentSetupView({ machines, ...input }));
    assert.equal(tabs.http, null);
    assert.equal(tabs.stdio.length, 2);
  }
});

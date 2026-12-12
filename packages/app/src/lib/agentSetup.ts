import type { AgentSetup } from "../api/types.ts";

/**
 * Settings > General > Agents: where each agent setup step belongs. The skill, the instructions snippet and stdio MCP
 * need Stage's CLI, so they go on a machine with Stage (the server's or a worker's), never simply "here": a browser
 * cannot tell whether it runs on one of them. An agent on any other machine reaches the server over HTTP MCP, only in
 * personal mode and only at an http(s) address.
 */

/** HTTP MCP from a machine without Stage. */
export interface HttpMcp {
  url: string;
  /** Registers it with Claude Code (user scope). */
  claudeCommand: string;
  /** Registers it with Codex. */
  codexCommand: string;
}

export interface AgentSetupView {
  /** Names the machines with Stage, for "run these on …". */
  where: string;
  /** The machine labels `where` names, drawn with their glyph. */
  machines: string[];
  /** Short form of `where` for the method list: `server`, `this machine`, plus ` · workers` when any. */
  hosts: string;
  /** The device showing Settings is the server's machine (the desktop app on its local server). */
  thisMachine: boolean;
  /** HTTP MCP for agents elsewhere; null in shared mode or without an http(s) address. */
  http: HttpMcp | null;
  /** Shared mode: agents elsewhere join a worker or use an agent credential. */
  shared: boolean;
}

export interface AgentSetupInput {
  /** Machines not removed, local first (GET /api/machines). */
  machines: readonly { kind: "local" | "remote"; label: string }[];
  /** The server runs in shared mode. */
  shared: boolean;
  /** The desktop app on its local server. */
  desktopLocal: boolean;
  /** The host's copyable link for `/mcp` (`links.stageLink`): an http(s) URL, or a desktop deep link. */
  mcpLink: string;
}

const HTTP = /^https?:\/\//i;

/** Single-quoted for a POSIX shell. */
const shellArg = (s: string) => (/^[\w./:?=&%-]+$/.test(s) ? s : `'${s.replaceAll("'", `'"'"'`)}'`);

export function agentSetupView({ machines, shared, desktopLocal, mcpLink }: AgentSetupInput): AgentSetupView {
  const local = machines.find((m) => m.kind === "local");
  const workers = machines.filter((m) => m.kind === "remote").map((m) => m.label);
  const server = desktopLocal ? "this machine" : local === undefined ? "the server's machine" : `the server's machine (${local.label})`;
  const where =
    workers.length === 0
      ? server
      : `${server} or a worker (${workers.join(", ")})`;
  const url = mcpLink.replace(/\/+$/, "");
  const http =
    shared || !HTTP.test(url)
      ? null
      : {
          url,
          claudeCommand: `claude mcp add --scope user --transport http stage ${shellArg(url)}`,
          codexCommand: `codex mcp add stage --url ${shellArg(url)}`,
        };
  const named = [...(desktopLocal || local === undefined ? [] : [local.label]), ...workers];
  const hosts = `${desktopLocal ? "this machine" : "server"}${workers.length === 0 ? "" : " · workers"}`;
  return { where, hosts, machines: named, thisMachine: desktopLocal, http, shared };
}

/** One tab of a tabbed command block: one distinct command, named by who it serves. */
export interface CommandTab {
  id: string;
  label: string;
  command: string;
}

export interface AgentSetupTabs {
  /** The instructions snippet, one tab per global instructions file. */
  instructions: CommandTab[];
  /** HTTP MCP from any machine; null when the view has no HTTP address. */
  http: CommandTab[] | null;
  /** Stdio MCP on a machine with Stage. */
  stdio: CommandTab[];
}

/** The tabbed command blocks: a tab per distinct command, or per file the same snippet goes in. */
export function agentSetupTabs(setup: AgentSetup, view: AgentSetupView): AgentSetupTabs {
  return {
    instructions: setup.instructionFiles.map((file) => ({ id: file, label: file, command: setup.snippet })),
    http:
      view.http === null
        ? null
        : [
            { id: "http-claude-code", label: "Claude Code", command: view.http.claudeCommand },
            { id: "http-codex", label: "Codex", command: view.http.codexCommand },
            { id: "http-url", label: "URL", command: view.http.url },
          ],
    stdio: [
      { id: "stdio-claude-code-codex", label: "Claude Code + Codex", command: setup.mcpCommand },
      { id: "stdio-opencode", label: "OpenCode", command: setup.opencodeMcpCommand },
    ],
  };
}

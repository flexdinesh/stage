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
  return { where, machines: named, thisMachine: desktopLocal, http, shared };
}

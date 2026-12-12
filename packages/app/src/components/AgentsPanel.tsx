// Settings > General > Agents: how to set up coding agents with this Stage, by where the agent runs (lib/agentSetup.ts).
// The commands and snippet come from the server (GET /api/agent-setup), the same text the CLI prints; Stage installs
// none of it.
import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { keys, useMachines } from "../api/queries.ts";
import { agentSetupView } from "../lib/agentSetup.ts";
import { useHostState } from "../lib/hostState.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { MachineText } from "./MachineText.tsx";
import { CommandBox, CopyButton, ExternalLink, Hint, Panel, QueryState } from "./ui.tsx";

const AGENTS_DOCS_URL = "https://stage.hoplabs.dev/docs/guides/agents";
const WORKERS_DOCS_URL = "https://stage.hoplabs.dev/docs/usage/workers";

export function AgentsPanel() {
  const api = useApi();
  const { links } = usePlatform();
  const host = useHostState();
  const setup = useQuery({ queryKey: keys.agentSetup, queryFn: api.agentSetup, refetchInterval: false });
  const health = useQuery({ queryKey: keys.health, queryFn: api.health, refetchInterval: false });
  const { machines } = useMachines();
  const s = setup.data;
  const view = agentSetupView({
    machines,
    shared: health.data?.sharedAccess === true,
    desktopLocal: host !== null && host.target.kind === "local",
    mcpLink: links.stageLink("/mcp"),
  });
  return (
    <Panel title="Agents">
      <QueryState isPending={setup.isPending} error={setup.error} hasData={s !== undefined}>
        {s === undefined ? null : (
          <div className="flex flex-col gap-4">
            <section className="flex flex-col gap-2.5">
              <h3 className="text-small font-medium text-fg">On a machine with Stage</h3>
              <Hint>
                Run these on <MachineText text={view.where} machine={view.machines} />, where your agents run with the <code className="font-mono">{s.cli}</code> CLI.
                {view.thisMachine ? null : " Not on the device you are viewing this from, unless it is one of them."}
              </Hint>
              <Step label="Stage skill">
                <CommandBox command={s.skillCommand} />
                <Hint>Drop -g to install it for one project. {s.skillUpdateCommand} refreshes it.</Hint>
              </Step>
              <Step label={`Add to ${s.instructionFiles.join(" or ")}`}>
                <div className="flex items-start gap-2 border border-line bg-panel px-3 py-2">
                  <pre className="min-w-0 flex-1 font-mono text-detail whitespace-pre-wrap break-words text-fg">{s.snippet}</pre>
                  <CopyButton text={s.snippet} label="Copy" accessibleLabel="Copy instructions snippet" />
                </div>
              </Step>
              <Step label="Stdio MCP, optional">
                <CommandBox command={s.mcpCommand} />
                <Hint>Registers it with Claude Code and Codex. OpenCode:</Hint>
                <CommandBox command={s.opencodeMcpCommand} />
              </Step>
            </section>
            <section className="flex flex-col gap-2.5 border-t border-line pt-3">
              <h3 className="text-small font-medium text-fg">On any other machine</h3>
              {view.http === null ? (
                <Hint>
                  {view.shared
                    ? "Join it as a worker, or connect with an agent credential."
                    : "Join it as a worker to give its agents the CLI, the skill and stdio MCP."}{" "}
                  <ExternalLink href={WORKERS_DOCS_URL}>Workers</ExternalLink>
                </Hint>
              ) : (
                <>
                  <Hint>Connect over HTTP MCP to the address this page uses, or join it as a worker for the CLI and the skill.</Hint>
                  <Step label="HTTP MCP">
                    <CommandBox command={view.http.url} />
                    <CommandBox command={view.http.claudeCommand} />
                    <CommandBox command={view.http.codexCommand} />
                    <Hint>Add ?profile=runner for only the tools that work tasks.</Hint>
                  </Step>
                </>
              )}
            </section>
            <Hint>
              <ExternalLink href={AGENTS_DOCS_URL}>Agents that queue work</ExternalLink>
            </Hint>
          </div>
        )}
      </QueryState>
    </Panel>
  );
}

function Step({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-meta text-muted">{label}</span>
      {children}
    </div>
  );
}

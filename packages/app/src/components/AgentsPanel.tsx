// Settings > General > Agents: how to connect coding agents to this Stage, by method (CLI + skill, or MCP), each with
// where it runs (lib/agentSetup.ts). The commands and snippet come from the server (GET /api/agent-setup), the same
// text the CLI prints; Stage installs none of it.
import { useQuery } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { keys, useMachines } from "../api/queries.ts";
import { agentSetupTabs, agentSetupView } from "../lib/agentSetup.ts";
import { useHostState } from "../lib/hostState.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { MachineText } from "./MachineText.tsx";
import { ChoiceList, CommandBox, CommandTabs, ExternalLink, Hint, Panel, QueryState, SubHeading } from "./ui.tsx";

const AGENTS_DOCS_URL = "https://stage.hoplabs.dev/docs/install#set-up-your-agent";
const WORKERS_DOCS_URL = "https://stage.hoplabs.dev/docs/guides/self-hosting#multiple-machines";

type Method = "cli" | "mcp";

export function AgentsPanel() {
  const api = useApi();
  const { links } = usePlatform();
  const host = useHostState();
  const setup = useQuery({ queryKey: keys.agentSetup, queryFn: api.agentSetup, refetchInterval: false });
  const health = useQuery({ queryKey: keys.health, queryFn: api.health, refetchInterval: false });
  const { machines } = useMachines();
  const [method, setMethod] = useState<Method>("cli");
  const s = setup.data;
  const view = agentSetupView({
    machines,
    shared: health.data?.sharedAccess === true,
    desktopLocal: host !== null && host.target.kind === "local",
    mcpLink: links.stageLink("/mcp"),
  });
  const tabs = s === undefined ? null : agentSetupTabs(s, view);
  const elsewhere = (
    <>
      {view.shared
        ? "Agents on other machines join it as a worker, or connect with an agent credential."
        : "Agents on other machines join it as a worker."}{" "}
      <ExternalLink href={WORKERS_DOCS_URL}>Workers</ExternalLink>
    </>
  );
  return (
    <Panel title="Connect your agents to Stage">
      <QueryState isPending={setup.isPending} error={setup.error} hasData={s !== undefined}>
        {s === undefined || tabs === null ? null : (
          <div className="flex flex-col gap-3">
            <Hint>Agents reach Stage through the CLI and skill, or over MCP. Pick how.</Hint>
            <ChoiceList<Method>
              label="How agents connect"
              value={method}
              onChange={setMethod}
              options={[
                {
                  value: "cli",
                  label: "CLI + skill",
                  description: "Recommended. Agents learn the full Stage workflow.",
                  meta: view.hosts,
                  body: (
                    <div className="flex flex-col gap-3.5">
                      <Hint>
                        Run on <MachineText text={view.where} machine={view.machines} />, where your agents run with the{" "}
                        <code className="font-mono">{s.cli}</code> CLI.
                        {view.thisMachine ? null : " Not on the device you are viewing this from, unless it is one of them."}
                      </Hint>
                      <ol className="flex flex-col gap-3.5">
                        <NumberedStep n={1} title="Install the Stage skill">
                          <CommandBox command={s.skillCommand} />
                          <Hint>
                            Drop -g to install it for one project. <code className="font-mono">{s.skillUpdateCommand}</code> refreshes it.
                          </Hint>
                        </NumberedStep>
                        <NumberedStep n={2} title="Add to your agent's global instructions">
                          <CommandTabs label="Instructions snippet" tabs={tabs.instructions} />
                        </NumberedStep>
                      </ol>
                      <Hint>
                        Agent on another machine? {view.http === null ? "Join it as a worker." : "Join it as a worker, or use MCP."}{" "}
                        <ExternalLink href={WORKERS_DOCS_URL}>Workers</ExternalLink>
                      </Hint>
                    </div>
                  ),
                },
                {
                  value: "mcp",
                  label: "MCP",
                  description:
                    view.http === null ? "Stage tools in any MCP client, over stdio." : "Stage tools in any MCP client. Nothing to install over HTTP.",
                  meta: view.http === null ? view.hosts : "any machine",
                  body: (
                    <div className="flex flex-col gap-3.5">
                      {tabs.http === null ? (
                        <Hint>{elsewhere}</Hint>
                      ) : (
                        <section className="flex flex-col gap-2">
                          <SubHeading title="From any machine" meta="HTTP" />
                          <CommandTabs label="HTTP MCP" tabs={tabs.http} />
                          <Hint>
                            Add <code className="font-mono">?profile=runner</code> to the URL for only the tools that work tasks.
                          </Hint>
                        </section>
                      )}
                      <section className="flex flex-col gap-2 border-t border-line pt-3">
                        <SubHeading title="On a machine with Stage" meta="stdio" />
                        <CommandTabs label="Stdio MCP" tabs={tabs.stdio} />
                      </section>
                    </div>
                  ),
                },
              ]}
            />
            <Hint>
              <ExternalLink href={AGENTS_DOCS_URL}>Agent setup</ExternalLink>
            </Hint>
          </div>
        )}
      </QueryState>
    </Panel>
  );
}

function NumberedStep({ n, title, children }: { n: number; title: string; children: ReactNode }) {
  return (
    <li className="grid grid-cols-[20px_minmax(0,1fr)] gap-x-2.5">
      <span aria-hidden className="grid size-5 place-items-center rounded-mark border border-line-strong font-mono text-meta text-fg">
        {n}
      </span>
      <div className="flex min-w-0 flex-col gap-1.5">
        <span className="text-small leading-5 font-medium text-fg">{title}</span>
        {children}
      </div>
    </li>
  );
}

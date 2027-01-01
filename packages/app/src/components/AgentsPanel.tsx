// Settings > General > Agents: the Stage skill on each machine's agents, which Stage installs and updates itself (its actions
// are on the machine's own Settings tab, AgentSkillPanel.tsx), then the two optional parts, folded: MCP and a note for the
// agent's instructions. Their commands and text come from the server (GET /api/agent-setup), the same the CLI prints.
import { useQuery } from "@tanstack/react-query";
import { useId, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { keys, useMachines } from "../api/queries.ts";
import type { AgentSetup, Machine } from "../api/types.ts";
import { agentSetupTabs, agentSetupView, type AgentSetupTabs } from "../lib/agentSetup.ts";
import { skillRow, type SkillRow } from "../lib/agentSkill.ts";
import { machinePath } from "../lib/machinePages.ts";
import { ownsMachine } from "../lib/sharing.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { HarnessMark } from "./HarnessMark.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { IconStep } from "./icons.tsx";
import { CommandBox, CommandTabs, DisclosureButton, ExternalLink, Hint, Panel, QueryState, StateText, SubHeading } from "./ui.tsx";

const AGENTS_DOCS_URL = "https://stage.hoplabs.dev/docs/guides/agents";
const WORKERS_DOCS_URL = "https://stage.hoplabs.dev/docs/guides/machines";

export function AgentsPanel() {
  const api = useApi();
  const { links } = usePlatform();
  const setup = useQuery({ queryKey: keys.agentSetup, queryFn: api.agentSetup, refetchInterval: false });
  const health = useQuery({ queryKey: keys.health, queryFn: api.health, refetchInterval: false });
  const machines = useMachines();
  const s = setup.data;
  const rows = machines.machines.filter(ownsMachine).flatMap((machine) => {
    const row = skillRow(machine);
    return row === null ? [] : [{ machine, row }];
  });
  const tabs = s === undefined ? null : agentSetupTabs(s, agentSetupView({ shared: health.data?.sharedAccess === true, mcpLink: links.stageLink("/mcp") }));
  return (
    <Panel title="Agents" flush>
      <QueryState isPending={setup.isPending || machines.isPending} error={setup.error ?? machines.error} hasData={s !== undefined && machines.data !== undefined}>
        {s === undefined || tabs === null ? null : (
          <>
            {rows.length === 0 ? <ByHand setup={s} /> : (
              <>
                <p className="px-3 pt-3 pb-2.5 text-small text-fg">Stage adds its skill to the agents on each machine and updates it with Stage.</p>
                <ul className="border-t border-line">
                  {rows.map(({ machine, row }) => <SkillLine key={machine.id} machine={machine} row={row} />)}
                </ul>
              </>
            )}
            <p className="border-t border-line bg-panel px-3 py-2.5 text-small text-fg">
              Ask any of them: <span className="font-medium">“Save the follow-ups from this session to Stage.”</span>
            </p>
            <Fold title="Connect over MCP" meta="for agents without a shell">
              <Mcp tabs={tabs} shared={health.data?.sharedAccess === true} />
            </Fold>
            <Fold title="Add a note to your agent’s instructions" meta="optional">
              <Hint>The skill already says when to use Stage. This note says it at the start of every session too.</Hint>
              <CommandTabs label="Instructions note" tabs={tabs.instructions} />
            </Fold>
          </>
        )}
      </QueryState>
    </Panel>
  );
}

/** One machine's skill; the line opens the machine's settings, where its actions are. */
function SkillLine({ machine: m, row }: { machine: Machine; row: SkillRow }) {
  return (
    <li className="border-t border-line first:border-t-0">
      <Link
        to={machinePath(m.id, "settings")}
        className="grid min-h-11 grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-x-3 gap-y-0.5 px-3 py-2 no-underline hover:bg-row-hover md:grid-cols-[minmax(6rem,10rem)_minmax(0,1fr)_auto_auto]"
      >
        <span className="min-w-0 text-small font-medium text-fg"><MachineName name={m.label} look={m} /></span>
        <span className="flex min-w-0 flex-wrap items-baseline gap-x-2 max-md:order-last max-md:col-span-3">
          <StateText tone={row.tone}>{row.state}</StateText>
          {row.detail === undefined ? null : <span className="min-w-0 text-meta text-muted">{row.detail}</span>}
        </span>
        <span className="flex items-center gap-1.5">{row.agents.map((kind) => <HarnessMark key={kind} kind={kind} size={14} />)}</span>
        <span className="text-muted"><IconStep /></span>
      </Link>
    </li>
  );
}

/** No machine's Stage manages the skill (the server runs in a container, without workers). */
function ByHand({ setup }: { setup: AgentSetup }) {
  return (
    <div className="flex flex-col gap-2 p-3">
      <p className="text-small text-fg">Add Stage’s skill where your agents run:</p>
      <CommandBox command={setup.skillCommand} />
      <Hint><code className="font-mono">{setup.skillUpdateCommand}</code> updates it. A machine you add to Stage gets it by itself.</Hint>
    </div>
  );
}

function Mcp({ tabs, shared }: { tabs: AgentSetupTabs; shared: boolean }) {
  return (
    <>
      {tabs.http === null ? (
        <Hint>
          {shared ? "Agents on other machines join Stage as a worker, or connect with an agent credential." : "Agents on other machines join Stage as a worker."}{" "}
          <ExternalLink href={WORKERS_DOCS_URL}>Workers</ExternalLink>
        </Hint>
      ) : (
        <section className="flex flex-col gap-2">
          <SubHeading title="From any machine" meta="HTTP" />
          <CommandTabs label="HTTP MCP" tabs={tabs.http} />
          <Hint>Add <code className="font-mono">?profile=runner</code> to the URL for only the tools that work tasks.</Hint>
        </section>
      )}
      <section className="flex flex-col gap-2">
        <SubHeading title="On a machine with Stage" meta="stdio" />
        <CommandTabs label="Stdio MCP" tabs={tabs.stdio} />
      </section>
      <Hint><ExternalLink href={AGENTS_DOCS_URL}>Agent setup</ExternalLink></Hint>
    </>
  );
}

function Fold({ title, meta, children }: { title: string; meta: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  return (
    <div className="border-t border-line">
      <div className="flex min-h-11 items-center gap-2 px-3 md:min-h-10">
        <DisclosureButton open={open} aria-controls={id} onClick={() => setOpen((v) => !v)} className="min-h-11 text-left text-small text-fg md:min-h-10">{title}</DisclosureButton>
        <span className="ml-auto text-right text-meta text-muted">{meta}</span>
      </div>
      {open ? <div id={id} className="flex flex-col gap-3.5 px-3 pb-3">{children}</div> : null}
    </div>
  );
}

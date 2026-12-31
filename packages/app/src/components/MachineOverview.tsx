// The Overview tab of a machine's page (DESIGN.md "Machines"): how full it is now, what runs on it, its load over time,
// and beside them its harnesses and the projects it holds.
import { useState } from "react";
import { useProjectGroups } from "../api/queries.ts";
import type { Machine } from "../api/types.ts";
import { connectionSettingsPath, machinePath } from "../lib/machinePages.ts";
import { machineReadings, noReadings, type MachineReading } from "../lib/machineLoad.ts";
import { offlineGuide } from "../lib/machines.ts";
import { useNow } from "../lib/now.ts";
import { ownState } from "../lib/status.ts";
import { connectionOnly, ownsMachine } from "../lib/sharing.ts";
import { GrantedConnectionRows, MachineScope } from "./ConnectionRows.tsx";
import { HarnessLabel } from "./HarnessMark.tsx";
import { LoadMeter } from "./LoadHistory.tsx";
import { MachineLoadPanel } from "./MachineLoad.tsx";
import { ActiveNow } from "./MachineSessions.tsx";
import { RemoveMachineDialog } from "./MachineSettings.tsx";
import { MachineText } from "./MachineText.tsx";
import { OfflineGuideView } from "./OfflineGuide.tsx";
import { ProjectIcon } from "./ProjectIcon.tsx";
import { useStatusItems } from "./StatusItems.ts";
import { Button, Muted, Panel, QueryState, Row, RowList, StateText, TextLink } from "./ui.tsx";

export function MachineOverview({ machine: m }: { machine: Machine }) {
  const shared = connectionOnly(m);
  return (
    <div className="@container flex flex-col gap-3.5">
      <BringBack machine={m} />
      <Totals machine={m} />
      <div className="grid grid-cols-1 items-start gap-3.5 @3xl:grid-cols-[minmax(0,1fr)_18.75rem]">
        <div className="flex min-w-0 flex-col gap-3.5">
          <ActiveNow machine={m} />
          {shared ? null : <MachineLoadPanel machine={m} />}
        </div>
        <div className="flex min-w-0 flex-col gap-3.5">
          {shared ? <Panel title="Harnesses" flush><MachineScope machine={m}><GrantedConnectionRows machine={m} /></MachineScope></Panel> : <Harnesses machine={m} />}
          <ProjectsHere machine={m} />
        </div>
      </div>
    </div>
  );
}

/** Bringing a worker back happens on its owner's computer. */
function BringBack({ machine: m }: { machine: Machine }) {
  const [removing, setRemoving] = useState(false);
  const now = useNow(60_000, m.status === "offline");
  const guide = ownsMachine(m) ? offlineGuide(m, now) : null;
  if (guide === null) return null;
  return (
    <Panel title={<MachineText text={`Bring ${m.label} back`} machine={m.label} />}>
      <OfflineGuideView key={guide.kind} guide={guide} machine={m.label} onRemove={() => setRemoving(true)} />
      {removing ? <RemoveMachineDialog machine={m} onClose={() => setRemoving(false)} /> : null}
    </Panel>
  );
}

const CELL = "flex min-w-0 flex-col gap-1.5 bg-surface px-3.5 py-2.5";
const FIGURE = "text-title leading-tight font-bold tracking-[-0.02em] tabular";

/** How full the machine is and how much Stage runs on it, now. Nothing while it is away. */
function Totals({ machine: m }: { machine: Machine }) {
  const now = useNow(60_000);
  const readings = machineReadings(m, now);
  const active = m.load?.activeRuns;
  if (readings.length === 0) {
    const reason = noReadings(m);
    return reason === null || m.load?.unknownReason === "unsupported" ? null : <Muted>{reason}</Muted>;
  }
  const limit = m.runLimit ?? null;
  return (
    <dl className="grid grid-cols-2 gap-px overflow-clip rounded-panel border border-line-strong bg-line @3xl:auto-cols-fr @3xl:grid-flow-col @3xl:grid-cols-none">
      {readings.map((r) => <Total key={r.key} reading={r} />)}
      {active === undefined ? null : (
        <div className={CELL}>
          <dt className="label-caps">active</dt>
          <dd className={FIGURE}>{active}</dd>
          <dd className="font-mono text-meta text-muted">{limit === null ? "from Stage" : `Auto starts under ${limit}`}</dd>
        </div>
      )}
    </dl>
  );
}

function Total({ reading: r }: { reading: MachineReading }) {
  return (
    <div className={CELL}>
      <dt className="label-caps">{r.key}</dt>
      <dd className={FIGURE}>{r.value}</dd>
      <dd><LoadMeter resource={r.key} percent={r.percent} /></dd>
      <dd className="font-mono text-meta text-muted tabular">{r.detail}</dd>
    </div>
  );
}

/** Its connected harnesses and how each stands; a machine that is away has them waiting for it. */
function Harnesses({ machine: m }: { machine: Machine }) {
  const status = useStatusItems();
  const here = new Set(m.connections.map((c) => String(c.id)));
  const items = status.items.filter((i) => here.has(i.key));
  return (
    <Panel title="Harnesses" flush actions={<TextLink to={machinePath(m.id, "harnesses")} variant="hover" className="text-small">Manage</TextLink>}>
      {items.length === 0 ? <Muted className="block px-3 py-2">{status.loaded ? "None connected." : "Checking"}</Muted> : (
        <RowList label={`Harnesses on ${m.label}`}>
          {items.map((i) => {
            const state = ownState(i);
            return (
              <Row key={i.key} className="flex items-center justify-between gap-3 text-ui">
                {i.harness === undefined ? i.name : (
                  <TextLink to={connectionSettingsPath(Number(i.key))} className="min-w-0"><HarnessLabel kind={i.harness} /></TextLink>
                )}
                {state === null ? <StateText tone="idle">waiting</StateText> : <StateText tone={i.tone}>{state}</StateText>}
              </Row>
            );
          })}
        </RowList>
      )}
    </Panel>
  );
}

/** Projects shown before Show all. */
const FEW = 6;

function ProjectsHere({ machine: m }: { machine: Machine }) {
  const groups = useProjectGroups();
  const [all, setAll] = useState(false);
  const here = (groups.data?.groups ?? []).filter((g) => g.archivedAt === null).flatMap((g) => {
    const paths = g.members.filter((w) => w.machineId === m.id && w.catalogState === "listed").map((w) => w.path);
    return paths.length === 0 ? [] : [{ project: g, paths: [...new Set(paths)] }];
  }).toSorted((a, b) => (b.project.lastActivityAt ?? "").localeCompare(a.project.lastActivityAt ?? "") || a.project.title.localeCompare(b.project.title));
  return (
    <Panel title="Projects here" meta={here.length === 0 ? undefined : here.length} flush>
      <QueryState isPending={groups.isPending} error={groups.error} hasData={groups.data !== undefined}>
        {here.length === 0 ? <Muted className="block px-3 py-2">No project has a folder here.</Muted> : (
          <RowList label={`Projects on ${m.label}`}>
            {(all ? here : here.slice(0, FEW)).map(({ project, paths }) => (
              <Row key={project.id} className="flex flex-col gap-0.5">
                <TextLink to={`/projects/${project.id}`} className="inline-flex max-w-full items-center gap-1.5 self-start text-ui font-medium wrap-anywhere">
                  <ProjectIcon id={project.id} title={project.title} /> <span className="min-w-0">{project.title}</span>
                </TextLink>
                {paths.map((p) => <span key={p} title={p} className="truncate font-mono text-meta-sm text-muted">{p}</span>)}
              </Row>
            ))}
          </RowList>
        )}
        {here.length > FEW ? (
          <div className="border-t border-line px-1 py-1">
            <Button small variant="ghost" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${here.length}`}</Button>
          </div>
        ) : null}
      </QueryState>
    </Panel>
  );
}

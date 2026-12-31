// /machines (DESIGN.md "Machines"): every machine as a row that leads to its page, then what no machine has any more
// (previous connections) and the keys that join new ones.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useId, useState, type ReactNode } from "react";
import { Navigate } from "react-router";
import { invalidateWork, keys, useEnrollmentKeys, useHarnesses, useMachines, useUpdateMachines } from "../api/queries.ts";
import type { Machine } from "../api/types.ts";
import { useActiveTeam } from "../components/access/SessionContext.ts";
import { AddMachineDrawer } from "../components/AddMachine.tsx";
import { PreviousConnections, useClearTarget, usePreviousConnections, useTargetConnection } from "../components/ConnectionRows.tsx";
import { EnrollmentKeysPanel } from "../components/EnrollmentKeys.tsx";
import { useBrokenConnections, useMachineAttention } from "../components/MachineAttention.ts";
import { attentionText } from "../lib/machineState.ts";
import { MachineRows } from "../components/MachineList.tsx";
import { MACHINES_META } from "../components/PageSkeletons.tsx";
import { Alert, Button, DisclosureButton, EmptyState, ErrorText, Hint, PageHeader, QueryState, TextLink } from "../components/ui.tsx";
import { harnessStatusKeys } from "../harnesses/index.ts";
import { dateTime } from "../lib/format.ts";
import { connectionRowPath, machinePath } from "../lib/machinePages.ts";
import { rowUpdateAction } from "../lib/machines.ts";
import { ownsMachine } from "../lib/sharing.ts";
import { useApi } from "../platform/context.tsx";

export function MachinesPage() {
  const { machines, data, isPending, error } = useMachines();
  const harnesses = useHarnesses();
  const team = useActiveTeam()?.team.name ?? null;
  const target = useTargetConnection();
  useClearTarget();
  const [adding, setAdding] = useState(false);
  const sync = useSync();
  const updateAll = useUpdateMachines();
  // Retries stay one by one: that update already failed there.
  const updatable = machines.filter((m) => ownsMachine(m) && rowUpdateAction(m) === "update");
  // A link that knows only the connection.
  const row = target === null ? null : connectionRowPath(machines, target);
  if (row !== null) return <Navigate to={row} replace />;
  const summary = data === undefined ? (isPending ? MACHINES_META : undefined) : <Summary machines={machines} />;
  const actions = (
    <>
      {updatable.length > 1 || updateAll.isPending ? (
        <Button busy={updateAll.isPending} onClick={() => updateAll.mutate(updatable.map((m) => m.id))}
          title={`Update ${updatable.map((m) => m.label).join(", ")}. Running sessions keep going.`}>
          Update {updatable.length} workers
        </Button>
      ) : null}
      <Button busy={sync.isPending} onClick={() => sync.mutate()} title="Refresh workspace inventory and tracked sessions (also every 5 minutes)">
        Sync now
      </Button>
      <Button variant="primary" onClick={() => setAdding(true)}>
        Add machine
      </Button>
    </>
  );
  return (
    <>
      <PageHeader title="Machines" tabRoot meta={summary} actions={actions} />
      <div className="mb-3.5 flex flex-col gap-3 lg:hidden">
        <p className="font-mono text-detail text-muted"><span className="font-bold text-fg">{"//"}</span> {summary}</p>
        <div className="flex flex-wrap gap-2 [&>button]:flex-1">{actions}</div>
      </div>
      <div className="flex flex-col gap-3.5">
        {sync.data === undefined ? null : (
          <Alert tone="plain">
            Synced <span className="tabular font-mono">{sync.data.projects}</span> projects,{" "}
            <span className="tabular font-mono">{sync.data.sessions}</span> sessions at <span className="font-mono">{dateTime(sync.data.finishedAt)}</span>.
            {sync.data.unavailableConnections?.map((id) => <p key={id}>{harnesses.name(id)} could not finish syncing. Check it on its machine.</p>)}
          </Alert>
        )}
        <ErrorText error={sync.error} />
        {updateAll.data === undefined || updateAll.data.length === 0 ? null : (
          <Alert tone="bad">
            {updateAll.data.map((f) => <p key={f.id}>{machines.find((m) => m.id === f.id)?.label ?? `Machine ${f.id}`} did not update: {f.error}</p>)}
          </Alert>
        )}
        <QueryState isPending={isPending} error={error} hasData={data !== undefined}>
          {machines.length === 0 ? (
            // Teams v1 only: a personal or pre-Teams server always lists its own machine.
            <EmptyState className="rounded-panel border border-line bg-surface px-3 py-3">
              No machines you can use{team === null ? "" : ` in ${team}`}. Add one, or ask a teammate to share theirs.
            </EmptyState>
          ) : <MachineRows machines={machines} />}
        </QueryState>
        <Hint>Stage Worker connects out to the main machine. Harness credentials stay on each machine.</Hint>
        <PreviousFold machines={machines} target={target} />
        <KeysFold />
      </div>
      {adding ? <AddMachineDrawer onClose={() => setAdding(false)} /> : null}
    </>
  );
}


function useSync() {
  const api = useApi();
  const qc = useQueryClient();
  const harnesses = useHarnesses();
  return useMutation({
    mutationFn: api.sync,
    onSuccess: async () => {
      // Every harness's status: a sync may change what it reports (a harness's first full sync).
      const statuses = harnessStatusKeys(harnesses.descriptors.map((d) => d.kind)).map((queryKey) => qc.invalidateQueries({ queryKey }));
      await Promise.all([invalidateWork(qc), qc.invalidateQueries({ queryKey: keys.projects }), ...statuses]);
    },
  });
}

const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? "" : "s"}`;

function Summary({ machines }: { machines: readonly Machine[] }) {
  const attention = useMachineAttention();
  const brokenOn = useBrokenConnections();
  const online = machines.filter((m) => m.online).length;
  const counted = machines.flatMap((m) => m.load?.activeRuns ?? []);
  const [first] = attention.machines;
  return (
    <>
      {count(machines.length, "machine")}, {online} online
      {counted.length === 0 ? null : ` · ${counted.reduce((a, b) => a + b, 0)} active`}
      {first === undefined ? null : (
        <>
          {" · "}
          <TextLink to={machinePath(first.id, brokenOn(first).length > 0 && first.status === "online" ? "harnesses" : "overview")} variant="rest" className={attention.tone === "bad" ? "text-bad" : "text-need-fg"}>
            {attentionText(attention.machines.length)}
          </TextLink>
        </>
      )}
    </>
  );
}

/** A folded part of the page under the machines. */
function Fold({ label, count: n, open: opened = false, children }: { label: string; count: number; open?: boolean; children: ReactNode }) {
  const [open, setOpen] = useState(opened);
  const id = useId();
  return (
    <section aria-label={label} className="flex flex-col gap-2">
      <DisclosureButton open={open} aria-controls={id} onClick={() => setOpen(!open)} className="min-h-control self-start text-small text-muted hover:text-fg">
        {label} <span className="font-mono text-meta tabular">{n}</span>
      </DisclosureButton>
      {open ? <div id={id}>{children}</div> : null}
    </section>
  );
}

function PreviousFold({ machines, target }: { machines: readonly Machine[]; target: number | null }) {
  const previous = usePreviousConnections();
  if (previous.length === 0) return null;
  const targeted = previous.some((c) => c.id === target);
  return <Fold key={String(targeted)} label="Previous connections" count={previous.length} open={targeted}><PreviousConnections machines={machines} /></Fold>;
}

function KeysFold() {
  return <Fold label="Enrollment keys" count={useEnrollmentKeys().keys.length}><EnrollmentKeysPanel /></Fold>;
}

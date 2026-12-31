// A machine's load on its page (DESIGN.md "Machine load"): its history, the run limit for Auto, and the Dashboard's alert. Logic: lib/machineLoad.ts, lib/loadHistory.ts. API: docs/api/machines.md "Machine load".
import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { keys, useLoadHistory, useMachines } from "../api/queries.ts";
import type { Machine } from "../api/types.ts";
import type { LoadRange } from "../lib/loadHistory.ts";
import { coresText, memoryText, noReadings, overloadText } from "../lib/machineLoad.ts";
import { machinePath } from "../lib/machinePages.ts";
import { useApi } from "../platform/context.tsx";
import { LoadCharts } from "./LoadHistory.tsx";
import { MachineText } from "./MachineText.tsx";
import { Alert, Combobox, ErrorText, Muted, Panel, Segmented, Skeleton, TextLink } from "./ui.tsx";

const RUN_LIMITS = [1, 2, 3, 4, 5, 6, 8, 10];

/** Runs that hold back Auto starts on this machine (docs/adr/0040-auto-machine.md). Work placed here by hand always starts. */
export function RunLimitPanel({ machine: m }: { machine: Machine }) {
  const api = useApi();
  const qc = useQueryClient();
  const save = useMutation({
    mutationFn: (limit: number) => api.setMachineRunLimit(m.id, limit === 0 ? null : limit),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.machines }),
  });
  const limit = save.isPending ? save.variables : m.runLimit ?? 0;
  const runs = m.load?.activeRuns ?? 0;
  const options = [{ value: "0", label: "No limit" }, ...[...new Set([...RUN_LIMITS, ...(limit === 0 ? [] : [limit])])].toSorted((a, b) => a - b).map((n) => ({ value: String(n), label: `Up to ${n} run${n === 1 ? "" : "s"}` }))];
  return (
    <Panel title="Auto tasks">
      <div className="flex min-h-control flex-wrap items-center gap-x-3 gap-y-1.5">
        <span className="shrink-0 text-detail text-muted" title="Tasks set to Auto start here only below this many runs. Tasks you place here yourself always start.">Auto tasks here</span>
        <Combobox small className="w-32 shrink-0 max-md:w-40" value={String(limit)} options={options} listLabel="Run limit" searchable={false} aria-label={`Most Auto runs on ${m.label}`} onChange={(v) => save.mutate(Number(v))} />
        <span className="ml-auto font-mono text-meta text-muted tabular">
          {limit === 0 ? null : <><span className="text-fg">{runs} of {limit}</span> runs{runs >= limit ? ", busy" : ""}</>}
        </span>
        {save.error === null ? null : <div className="basis-full"><ErrorText error={save.error} /></div>}
      </div>
    </Panel>
  );
}

const RANGES: readonly { value: LoadRange; label: string }[] = [{ value: "1h", label: "1h" }, { value: "24h", label: "24h" }, { value: "7d", label: "7d" }];

/** A machine's load over time. A machine that is away opens on the week, where its last readings are. */
export function MachineLoadPanel({ machine: m }: { machine: Machine }) {
  const [range, setRange] = useState<LoadRange>(m.status === "online" ? "24h" : "7d");
  // Older servers and workers keep none.
  const kept = m.load !== undefined && m.load.unknownReason !== "unsupported";
  const history = useLoadHistory(m.id, range, kept);
  if (!kept) {
    const reason = noReadings(m);
    return reason === null ? null : <Panel title="Load"><Muted>{reason}</Muted></Panel>;
  }
  const { cpu, memory, activeRuns } = m.load ?? {};
  return (
    <Panel title="Load" actions={<Segmented small label="Time range" options={RANGES} value={range} onChange={setRange} />}>
      {history.isError && history.data === undefined ? <ErrorText error={history.error} />
        : history.data === undefined ? <Skeleton label="Loading load history"><div className="h-80" /></Skeleton>
        : (
          <LoadCharts key={range} slots={history.data} range={range}
            cpuNow={cpu === undefined ? null : `${Math.round(cpu.usedPercent)}% of ${coresText(cpu.cores)}`}
            memoryNow={memory === undefined ? null : memoryText(memory)}
            runsNow={activeRuns === undefined ? null : `${activeRuns} now`} />
        )}
    </Panel>
  );
}

/** Dashboard: one alert per overloaded machine, linking to its page. */
export function OverloadNotices() {
  const { machines } = useMachines();
  const over = machines.flatMap((m) => {
    const text = overloadText(m);
    return text === null ? [] : [{ machine: m, text }];
  });
  if (over.length === 0) return null;
  return (
    <div className="mb-3.5 flex flex-col gap-2 max-lg:mt-3.5">
      {over.map(({ machine, text }) => (
        <Alert key={machine.id} tone="bad">
          <MachineText text={text} machine={machine.label} />. <TextLink variant="rest" to={machinePath(machine.id)}>See stats</TextLink>
        </Alert>
      ))}
    </div>
  );
}

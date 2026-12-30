// A machine's load in its Settings › Connections drawer (DESIGN.md "Machine load"): the verdict, why, the numbers and the
// last day. Logic: lib/machineLoad.ts, lib/loadHistory.ts. API: docs/api/machines.md "Machine load".
import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useSearchParams } from "react-router";
import { keys, useLoadHistory, useMachines, useTasks } from "../api/queries.ts";
import type { Machine, TaskState } from "../api/types.ts";
import type { LoadRange } from "../lib/loadHistory.ts";
import { gb, loadView, machineStatsPath, memoryUsedPercent, overloadText, type LoadFigure } from "../lib/machineLoad.ts";
import { useNow } from "../lib/now.ts";
import { useApi } from "../platform/context.tsx";
import { LoadCharts } from "./LoadHistory.tsx";
import { MachineText } from "./MachineText.tsx";
import { Alert, Combobox, ErrorText, Marker, Panel, Segmented, Skeleton, TextLink, cx, toneClass } from "./ui.tsx";

/** The machine whose settings `?machine=` opens (a Dashboard alert's See stats). */
export function useTargetMachine(): number | null {
  const [params] = useSearchParams();
  const id = Number(params.get("machine") ?? Number.NaN);
  return Number.isInteger(id) ? id : null;
}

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

const RANGES: readonly { value: LoadRange; label: string }[] = [{ value: "1h", label: "1h" }, { value: "24h", label: "24h" }];

/** A machine's load, in its settings drawer: the verdict and why, the numbers, then the last day or hour. */
export function MachineLoadPanel({ machine }: { machine: Machine }) {
  // The minute the reason's "for 6m" shows.
  const now = useNow(60_000, machine.load !== undefined && machine.load.level !== "ok");
  const [range, setRange] = useState<LoadRange>("24h");
  const view = loadView(machine, now);
  if (view === null) return null;
  const read = view.figures.length > 0;
  return (
    <Panel title="Load" flush actions={read ? <Segmented small label="Time range" options={RANGES} value={range} onChange={setRange} /> : undefined}>
      <div className="flex flex-wrap items-center gap-x-3.5 gap-y-1 px-3 py-2">
        <span className="flex min-w-0 flex-1 basis-56 items-center gap-2 text-detail">
          <Marker tone={view.tone} />
          <span className="min-w-0 wrap-anywhere text-muted">
            {view.word === null ? null : <span className="font-medium text-fg">{view.word}</span>}
            {view.word === null || view.text === null ? null : " · "}
            {view.text}
          </span>
        </span>
        <LoadFigures figures={view.figures} />
      </div>
      {read ? <History machine={machine} range={range} /> : null}
    </Panel>
  );
}

/** "cpu 62%  mem 27%  disk 143 GB free  6 runs", the one behind the level in its tone; nothing without a reading. */
export function LoadFigures({ figures, className }: { figures: readonly LoadFigure[]; className?: string }) {
  if (figures.length === 0) return null;
  return (
    <span className={cx("flex flex-wrap items-center gap-x-3.5 gap-y-1 font-mono text-meta text-muted tabular", className)}>
      {figures.map((f) => <Figure key={f.key} figure={f} />)}
    </span>
  );
}

function Figure({ figure: f }: { figure: LoadFigure }) {
  return (
    <span className="whitespace-nowrap">
      {f.before}
      <span className={f.tone === null ? "text-fg" : cx(toneClass(f.tone), "text-(--cf)")}>{f.value}</span>
      {f.after}
    </span>
  );
}

function History({ machine: m, range }: { machine: Machine; range: LoadRange }) {
  const history = useLoadHistory(m.id, range);
  const { cpu, memory, disk, activeRuns } = m.load ?? {};
  return (
    <div className="flex flex-col gap-3 border-t border-line px-3 py-3">
      {history.isError && history.data === undefined ? <ErrorText error={history.error} />
        : history.data === undefined ? <Skeleton label="Loading load history"><div className="h-80" /></Skeleton>
        : (
          <LoadCharts key={range} slots={history.data} range={range}
            cpuNow={cpu === undefined ? null : `${Math.round(cpu.usedPercent)}% of ${cores(cpu.cores)}`}
            memoryNow={memory === undefined ? null : `${gb(memory.totalBytes - memory.availableBytes)} of ${gb(memory.totalBytes)}${memory.limited === true ? " limit" : ""}`}
            runsNow={activeRuns === undefined ? null : `${activeRuns} now`} />
        )}
      <dl className="grid grid-cols-[4.5rem_minmax(0,1fr)] items-baseline gap-x-3 gap-y-1 text-small">
        {disk === undefined ? null : (
          <>
            <dt className="label-caps">disk</dt>
            <dd>{gb(disk.freeBytes)} free <span className="font-mono text-meta text-muted tabular">of {gb(disk.totalBytes)}, {Math.round(memoryUsedPercent({ totalBytes: disk.totalBytes, availableBytes: disk.freeBytes }))}% used</span></dd>
          </>
        )}
        <RunsHere machine={m} />
      </dl>
    </div>
  );
}

const cores = (n: number) => `${Number(n.toFixed(1))} core${n === 1 ? "" : "s"}`;

const ACTIVE_STATES: readonly TaskState[] = ["launching", "running", "needs_input"];

/** The runs using this machine now, as far as the viewer may see them. */
function RunsHere({ machine: m }: { machine: Machine }) {
  const tasks = useTasks({ state: [...ACTIVE_STATES], completed: false });
  const connections = new Set(m.connections.map((c) => c.id));
  const here = (tasks.data?.tasks ?? []).filter((t) => t.connectionId !== null && connections.has(t.connectionId));
  if (here.length === 0) return null;
  return (
    <>
      <dt className="label-caps">runs</dt>
      <dd className="flex min-w-0 flex-wrap gap-x-3 gap-y-1">
        {here.map((t) => <TextLink key={t.id} to={`/tasks/${t.id}`} variant="rest" className="min-w-0 truncate">#{t.id} {t.title}</TextLink>)}
      </dd>
    </>
  );
}

/** Dashboard: one alert per overloaded machine, linking to its stats. */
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
          <MachineText text={text} machine={machine.label} />. <TextLink variant="rest" to={machineStatsPath(machine.id)}>See stats</TextLink>
        </Alert>
      ))}
    </div>
  );
}

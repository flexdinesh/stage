// Where a tree's Auto work is (DESIGN.md "Tree view"): each machine's live runs from this tree and whether it is busy, then what waits.
import { useMachines } from "../../api/queries.ts";
import type { Machine, Task } from "../../api/types.ts";
import { loadChip } from "../../lib/machineLoad.ts";
import { waitsForMachine } from "../../lib/launch.ts";
import { MachineName } from "../MachineLabel.tsx";
import { Chip } from "../ui.tsx";

const LIVE = new Set(["launching", "running", "needs_input"]);

export function TreeSpread({ tasks }: { tasks: readonly Task[] }) {
  const { machines } = useMachines();
  const open = tasks.filter((t) => t.autoMachine === true && t.closedAt === null && t.acceptanceId === null);
  if (open.length === 0) return null;
  const live = open.filter((t) => LIVE.has(t.state));
  const waiting = open.filter((t) => waitsForMachine(t)).length;
  const later = open.length - live.length - waiting;
  const on = (m: Machine) => live.filter((t) => m.connections.some((c) => c.id === t.connectionId)).length;
  const here = machines.filter((m) => on(m) > 0);
  return (
    <div className="flex flex-wrap items-center gap-x-5 gap-y-1.5 border-t border-line px-3 py-2 text-small">
      <span className="font-medium">Machines</span>
      {here.map((m) => {
        const runs = m.load?.activeRuns ?? 0;
        const limit = m.runLimit ?? null;
        const load = loadChip(m);
        return (
          <span key={m.id} className="inline-flex items-center gap-2">
            <MachineName name={m.label} look={m} />
            <span className="font-mono text-meta text-muted tabular">
              <span className="text-fg">{on(m)} task{on(m) === 1 ? "" : "s"}</span>
              {limit === null ? null : <> · {runs >= limit ? "busy, " : ""}{runs} of {limit} runs</>}
            </span>
            {load === null ? null : <Chip tone={load.chipTone}>{load.chip}</Chip>}
          </span>
        );
      })}
      <span className="font-mono text-meta text-muted tabular lg:ml-auto">
        {[waiting === 0 ? null : `${waiting} waiting`, later === 0 ? null : `${later} not placed yet`].filter((s) => s !== null).join(" · ")}
      </span>
    </div>
  );
}

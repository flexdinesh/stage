// Where work runs, named by machine (DESIGN.md "Tree row", "Task row"): connections map to their machines' labels,
// this machine first. Empty until the connections and machines load, so a row never flashes `Machine #id`.
import { useHarnesses, useMachines } from "../api/queries.ts";
import { connectionMachines } from "../lib/projectGroups.ts";
import { machinesText } from "./DuplicateHint.tsx";
import { IconMachine } from "./icons.tsx";
import { cx } from "./ui.tsx";

/** The machine labels of these connections; empty while connections or machines load. */
export function useConnectionMachines(): (connectionIds: readonly number[]) => string[] {
  const harnesses = useHarnesses();
  const machines = useMachines();
  const known = machines.data !== undefined || machines.isError;
  return (ids) => (harnesses.loaded && known ? connectionMachines(ids, (id) => harnesses.connection(id)?.machineId, machines.machines) : []);
}

/**
 * Machine glyph then `studio` or `studio +1` in muted mono; the full list is its title, unless `title` is false (an
 * enclosing element carries the tooltip). Nothing for none.
 */
export function MachinesLabel({ machines, title = true, className }: { machines: readonly string[]; title?: boolean; className?: string }) {
  if (machines.length === 0) return null;
  const all = machines.join(", ");
  return (
    <span title={title ? all : undefined} className={cx("inline-flex min-w-0 items-center gap-1 text-[color-mix(in_srgb,var(--muted)_85%,var(--bg))]", className)}>
      <IconMachine />
      <span aria-hidden className="min-w-0 truncate">{machinesText(machines)}</span>
      <span className="sr-only">on {all}</span>
    </span>
  );
}

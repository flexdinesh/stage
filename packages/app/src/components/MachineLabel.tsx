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
 * One machine's name as the UI shows it anywhere, prose included: the machine glyph, then the name, kept together on
 * one line. It takes the surrounding color and font, and its baseline from the name (an inline flex box otherwise takes
 * it from the glyph's bottom edge), so the name sits on the line's baseline with no vertical-align nudge. `srPrefix`
 * gives screen readers the word the glyph stands for (the run line's "on").
 */
export function MachineName({ name, srPrefix, className }: { name: string; srPrefix?: string; className?: string }) {
  return (
    <span className={cx("inline-flex max-w-full items-center gap-1 whitespace-nowrap", className)}>
      <IconMachine />
      {srPrefix === undefined ? null : <span className="sr-only">{srPrefix} </span>}
      <span className="min-w-0 self-baseline truncate">{name}</span>
    </span>
  );
}

/**
 * Machine glyph then `studio` or `studio +1` in muted mono; the full list is its title, unless `title` is false (an
 * enclosing element carries the tooltip). Nothing for none. Its baseline is the text's, like MachineName. `ink` sets it
 * in Ink Text, as a task row's run line names its machine (tree rows).
 */
export function MachinesLabel({ machines, title = true, ink = false, className }: { machines: readonly string[]; title?: boolean; ink?: boolean; className?: string }) {
  if (machines.length === 0) return null;
  const all = machines.join(", ");
  return (
    <span title={title ? all : undefined} className={cx("inline-flex min-w-0 items-center gap-1", ink ? "text-fg" : "text-[color-mix(in_srgb,var(--muted)_85%,var(--bg))]", className)}>
      <IconMachine />
      <span aria-hidden className="min-w-0 self-baseline truncate">{machinesText(machines)}</span>
      <span className="sr-only">on {all}</span>
    </span>
  );
}

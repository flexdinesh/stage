// Where work runs, named by machine (DESIGN.md "Tree row", "Task row"): connections map to their machines' labels,
// this machine first. Empty until the connections and machines load, so a row never flashes `Machine #id`.
import { useHarnesses, useMachines } from "../api/queries.ts";
import { machineColorClass, machineIcon, type MachineLook } from "../lib/machines.ts";
import { connectionMachines, recentFirst, type MachineNames } from "../lib/projectGroups.ts";
import { IconAutoMachine, IconMachine } from "./icons.tsx";
import { cx } from "./ui.tsx";

/**
 * The machines of these connections, those of `recent` connections first in its order; empty while connections or
 * machines load.
 */
export function useConnectionMachines(): (connectionIds: readonly number[], recent?: readonly number[]) => MachineNames {
  const harnesses = useHarnesses();
  const machines = useMachines();
  const known = machines.data !== undefined || machines.isError;
  const machineOf = (id: number) => harnesses.connection(id)?.machineId;
  return (ids, recent = []) => {
    if (!harnesses.loaded || !known) return [];
    return recentFirst(connectionMachines(ids, machineOf, machines.machines), recent.flatMap((id) => machineOf(id) ?? []));
  };
}

/**
 * A machine's icon (DESIGN.md "Machine icons"): its operating system's logo or its form factor, in its
 * color, the only place that color shows. A monitor until it reports either, the surrounding text's color without a preset (or without a `look`: no one
 * machine). Decorative: the name is always beside it, in the same font size, and `machine-icon` (index.css) centers the
 * icon on its letters.
 */
export function MachineIcon({ look }: { look?: MachineLook | undefined }) {
  return (
    <span aria-hidden className={cx("machine-icon", machineColorClass(look?.color))}>
      <IconMachine icon={machineIcon(look)} />
    </span>
  );
}

/**
 * One machine's name as the UI shows it anywhere, prose included: its icon (MachineIcon), then the name, kept
 * together on one line. The name takes the surrounding color and font, and gives the line its baseline (flex otherwise
 * takes it from the icon's bottom edge), so the name sits on the line's baseline with no vertical-align nudge. `srPrefix`
 * gives screen readers the word the icon stands for (the run line's "on").
 */
export function MachineName({ name, look, srPrefix, className }: { name: string; look: MachineLook | undefined; srPrefix?: string; className?: string }) {
  return (
    <span className={cx("inline-flex max-w-full items-center gap-1 whitespace-nowrap", className)}>
      <MachineIcon look={look} />
      {srPrefix === undefined ? null : <span className="sr-only">{srPrefix} </span>}
      <span className="min-w-0 self-baseline truncate">{name}</span>
    </span>
  );
}

/** Auto's line in a machine picker: what Stage does with the choice. */
export const AUTO_DETAIL = "Stage picks one that isn't busy";

/** Auto in a machine's place (docs/adr/0040-auto-machine.md): Stage picks the machine when the task starts. */
export function AutoMachineName({ srPrefix, className }: { srPrefix?: string; className?: string }) {
  return (
    <span className={cx("inline-flex items-center gap-1 whitespace-nowrap", className)}>
      <span className="machine-icon"><IconAutoMachine /></span>
      {srPrefix === undefined ? null : <span className="sr-only">{srPrefix} </span>}
      Auto
    </span>
  );
}

/**
 * Machine glyph then `studio` or `studio +1` with a neutral count; the full list is its title, unless `title` is false (an
 * enclosing element carries the tooltip). Nothing for none. Its baseline is the text's, like MachineName. `ink` sets it
 * in Ink Text, as a task row's run line names its machine (tree rows).
 */
export function MachinesLabel({ machines, title = true, ink = false, className }: { machines: MachineNames; title?: boolean; ink?: boolean; className?: string }) {
  const [first] = machines;
  if (first === undefined) return null;
  const all = machines.map((m) => m.label).join(", ");
  const neutral = ink ? "text-fg" : "text-[color-mix(in_srgb,var(--muted)_85%,var(--bg))]";
  return (
    <span title={title ? all : undefined} className={cx("inline-flex min-w-0 items-center gap-1", neutral, className)}>
      <MachineIcon look={first} />
      <span aria-hidden className="min-w-0 self-baseline truncate">{first.label}</span>
      {machines.length > 1 ? <span aria-hidden className={"shrink-0"}>+{machines.length - 1}</span> : null}
      <span className="sr-only">on {all}</span>
    </span>
  );
}

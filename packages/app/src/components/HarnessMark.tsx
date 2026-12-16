// Harness brand marks: a task's one harness, or the row of harnesses a project or tree runs on. Each harness draws its
// own mark (its registry entry's `Mark`); these name it for hover and screen readers. A harness named in text leads
// with its mark (HarnessLabel), and a connection pairs it with its machine (ConnectionLabel).
import { useMemo } from "react";
import { useHarnesses } from "../api/queries.ts";
import type { Harness, Machine } from "../api/types.ts";
import { harnessSlots } from "../harnesses/index.ts";
import { distinctLabel } from "../lib/projectGroups.ts";
import { MachineName } from "./MachineLabel.tsx";
import { cx } from "./ui.tsx";

/**
 * One harness's mark, named by its title (`label` false: decorative, beside text that already names it). Nothing for
 * null (no harness yet): no harness has a mark to draw.
 */
export function HarnessMark({ kind, size = 12, label = true, className }: { kind: Harness | null; size?: number; label?: boolean; className?: string | undefined }) {
  const { kindName } = useHarnesses();
  const { Mark } = harnessSlots(kind);
  const name = kindName(kind);
  if (kind === null) return null;
  return (
    <span
      role={label ? "img" : undefined}
      aria-label={label ? name : undefined}
      aria-hidden={label ? undefined : true}
      title={label ? name : undefined}
      className={cx("inline-flex shrink-0", className)}
    >
      <Mark size={size} />
    </span>
  );
}

/**
 * One harness named as the UI shows it anywhere, prose included: its mark (decorative), then its name, kept together on
 * one line, like MachineName. It takes the surrounding color and font, and its baseline from the name (an inline flex
 * box otherwise takes it from the mark's bottom edge), so the name sits on the line's baseline with no vertical-align
 * nudge. Dense rows show the mark alone (HarnessMark).
 */
export function HarnessLabel({ kind, className }: { kind: Harness; className?: string | undefined }) {
  const { kindName } = useHarnesses();
  return (
    <span className={cx("inline-flex max-w-full items-center gap-1 whitespace-nowrap", className)}>
      <HarnessMark kind={kind} label={false} />
      <span className="min-w-0 self-baseline truncate">{kindName(kind)}</span>
    </span>
  );
}

/**
 * A connection named anywhere: its harness (HarnessLabel), its machine (MachineName) when known, then its label in
 * muted text only when that names neither (lib/projectGroups.ts distinctLabel), so the default label never repeats the
 * machine.
 */
export function ConnectionLabel({ kind, machine, label, className }: { kind: Harness; machine: Pick<Machine, "label" | "color" | "icon" | "formFactor"> | undefined; label?: string | undefined; className?: string | undefined }) {
  const { kindName } = useHarnesses();
  const extra = distinctLabel(label, kindName(kind), machine?.label);
  return (
    <span className={className}>
      <HarnessLabel kind={kind} />
      {machine === undefined ? null : <> · <MachineName name={machine.label} look={machine} /></>}
      {extra === undefined ? null : <span className="text-muted"> {extra}</span>}
    </span>
  );
}

/**
 * The harnesses a project or tree runs on, as an overlapped stack in the server's harness order: each mark after the
 * first tucks 2px under the one before, its covered edge masked off with a 1px gap, so the stack reads on any ground
 * and every mark keeps its shape at 12px.
 * Past `max` the rest fold into a `+n`. Nothing for none. One label names them all ("Runs on T3 Code, Codex").
 * A zero-width strut in the surrounding font gives the stack a text baseline, so in prose and baseline rows the marks
 * center on the line instead of standing on the baseline.
 */
export function HarnessMarks({ kinds, size = 12, max = 3, className }: { kinds: readonly Harness[]; size?: number; max?: number; className?: string }) {
  const { kindName } = useHarnesses();
  if (kinds.length === 0) return null;
  const shown = kinds.slice(0, max);
  const rest = kinds.length - shown.length;
  const label = `Runs on ${kinds.map(kindName).join(", ")}`;
  return (
    <span role="img" aria-label={label} title={label} className={cx("inline-flex shrink-0 items-center", className)}>
      {shown.map((k, i) => (
        <HarnessMark key={k} kind={k} size={size} label={false} className={i === 0 ? undefined : "-ml-0.5 mark-tucked"} />
      ))}
      <span aria-hidden className="w-0 self-baseline overflow-hidden">{"\u200b"}</span>
      {rest > 0 ? <span className="ml-1 font-mono text-label text-muted tabular">+{rest}</span> : null}
    </span>
  );
}

/** Harness kinds in the server's order, for `lib/harnessSets.ts`; stable while the descriptors are. */
export function useHarnessOrder(): Harness[] {
  const { descriptors } = useHarnesses();
  return useMemo(() => descriptors.map((d) => d.kind), [descriptors]);
}

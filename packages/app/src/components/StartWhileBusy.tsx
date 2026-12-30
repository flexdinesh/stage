// The question Start asks before it puts work on a busy machine (lib/busyStart.ts); the launch gate opens it for every Start.
import { busyQuestion, type BusyStart } from "../lib/busyStart.ts";
import { MachineName } from "./MachineLabel.tsx";
import { ConfirmDialog } from "./ui.tsx";

export function StartWhileBusy({ state: b, onConfirm, onCancel }: { state: BusyStart; onConfirm: () => void; onCancel: () => void }) {
  const { text, machine } = busyQuestion(b);
  const one = b.total === 1;
  const then = b.auto && one ? `${b.target.label} has the fewest runs.` : one ? "It starts right away, on top of what runs there now." : "They start right away, on top of what runs there now.";
  return (
    <ConfirmDialog
      title={text}
      heading={machine === null ? undefined : <><MachineName name={machine.label} look={machine} />{text.slice(machine.label.length)}</>}
      danger={false}
      confirmLabel={b.auto && one ? `Start on ${b.target.label}` : "Start anyway"}
      cancelLabel={b.waits ? "Keep waiting" : "Cancel"}
      onConfirm={onConfirm}
      onCancel={onCancel}
    >
      <ul className="overflow-clip rounded-control border border-line-strong">
        {b.machines.map(({ machine: m, why }) => (
          <li key={m.id} className="flex items-baseline justify-between gap-3 border-line px-2.5 py-2 not-first:border-t">
            <MachineName name={m.label} look={m} className="min-w-0 text-fg" />
            <span className="text-right font-mono text-meta text-muted tabular">{why}</span>
          </li>
        ))}
      </ul>
      <p>{then}{b.waits ? ` Keep waiting and Stage starts ${one ? "it" : "them"} when a machine is free.` : ""}</p>
    </ConfirmDialog>
  );
}

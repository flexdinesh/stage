// A sentence built as text (a lib reason, alert or guide) that names machines: shown with the machine glyph on each
// whole-word mention (MachineName). Its tooltips and error strings keep the plain text.
import type { ReactNode } from "react";
import { useMachines } from "../api/queries.ts";
import { MachineName } from "./MachineLabel.tsx";

const WORD = /[\p{L}\p{N}_]/u;

/** The first whole-word mention of `name` in `text` at or after `from`; -1 for none. */
function mention(text: string, name: string, from: number): number {
  for (let at = text.indexOf(name, from); at >= 0; at = text.indexOf(name, at + 1)) {
    if (!WORD.test(text.charAt(at - 1)) && !WORD.test(text.charAt(at + name.length))) return at;
  }
  return -1;
}

/** `text` with each whole-word mention of `machine` (or of each one listed) drawn as MachineName; as is for none. */
export function MachineText({ text, machine }: { text: string; machine: string | readonly string[] | undefined }) {
  const { machines } = useMachines();
  const names = (typeof machine === "string" ? [machine] : machine ?? []).filter((n) => n !== "");
  const parts: ReactNode[] = [];
  let from = 0;
  for (;;) {
    // The earliest mention of any name; the longest name where two start together.
    let next: { at: number; name: string } | null = null;
    for (const name of names) {
      const at = mention(text, name, from);
      if (at >= 0 && (next === null || at < next.at || (at === next.at && name.length > next.name.length))) next = { at, name };
    }
    if (next === null) break;
    // Plain prose has no machine id. Never guess when two machines share the name.
    const { name } = next;
    const matches = machines.filter((m) => m.label === name);
    parts.push(text.slice(from, next.at), <MachineName key={next.at} name={name} color={matches.length === 1 ? matches[0]?.color : undefined} />);
    from = next.at + next.name.length;
  }
  if (parts.length === 0) return text;
  parts.push(text.slice(from));
  return <>{parts}</>;
}

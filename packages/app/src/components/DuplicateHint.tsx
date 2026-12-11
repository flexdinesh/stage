// A project's meta line (DESIGN.md "Project scope"): the machines its workspaces are on, then what tells it from
// same-named copies when its machines don't. A machine or harness hint adds nothing: the machines and the marks
// already differ.
import type { DuplicateHint } from "../lib/projectGroups.ts";
import { IconMachine } from "./icons.tsx";
import { cx } from "./ui.tsx";

/** The hint's words after a project's machines, or null when its machines or marks already tell it apart. */
export function hintSuffix(hint: DuplicateHint | undefined): string | null {
  if (hint === undefined || hint.kind === "machine" || hint.kind === "harness") return null;
  if (hint.kind === "empty") return "no workspace";
  return hint.text;
}

/** `studio`, or `studio +1` past one machine; a project with no workspace reads `no workspace`. */
export function machinesText(machines: readonly string[]): string {
  const [first] = machines;
  if (first === undefined) return "no workspace";
  return machines.length === 1 ? first : `${first} +${machines.length - 1}`;
}

/** The sidebar row's second line: machine glyph, its machines, then the hint's words. The full list is its title. */
export function ProjectMachineLine({ machines, hint, className }: {
  machines: readonly string[];
  hint: DuplicateHint | undefined;
  className?: string;
}) {
  // A project with no workspace says so once.
  const suffix = machines.length === 0 && hint?.kind === "empty" ? null : hintSuffix(hint);
  const join = (lead: string, sep: string) => (suffix === null ? lead : `${lead}${sep}${suffix}`);
  const all = machines.length === 0 ? machinesText(machines) : machines.join(", ");
  return (
    <span title={join(all, " · ")} className={cx("flex min-w-0 flex-1 items-center gap-1", className)}>
      {machines.length === 0 ? null : <IconMachine />}
      <span aria-hidden className="min-w-0 truncate">{join(machinesText(machines), " · ")}</span>
      <span className="sr-only">{join(machines.length === 0 ? all : `on ${all}`, ", ")}</span>
    </span>
  );
}

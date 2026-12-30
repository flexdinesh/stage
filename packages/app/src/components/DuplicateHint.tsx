// A project's meta line (DESIGN.md "Project scope"): the machines its workspaces are on, then what tells it from
// same-named copies when its machines don't. A machine or harness hint adds nothing: the machines and the marks
// already differ.
import type { DuplicateHint, MachineNames } from "../lib/projectGroups.ts";
import { MachinesLabel } from "./MachineLabel.tsx";
import { cx } from "./ui.tsx";

/** The hint's words after a project's machines, or null when its machines or marks already tell it apart. */
export function hintSuffix(hint: DuplicateHint | undefined): string | null {
  if (hint === undefined || hint.kind === "machine" || hint.kind === "harness") return null;
  if (hint.kind === "empty") return "no workspace";
  return hint.text;
}

/** The sidebar row's second line: machine glyph, its machines, then the hint's words. The full list is its title. */
export function ProjectMachineLine({ machines, hint, className }: {
  machines: MachineNames;
  hint: DuplicateHint | undefined;
  className?: string;
}) {
  // A project with no workspace says so once.
  const suffix = machines.length === 0 && hint?.kind === "empty" ? null : hintSuffix(hint);
  const all = machines.length === 0 ? "no workspace" : machines.map((m) => m.label).join(", ");
  return (
    <span title={suffix === null ? all : `${all} · ${suffix}`} className={cx("flex min-w-0 flex-1 items-center gap-1", className)}>
      {machines.length === 0 ? all : <MachinesLabel machines={machines} title={false} />}
      {suffix === null ? null : <span className="min-w-0 truncate">· {suffix}</span>}
    </span>
  );
}

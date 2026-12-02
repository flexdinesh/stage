// Which harnesses a project, tree or workspace group runs on, for its row of harness marks (components/HarnessMark.tsx).
import type { GroupWorkspace, Harness, ProjectBinding } from "../api/types.ts";

/**
 * Distinct kinds in `order` (the server's descriptor order); kinds it doesn't list follow, alphabetically, so a row
 * never reshuffles as data arrives.
 */
export function harnessSet(kinds: Iterable<Harness>, order: readonly Harness[]): Harness[] {
  const rank = (k: Harness) => {
    const i = order.indexOf(k);
    return i === -1 ? order.length : i;
  };
  return [...new Set(kinds)].toSorted((a, b) => rank(a) - rank(b) || a.localeCompare(b));
}

/** A project's harnesses: its bindings on live connections (a replaced connection's binding is history). */
export function projectHarnesses(bindings: readonly Pick<ProjectBinding, "harness" | "connectionActive">[], order: readonly Harness[]): Harness[] {
  return harnessSet(bindings.filter((b) => b.connectionActive).map((b) => b.harness), order);
}

/**
 * A project group's harnesses: its current workspaces' connections. `harnessOf` resolves a connection id to its kind
 * (null for an unknown or replaced one); retired, missing and archived workspaces don't count.
 */
export function groupHarnesses(
  members: readonly Pick<GroupWorkspace, "connectionId" | "catalogState">[],
  harnessOf: (connectionId: number) => Harness | null,
  order: readonly Harness[],
): Harness[] {
  const kinds: Harness[] = [];
  for (const m of members) {
    if (m.catalogState !== "listed") continue;
    const kind = harnessOf(m.connectionId);
    if (kind !== null) kinds.push(kind);
  }
  return harnessSet(kinds, order);
}

/** The harnesses a set of tasks ran on (a tree's members). */
export function taskHarnesses(tasks: readonly { harness: Harness }[], order: readonly Harness[]): Harness[] {
  return harnessSet(tasks.map((t) => t.harness), order);
}

// A machine's packages with their commands, as its Setup tab, Add harness and Manage read them (lib/packages.ts).
import { useState, type ReactNode } from "react";
import { ApiError } from "../api/client.ts";
import { useHarnesses, useMachineCommands, useMachinePackages } from "../api/queries.ts";
import type { Machine, MachineCommands, MachinePackage } from "../api/types.ts";
import { connectionRows } from "../lib/connectionRows.ts";
import { commandOwn } from "../lib/elevated.ts";
import { useNow } from "../lib/now.ts";
import { lastEnded, packageRun, packageView, serviceStarting, type PackageRun, type PackageView } from "../lib/packages.ts";
import { useSharedAccount } from "./access/SessionContext.ts";
import { commandsProblem } from "./MachineCommands.tsx";
import { errorText } from "./ui.tsx";

export interface PackageItem {
  p: MachinePackage;
  run: PackageRun | null;
  /** The machine has a connection to its harness. */
  connected: boolean;
  /** Its command ended and the machine has not said yet what came of it. */
  checking: boolean;
  /** Nobody knows what its last command did: the machine did not say. */
  unread: boolean;
  view: PackageView;
}

export interface Packages {
  enabled: boolean;
  commands: { data: MachineCommands | undefined; isPending: boolean; error: unknown };
  /** Undefined until they are read. */
  items: PackageItem[] | undefined;
  /** Its Stage is too old to say. */
  outdated: boolean;
  /** Why this page can't run commands there; null when it can. */
  problem: ReactNode;
  error: unknown;
  /** They are being read. */
  reading: boolean;
  check: () => void;
}

/** `enabled` false: nothing is read. */
export function usePackages(m: Machine, enabled = true): Packages {
  const commands = useMachineCommands(m.id, enabled);
  const harnesses = useHarnesses();
  const account = useSharedAccount()?.account.id;
  const now = useNow(5000, enabled);
  const { data } = commands;
  const own = (data?.commands ?? []).filter((c) => c.taskId === null && commandOwn(c, account));
  const last = lastEnded(own);
  const read = useMachinePackages(m.id, last, enabled && data?.support.available === true);
  // A failed read keeps the list, so a drawer stays where it is.
  const [known, setKnown] = useState<MachinePackage[] | undefined>(undefined);
  const fresh = read.data?.packages;
  if (fresh !== undefined && fresh !== known) setKnown(fresh);
  const connections = connectionRows(m, harnesses.connection);
  const items = (fresh ?? known)?.map((found): PackageItem => {
    const run = packageRun(found, own, now);
    const ended = run !== null && run.command.id === last?.id;
    const unread = ended && read.error !== null && fresh === undefined;
    const p: MachinePackage = unread ? { ...found, state: "unknown", problem: errorText(read.error) ?? "The machine did not answer." } : found;
    const connected = p.kind !== "" && connections.some((r) => r.harness === p.kind && !r.disconnected);
    const checking = ended && (read.isPlaceholderData || serviceStarting(p, last, now));
    return { p, run, connected, checking, unread, view: packageView(p, run, { connected, checking }) };
  });
  return {
    enabled,
    commands,
    items,
    outdated: read.error instanceof ApiError && read.error.code === "operation_unavailable",
    problem: data === undefined ? null : commandsProblem(m, data),
    error: read.error,
    reading: read.isFetching,
    check: () => void read.refetch(),
  };
}

/**
 * A harness's package, where its steps can run from this page; null where they can't (an older worker, commands off, no
 * permission) or it has none; undefined until that is known.
 */
export function harnessPackage({ enabled, commands, items, problem, error }: Packages, kind: string): PackageItem | null | undefined {
  if (commands.data === undefined) return enabled && commands.isPending ? undefined : null;
  if (problem !== null) return null;
  if (items === undefined) return enabled && error === null ? undefined : null;
  return items.find((i) => i.p.kind === kind) ?? null;
}

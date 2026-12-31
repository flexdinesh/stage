import { useHarnesses, useMachines } from "../api/queries.ts";
import { useConnectionStatuses } from "../harnesses/index.ts";
import { connectionStatusItem, statusTargets } from "../lib/connections.ts";
import { machineSetupState } from "../lib/machines.ts";
import { problemsFirst, type StatusItem } from "../lib/status.ts";

/**
 * Every set-up connection on every machine and how it stands, read on its machine; `loaded` once connections and
 * machines are. A machine that cannot answer counts its connections as problems. The launch gate polls the statuses.
 */
export function useStatusItems(): { items: StatusItem[]; loaded: boolean } {
  const harnesses = useHarnesses();
  const { machines, data } = useMachines();
  const loaded = harnesses.loaded && data !== undefined;
  const targets = loaded ? statusTargets(machines, harnesses.connection) : [];
  const reads = useConnectionStatuses(
    targets.filter((t) => machineSetupState(t.machine) === "ready"),
    harnesses.kindName,
    { poll: false },
  );
  const live = new Map(reads.map(({ connection, view }) => [connection.connectionId, view.summary]));
  const grouped = machines.length > 1;
  return { items: problemsFirst(targets.map((t) => connectionStatusItem(t, harnesses.kindName(t.harness), live.get(t.connectionId), grouped))), loaded };
}

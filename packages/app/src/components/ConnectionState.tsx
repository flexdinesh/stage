// A Config panel's Harness row: the harness name, its connection's live state chip (its row in Machines, same
// tones, read on the connection's machine) and, while Machines can fix a problem there, a link to it.
// Logic: lib/connections.ts (connectionGate, liveChip).
import type { ReactNode } from "react";
import { useHarnesses, useMachines } from "../api/queries.ts";
import type { Harness } from "../api/types.ts";
import { harnessSlots } from "../harnesses/index.ts";
import { CHECKING_STATE, connectionGate, type ConnectionChip } from "../lib/connections.ts";
import { connectionSettingsPath } from "../lib/machinePages.ts";
import { MachineScope } from "./ConnectionRow.tsx";
import { NO_HARNESS } from "../lib/harnesses.ts";
import { Button, Chip, SkeletonLine, TextLink } from "./ui.tsx";

/** The Harness row's value: `children` (the name) with the connection's state chip, and "Fix in Machines" under it on a problem. */
export function HarnessConnectionState({ connectionId, children }: { connectionId: number; children: ReactNode }) {
  const harnesses = useHarnesses();
  const { machines } = useMachines();
  const connection = harnesses.connection(connectionId);
  const machine = connection === undefined ? undefined : machines.find((m) => m.id === connection.machineId);
  const gate = connectionGate(connection, machine);
  let state: ReactNode = null;
  if (gate !== null && gate !== "live") state = <State id={connectionId} chip={gate} />;
  else if (gate === "live" && connection !== undefined && machine !== undefined) {
    state = (
      <MachineScope machine={machine}>
        <LiveState id={connectionId} harness={connection.harness} name={harnesses.kindName(connection.harness)} />
      </MachineScope>
    );
  }
  return (
    <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <span>{children}</span>
      {state}
    </span>
  );
}

/** The Harness row's value with no connection: muted "No harness yet", and "Choose harness" (opens Edit) when `onChoose` is given. */
export function NoHarness({ onChoose }: { onChoose: (() => void) | null }) {
  return (
    <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <span className="text-muted">{NO_HARNESS}</span>
      {onChoose === null ? null : (
        <Button small onClick={onChoose}>
          Choose harness
        </Button>
      )}
    </span>
  );
}

/** The live chip from the harness's status reader (its registry entry), on the connection's machine. */
function LiveState({ id, harness, name }: { id: number; harness: Harness; name: string }) {
  const { LiveChip } = harnessSlots(harness);
  return (
    <LiveChip kind={harness} name={name}>
      {(chip) => <State id={id} chip={chip} />}
    </LiveChip>
  );
}

function State({ id, chip }: { id: number; chip: ConnectionChip }) {
  if (chip.label === CHECKING_STATE) return <SkeletonLine label={chip.label} className="h-5 w-20" />;
  return (
    <>
      <Chip tone={chip.tone} dot title={chip.title} className="shrink-0">
        {chip.label}
      </Chip>
      {chip.fixable ? (
        <TextLink to={connectionSettingsPath(id)} className="basis-full font-sans text-small text-fg">
          Fix in Machines
        </TextLink>
      ) : null}
    </>
  );
}

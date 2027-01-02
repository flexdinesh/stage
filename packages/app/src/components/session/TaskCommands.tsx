// The elevated command of a task's current run on its Session tab: the open one, else the last for an hour (DESIGN.md "Elevated commands").
import { useLocation } from "react-router";
import { useMachines, useTaskCommands } from "../../api/queries.ts";
import { commandShown } from "../../lib/elevated.ts";
import type { MachineRef } from "../../lib/projectGroups.ts";
import { useNow } from "../../lib/now.ts";
import { COMMAND_PREFIX } from "../../lib/taskSession.ts";
import { ElevatedRun } from "../ElevatedRun.tsx";

/** `machine`: where the task runs. Its command may run on another one. */
export function TaskCommands({ taskId, machine }: { taskId: number; machine: MachineRef | undefined }) {
  const { machines } = useMachines();
  const { data } = useTaskCommands(taskId);
  const now = useNow(60_000);
  const linked = useLocation().hash.startsWith(COMMAND_PREFIX);
  if (data === undefined) return null;
  const command = commandShown(data.commands, now);
  if (command === null) return linked ? <p role="status" className="text-small text-muted">No command waits for you here.</p> : null;
  const look = machines.find((m) => m.id === command.machineId);
  return <ElevatedRun key={command.id} command={command} answerable={data.answerable}
    machine={{ label: look?.label ?? (command.machineLabel || `machine ${command.machineId}`), look }}
    taskMachine={machine === undefined || machine.id === command.machineId ? undefined : machine.label} />;
}

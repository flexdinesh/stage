// Settings > Connections > Manage: a connection's "New tasks" panel. Set as default makes this connection the one new
// tasks start on (one across all machines); its Stage defaults are the model and options new tasks here start with,
// overriding the harness default (mode and permission still start at the harness default). The server applies the
// same defaults when a task or schedule is created without an explicit config, so forms, agents and API clients
// agree. Harness-specific new-task settings belong here too.
// API: PUT /api/preferences/default-connection, PUT /api/connections/{id}/new-task-config.
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useScopeMachineId } from "../api/harnessScope.tsx";
import { useConnections, useHarnesses, useMachines, usePreferences, useSetDefaultConnection, useSetNewTaskConfig } from "../api/queries.ts";
import type { ExecutionConfig, Harness, HarnessConnection } from "../api/types.ts";
import { activeOn } from "../lib/harnesses.ts";
import { useApi } from "../platform/context.tsx";
import { HarnessFields, harnessDefaults } from "./HarnessFields.tsx";
import { HarnessLabel } from "./HarnessMark.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { Button, Chip, ErrorText, Hint, Muted, Panel, SubHeading } from "./ui.tsx";

/** The New tasks panel for the scope machine's active connection of `harness`; nothing until it is set up. */
export function NewTaskDefaults({ harness }: { harness: Harness }) {
  const connections = useConnections();
  const connection = activeOn(connections.data?.connections ?? [], harness, useScopeMachineId());
  if (connection === undefined || !connection.configured) return null;
  return (
    <Panel title="New tasks">
      <div className="flex flex-col gap-3">
        <DefaultConnection connection={connection} />
        {/* Re-read the defaults after a save or a change elsewhere. */}
        <ModelPin key={JSON.stringify(connection.newTaskConfig)} connection={connection} />
      </div>
    </Panel>
  );
}

function DefaultConnection({ connection }: { connection: HarnessConnection }) {
  const prefs = usePreferences();
  const harnesses = useHarnesses();
  const { machines } = useMachines();
  const save = useSetDefaultConnection();
  const current = prefs.data?.defaultConnectionId ?? null;
  const other = current === null || current === connection.id ? undefined : harnesses.connection(current);
  const otherMachine = other === undefined ? undefined : machines.find((m) => m.id === other.machineId);
  const otherName = other === undefined ? null : <><HarnessLabel kind={other.harness} /> on {otherMachine === undefined ? "another machine" : <MachineName name={otherMachine.label} look={otherMachine} />}</>;
  if (prefs.data === undefined) return <ErrorText error={prefs.error} />;
  return (
    <div className="flex flex-col gap-1.5" aria-busy={save.isPending}>
      {current === connection.id ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <Chip>default</Chip>
          <Hint className="min-w-0 flex-1 basis-56">New tasks open here. A project not on this connection opens on its first available harness.</Hint>
          <Button small busy={save.isPending} onClick={() => save.mutate(null)}>
            Clear default
          </Button>
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <Button busy={save.isPending} onClick={() => save.mutate(connection.id)}>
            Set as default
          </Button>
          <Hint className="min-w-0 flex-1 basis-56">
            {otherName === null ? "No default: a new task opens on its project's only harness." : <>Default now: {otherName}.</>}
          </Hint>
        </div>
      )}
      <ErrorText error={save.error} />
    </div>
  );
}

const hasDefaults = (c: ExecutionConfig) => c.model !== "" || c.options.length > 0;
const sameConfig = (a: ExecutionConfig, b: ExecutionConfig) => JSON.stringify(a) === JSON.stringify(b);

function ModelPin({ connection }: { connection: HarnessConnection }) {
  const api = useApi();
  const save = useSetNewTaskConfig();
  const defaults = connection.newTaskConfig;
  const start: ExecutionConfig = defaults === null ? harnessDefaults : { ...harnessDefaults, model: defaults.model, options: defaults.options ?? [] };
  const [config, setConfig] = useState<ExecutionConfig>(start);
  // What the connection offers for any project (no project: its harness-wide models and options).
  const caps = useQuery({
    queryKey: ["capabilities", connection.id, "", false],
    queryFn: () => api.capabilities(connection.id),
    staleTime: 60_000,
    retry: false,
  });
  const saveDefaults = (next: ExecutionConfig | null) => save.mutate({ id: connection.id, config: next });
  const busy = save.isPending;
  return (
    <section className="flex flex-col gap-3 border-t border-line pt-3" aria-label="New task defaults" aria-busy={busy}>
      <SubHeading title="Model" meta={defaults === null ? "not set" : "Stage defaults"} />
      {defaults === null ? (
        <Muted>Not set. New tasks here start at the harness default. Mode and permission always do.</Muted>
      ) : (
        <Muted>New tasks here start with these, overriding the harness default. Mode and permission always start at the harness default.</Muted>
      )}
      <HarnessFields
        modelOnly
        config={config}
        caps={caps.data}
        onChange={setConfig}
        disabled={busy || caps.data === undefined}
        stageDefault={defaults === null ? undefined : start}
      />
      <ErrorText error={caps.error} />
      <div className="flex flex-wrap gap-2">
        {defaults === null ? (
          <Button variant="primary" busy={busy} disabled={!hasDefaults(config)} onClick={() => saveDefaults(config)}>
            Save defaults
          </Button>
        ) : (
          <>
            <Button variant="primary" busy={busy && save.variables?.config !== null} disabled={busy || !hasDefaults(config) || sameConfig(config, start)} onClick={() => saveDefaults(config)}>
              Save defaults
            </Button>
            <Button busy={busy && save.variables?.config === null} disabled={busy} onClick={() => saveDefaults(null)}>
              Clear defaults
            </Button>
          </>
        )}
      </div>
      <ErrorText error={save.error} />
    </section>
  );
}

// Settings > Connections > Manage: a connection's "New tasks" panel. Set as default makes this connection the one new
// tasks start on (one across all machines); its Stage defaults are the model and options new tasks here start with,
// overriding the harness default (mode and permission still start at the harness default). The server applies the
// same defaults when a task or schedule is created without an explicit config, so forms, agents and API clients
// agree. Harness-specific new-task settings belong here too.
// API: PUT /api/preferences/default-connection, PUT /api/connections/{id}/new-task-config.
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useScopeMachineId } from "../api/harnessScope.tsx";
import { connectionCapabilityOptions, keys, useConnections, useHarnesses, useMachines, usePreferences, useSetDefaultConnection, useSetNewTaskConfig } from "../api/queries.ts";
import type { ExecutionConfig, Harness, HarnessConnection } from "../api/types.ts";
import { activeOn } from "../lib/harnesses.ts";
import { POLL } from "../lib/polling.ts";
import { availableTaskWorkspaces } from "../lib/taskForm.ts";
import { useApi } from "../platform/context.tsx";
import { HarnessFields, harnessDefaults } from "./HarnessFields.tsx";
import { HarnessLabel } from "./HarnessMark.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { Alert, Button, Chip, ErrorText, Hint, Muted, Panel, Skeleton, SkeletonBar, SubHeading, errorText } from "./ui.tsx";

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

/**
 * What the connection offers new tasks: its own models and options, else (a harness that lists models per workspace)
 * those of the workspace last given a task. `workspace` is set when the models come from one.
 */
function useDefaultsCatalog(connectionId: number) {
  const api = useApi();
  const own = useQuery(connectionCapabilityOptions(api, connectionId));
  const perWorkspace = own.data !== undefined && !own.data.models?.length;
  const inventory = useQuery({
    queryKey: [...keys.workspaces, connectionId, "task-form"],
    queryFn: ({ signal }) => api.workspaces(connectionId, false, signal),
    enabled: perWorkspace,
    retry: false,
    refetchInterval: (q) => {
      const state = q.state.data?.inventory?.state;
      return state === "pending" || state === "refreshing" ? POLL.live : false;
    },
  });
  const state = inventory.data?.inventory?.state;
  const workspace = perWorkspace ? availableTaskWorkspaces(inventory.data, connectionId, undefined)[0] : undefined;
  const scoped = useQuery({
    ...connectionCapabilityOptions(api, connectionId, { workspaceId: workspace?.workspaceId ?? "" }),
    enabled: workspace !== undefined,
  });
  const failed = [own, inventory, scoped].find((q) => q.isError);
  const loading = failed === undefined && (own.isPending || perWorkspace &&
    (inventory.isPending || state === "pending" || state === "refreshing" || workspace !== undefined && scoped.isPending));
  return {
    caps: workspace === undefined ? own.data : scoped.data,
    workspace,
    /** The models live in workspaces and the connection lists none yet. */
    noWorkspace: perWorkspace && state === "ready" && workspace === undefined,
    loading,
    error: failed?.error ?? null,
    refreshing: [own, inventory, scoped].some((q) => q.isFetching),
    retry: () => void (failed ?? (workspace === undefined ? own : scoped)).refetch(),
  };
}

function ModelPin({ connection }: { connection: HarnessConnection }) {
  const save = useSetNewTaskConfig();
  const defaults = connection.newTaskConfig;
  const start: ExecutionConfig = defaults === null ? harnessDefaults : { ...harnessDefaults, model: defaults.model, options: defaults.options ?? [] };
  const [config, setConfig] = useState<ExecutionConfig>(start);
  const catalog = useDefaultsCatalog(connection.id);
  const failure = errorText(catalog.error);
  const saveDefaults = (next: ExecutionConfig | null) =>
    save.mutate({ id: connection.id, config: next, workspaceId: next === null ? undefined : catalog.workspace?.workspaceId });
  const busy = save.isPending;
  return (
    <section className="flex flex-col gap-3 border-t border-line pt-3" aria-label="New task defaults" aria-busy={busy}>
      <SubHeading title="Model" meta={defaults === null ? "not set" : "Stage defaults"} />
      {defaults === null ? (
        <Muted>Not set. New tasks here start at the harness default. Mode and permission always do.</Muted>
      ) : (
        <Muted>New tasks here start with these, overriding the harness default. Mode and permission always start at the harness default.</Muted>
      )}
      {catalog.loading ? (
        <Skeleton label="Loading models" className="grid grid-cols-1 gap-3 md:grid-cols-2">
          <div aria-hidden className="flex flex-col gap-1.5">
            <SkeletonBar className="h-3 w-16" />
            <SkeletonBar className="h-control w-full" />
          </div>
        </Skeleton>
      ) : (
        <HarnessFields
          modelOnly
          config={config}
          caps={catalog.caps}
          onChange={setConfig}
          disabled={busy || catalog.caps === undefined}
          refreshing={catalog.refreshing}
          onRetry={catalog.retry}
          stageDefault={defaults === null ? undefined : start}
        />
      )}
      {catalog.workspace === undefined || !catalog.caps?.models?.length ? null : (
        <Hint>Models from {catalog.workspace.title || catalog.workspace.workspace}. A workspace without the saved model uses the harness default.</Hint>
      )}
      {catalog.noWorkspace ? <Hint>Add a workspace to this connection to choose a model.</Hint> : null}
      {failure === null ? null : (
        <Alert tone="bad" actions={<Button small busy={catalog.refreshing} onClick={catalog.retry}>Retry</Button>}>
          <span className="break-words">Could not load models. {failure}</span>
        </Alert>
      )}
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

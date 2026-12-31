import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState, type MouseEvent, type ReactNode } from "react";
import { connectionCapabilityOptions, keys, useDestinations, useHarnesses, useMachines } from "../api/queries.ts";
import type { AddedWorkspace, Harness, HarnessConnection, RunBy, Workspace } from "../api/types.ts";
import { pickerFooter } from "../lib/connectionAvailability.ts";
import { connectionSettingsPath } from "../lib/machinePages.ts";
import { age, relativeTime } from "../lib/format.ts";
import { machinePresence } from "../lib/machines.ts";
import { loadChip, overloadText } from "../lib/machineLoad.ts";
import { POLL } from "../lib/polling.ts";
import {
  availableTaskWorkspaces, blockedTaskWorkspaces, fallbackHint, matchingTaskWorkspace, noMatchingWorkspace, projectConnections, projectRecency,
  startingConnection, suggestedTaskWorkspace, workspaceIdentity, workspaceLine, type LastDestination, type WorkspaceIdentity,
} from "../lib/taskForm.ts";
import { addedChoice } from "../lib/workspaceAdd.ts";
import { useApi } from "../platform/context.tsx";
import { offersAuto } from "../lib/runTarget.ts";
import { AddWorkspacePanel } from "./AddWorkspace.tsx";
import { AUTO_DETAIL, MachineIcon } from "./MachineLabel.tsx";
import { IconAutoMachine, IconClose, IconPlus, IconRefresh } from "./icons.tsx";
import { useConnectionAvailability } from "./LaunchGate.tsx";
import { Combobox, ErrorText, Field, IconButton, Marker, SkeletonLine, TextLink, type ComboboxOption } from "./ui.tsx";
import { ConnectionLabel, HarnessMark } from "./HarnessMark.tsx";
import { NO_HARNESS } from "../lib/harnesses.ts";
import { useActiveTeam } from "./access/SessionContext.ts";

/** The Workspace line of saved work whose destination the caller cannot use (Teams v1). */
export const SAVED_WITHOUT_ACCESS = "You don't have access to this destination. Saving keeps it; choose one of yours to start it yourself.";

/** The Connection option that lets Stage pick the machine for a harness. */
const autoValue = (kind: Harness) => `auto:${kind}`;

/** The Connection option for no harness yet (connection null). */
const NONE = "none";

interface WorkspaceChoice {
  id: string;
  label: string;
  detail: string;
}

function workspaceChoice(row: Workspace & { workspaceId: string }): WorkspaceChoice {
  const detail = row.workspace || row.externalId;
  return { id: row.workspaceId, label: row.title || detail, detail };
}

/**
 * The form's connection and workspace. Null is a choice ("No harness yet": no workspace, no config); a new form
 * (`allowPrefill`) opens on this device's last destination, else the default, else the only connected harness.
 * Changing connection keeps the same workspace when the new connection lists it (matchingTaskWorkspace).
 */
export function useTaskDestination({ initialConnection, initialWorkspace, initialAuto, lastUsed, allowPrefill, projectId, enabled }: {
  initialConnection: number | null;
  initialWorkspace: WorkspaceChoice | null;
  /** The task is Auto: Stage picks its machine at start. */
  initialAuto: boolean;
  /** A new form: the destination last used on this device, when still choosable. */
  lastUsed: LastDestination | null;
  allowPrefill: boolean;
  projectId: number | undefined;
  enabled: boolean;
}) {
  const api = useApi();
  const client = useQueryClient();
  const harnesses = useHarnesses();
  const { machines, isPending: loadingMachines } = useMachines();
  // Undefined: a new form, until connections (and, with a project, the destination catalog) load and it picks one.
  const [draft, setDraft] = useState<{
    connection: number | null | undefined;
    workspace: WorkspaceChoice | null | undefined;
    /** A workspace to select once this connection's inventory is ready, when it lists the same one. */
    match?: { like: WorkspaceIdentity; carried: boolean };
    /** The workspace chosen before changing connection is not on this one. */
    missed?: true;
  }>(() => ({
    connection: allowPrefill ? undefined : initialConnection,
    workspace: allowPrefill ? undefined : initialWorkspace,
  }));
  // Auto (opt-in): the connection only gives the harness, workspace and models; Stage picks the machine at start.
  const [auto, setAuto] = useState(initialAuto);
  // The connection the form opened on instead of the last used (or default) one, until a connection is chosen.
  const [fellBack, setFellBack] = useState<{ from: number; to: number } | null>(null);
  const connection = draft.connection ?? null;
  const picked = harnesses.connection(connection);
  const { availability, choices, broken, sole } = useConnectionAvailability();
  // Teams v1 lists only connections the caller may use: a saved one missing from the list is someone else's
  // destination. The form keeps it untouched (an edit sends only what changed) and never swaps it silently.
  const teams = useActiveTeam() !== null;
  const noAccess = teams && connection !== null && harnesses.loaded && picked === undefined;
  const pickedState = availability(picked);
  const offline = pickedState.kind === "offline";
  const usable = pickedState.kind === "runnable" || offline;
  const opening = draft.connection === undefined;
  const catalog = useDestinations(opening && projectId !== undefined);
  const choiceIds = choices.map((c) => c.id);
  const last = lastUsed !== null && (lastUsed.connectionId === null || choiceIds.includes(lastUsed.connectionId)) ? lastUsed : null;
  const start = last !== null ? last.connectionId : choices.find((c) => c.id === initialConnection)?.id ?? sole ?? null;
  const candidates = projectId === undefined || catalog.data === undefined ? [] : projectConnections(choiceIds, catalog.data.destinations, projectId);
  const canOpen = opening && harnesses.loaded && !loadingMachines && (projectId === undefined || catalog.data !== undefined || catalog.isError);
  const quick = canOpen ? startingConnection({ start, defaultId: initialConnection, projectId, candidates, recency: undefined }) : null;
  // Only a tie between connections with the project reads their inventories (cached, no refresh) for its newest task.
  const recencyReads = useQueries({
    queries: (quick === undefined ? candidates : []).map((id) => ({
      queryKey: [...keys.workspaces, id, "task-form"],
      queryFn: ({ signal }: { signal: AbortSignal }) => api.workspaces(id, false, signal),
      retry: false,
    })),
  });
  if (canOpen) {
    const opened = quick ?? (recencyReads.some((r) => r.isPending) ? undefined : startingConnection({
      start, defaultId: initialConnection, projectId, candidates,
      recency: (id, project) => projectRecency(recencyReads[candidates.indexOf(id)]?.data, id, project),
    }));
    if (opened !== undefined) {
      // The last workspace only within the form's project, if it has one.
      const like = last?.workspace != null && opened.connectionId !== null && (projectId === undefined || last.workspace.groupProjectId === projectId)
        ? last.workspace : undefined;
      setDraft({ connection: opened.connectionId, workspace: undefined, ...(like === undefined ? {} : { match: { like, carried: false } }) });
      if (opened.fellBackFrom !== null && opened.connectionId !== null) setFellBack({ from: opened.fellBackFrom, to: opened.connectionId });
    }
  }
  const queryKey = [...keys.workspaces, connection, "task-form"];
  const inventory = useQuery({
    queryKey,
    queryFn: ({ signal }) => api.workspaces(connection ?? 0, false, signal),
    enabled: enabled && usable,
    retry: false,
    refetchInterval: (q) => {
      const state = q.state.data?.inventory?.state;
      return state === "pending" || state === "refreshing" ? POLL.live : POLL.slow;
    },
  });
  const refresh = useMutation({ mutationFn: (id: number) => api.workspaces(id) });
  const refreshing = refresh.isPending;
  const state = inventory.data?.inventory?.state;
  const ready = !refreshing && !refresh.isError && !inventory.isError && usable && (state === "ready" || offline && state === "offline");
  const rows = ready && connection !== null ? availableTaskWorkspaces(inventory.data, connection, projectId) : [];
  const blocked = ready && connection !== null ? blockedTaskWorkspaces(inventory.data, connection, projectId) : [];
  if (draft.match !== undefined && ready && connection !== null) {
    const same = matchingTaskWorkspace(rows, draft.match.like);
    setDraft(same !== undefined ? { connection, workspace: workspaceChoice(same) }
      : { connection, workspace: allowPrefill ? undefined : null, ...(draft.match.carried ? { missed: true } : {}) });
  }
  const prefill = draft.workspace !== undefined || draft.match !== undefined ? undefined : suggestedTaskWorkspace(rows, projectId);
  if (prefill !== undefined) setDraft({ connection, workspace: workspaceChoice(prefill) });

  const saved = draft.workspace;
  const selected = rows.find((row) => row.workspaceId === (saved?.id ?? prefill?.workspaceId));
  const option = (row: Workspace & { workspaceId: string }): ComboboxOption => {
    const choice = workspaceChoice(row);
    // Only consult already checked scopes. Probing every folder during
    // discovery can create or unarchive projects in the harness.
    const scope = connectionCapabilityOptions(api, row.connectionId, { workspaceId: row.workspaceId });
    const caps = client.getQueryData(scope.queryKey);
    if (caps?.replacementExternalId && caps.operations.launch?.available === false) {
      return { value: choice.id, label: choice.label, detail: choice.detail, disabled: true,
        chip: "changed", note: caps.operations.launch.reason };
    }
    // How long since Stage last created a task here ("-" when the time can't be read).
    const ago = row.lastTaskAt === null ? "-" : age(row.lastTaskAt);
    return {
      value: choice.id, label: choice.label, detail: choice.detail === choice.label ? undefined : choice.detail,
      ...(ago === "-" ? {} : { aside: ago, asideLabel: ago === "now" ? "last task just now" : `last task ${ago} ago` }),
    };
  };
  // The harness won't start sessions in these, so they are listed with its reason but can't be chosen.
  const workspaceOptions = [...rows.map(option), ...blocked.map((row): ComboboxOption => ({
    ...option(row), detail: row.workspace || row.externalId, chip: "can't start", note: row.blockedReason, disabled: true,
  }))];
  const savedBlocked = saved == null ? undefined : blocked.find((row) => row.workspaceId === saved.id);
  if (saved != null && selected === undefined && savedBlocked === undefined) {
    const lastKnown = inventory.data?.workspaces.find((row) => row.connectionId === connection && row.workspaceId === saved.id);
    workspaceOptions.push({ value: saved.id, label: lastKnown?.title || saved.label, detail: saved.detail, disabled: true });
  }

  const machineOf = (c: HarnessConnection) => machines.find((m) => m.id === c.machineId);
  const machineLabel = (c: HarnessConnection) => machineOf(c)?.label || `Machine #${c.machineId}`;
  const describe = (c: HarnessConnection): ComboboxOption => {
    const now = availability(c);
    const host = machineOf(c);
    // Offline: how long ("offline · 4d"), yellow once it needs a look; a connecting machine reads plain offline.
    const presence = now.kind === "offline" && host !== undefined ? machinePresence(host) : null;
    const offlineChip = presence !== null && presence.kind !== "negotiating" ? presence.chip : "offline";
    const load = loadChip(host);
    return {
      value: String(c.id), label: harnesses.kindName(c.harness), tag: machineLabel(c), tagIcon: <MachineIcon look={host} />, detail: c.label || undefined,
      icon: <HarnessMark kind={c.harness} size={14} label={false} />,
      chip: now.kind === "offline" ? offlineChip : load !== null ? load.chip : c.id === initialConnection && allowPrefill ? "default" : undefined,
      chipTone: now.kind === "offline" ? (presence?.tone === "need" ? "need" : undefined) : load?.chipTone,
    };
  };
  const connectionOptions = [
    { value: NONE, label: NO_HARNESS },
    ...choices.map(describe),
  ];
  // One Auto per harness that runs on two or more machines.
  const kinds = [...new Set(choices.map((c) => c.harness))].filter((kind) => auto && picked?.harness === kind || offersAuto(kind, choices));
  const autoOptions = kinds.map((kind): ComboboxOption => ({
    value: autoValue(kind), label: harnesses.kindName(kind), tag: "Auto", tagIcon: <span className="machine-icon"><IconAutoMachine /></span>,
    icon: <HarnessMark kind={kind} size={14} label={false} />, detail: AUTO_DETAIL,
  }));
  // A saved connection that can't take new work stays shown (never swapped silently), with why.
  const unread = connection !== null && picked === undefined && !harnesses.loaded;
  if (connection !== null && !usable && !unread) {
    connectionOptions.push(picked === undefined
      ? { value: String(connection), label: "Saved connection", ...(noAccess ? { chip: "no access" } : {}), disabled: true }
      : !picked.active ? { ...describe(picked), chip: "retired", disabled: true }
      : { ...describe(picked), chip: pickedState.kind === "broken" ? pickedState.label : "not set up", disabled: true });
  }

  const loading = opening || connection !== null && (!harnesses.loaded || refreshing || (usable && (inventory.isPending || state === "pending" || state === "refreshing")));
  const machine = picked === undefined ? undefined : machineLabel(picked);
  let status: string | null = null;
  if (noAccess) status = SAVED_WITHOUT_ACCESS;
  // The person asked for this one, so it says so; the first read shows as a bar (`loading`).
  else if (refreshing) status = "Discovering workspaces…";
  else if (loading) status = null;
  else if (connection !== null && pickedState.kind === "broken" && picked !== undefined) {
    status = `${harnesses.kindName(picked.harness)} on ${machine} is ${pickedState.label}.`;
  } else if (connection !== null && (!usable || state === "unavailable" || state === "retired")) {
    status = saved == null ? "Connection unavailable." : "Connection unavailable. The saved workspace needs verification.";
  } else if (offline && rows.length === 0 && blocked.length === 0) {
    status = `${machine} is offline. Its workspaces show once it is back.`;
  } else if (inventory.isError || refresh.isError || state === "stale") {
    status = "Couldn’t verify the workspace inventory. Refresh workspaces to try again.";
  } else if (savedBlocked !== undefined) {
    status = savedBlocked.blockedReason;
  } else if (ready && saved != null && selected === undefined) {
    status = "The selected workspace is no longer available. Choose a workspace to run this work.";
  } else if (ready && rows.length === 0 && blocked.length > 0) {
    status = "No workspace on this connection can start work yet. Open the list to see why.";
  } else if (ready && rows.length === 0) {
    status = inventory.data?.workspaces.length === 0 ? "This connection has no known workspaces." : "This connection has no eligible workspaces.";
  } else if (draft.missed && saved == null && machine !== undefined) {
    status = noMatchingWorkspace(machine);
  } else if (offline) {
    const when = inventory.data?.inventory?.refreshedAt ?? null;
    status = `Last-known workspaces from ${machine}${when == null ? "" : `, refreshed ${relativeTime(when)}`}.`;
  }
  const fullName = (id: number) => {
    const c = harnesses.connection(id);
    return c === undefined ? harnesses.name(id) : `${harnesses.kindName(c.harness)} · ${machineLabel(c)}`;
  };
  const pickedMachine = picked === undefined ? undefined : machineOf(picked);
  const projectTitle = catalog.data?.projects.find((p) => p.id === projectId)?.title;

  return {
    harnesses, picked, connection, connectionOptions, workspaceOptions, selected, status, loading, projectId,
    /** The chosen connection's machine is offline: work saves to backlog and starts once it is back. */
    offline,
    /** No connection can take new work (none set up, or every one needs repair). */
    noChoices: harnesses.loaded && choices.length === 0,
    footer: pickerFooter(broken),
    repair: connection !== null && broken.includes(connection) ? connectionSettingsPath(connection) : null,
    /** Blocked rows stay browsable so their reasons can be read. */
    canBrowse: rows.length > 0 || blocked.length > 0,
    workspaceId: saved?.id ?? prefill?.workspaceId ?? null,
    canRefresh: pickedState.kind === "runnable",
    refreshing,
    canPlan: usable,
    /** The saved connection's name is not read yet. */
    unread,
    workspacePlaceholder: connection === null ? "Choose a harness first" : "Choose a workspace…",
    /** Why a new form opened on another connection than the last used (or default) one, until one is chosen. */
    fallbackHint: fellBack === null ? null : fallbackHint(projectTitle, fullName(fellBack.from), fullName(fellBack.to)),
    auto: auto && picked !== undefined,
    autoOptions,
    /** The chosen connection's machine is overloaded: a warning, the work still starts. */
    overload: pickedMachine === undefined || auto ? null : overloadText(pickedMachine),
    connectionName: picked === undefined ? harnesses.name(connection) : <ConnectionLabel kind={picked.harness} machine={machineOf(picked) ?? { label: machineLabel(picked) }} label={picked.label} />,
    /** The connection an Auto choice reads its workspace and models from: the chosen one, else one with the project that is online. */
    autoHome(value: string): number | null {
      const on = choices.filter((c) => autoValue(c.harness) === value);
      const project = projectId ?? selected?.groupProjectId ?? undefined;
      const having = project === undefined || catalog.data === undefined ? [] : projectConnections(on.map((c) => c.id), catalog.data.destinations, project);
      const online = on.filter((c) => availability(c).kind === "runnable");
      return (online.find((c) => c.id === connection) ?? online.find((c) => having.includes(c.id)) ?? online[0] ?? on[0])?.id ?? null;
    },
    /** Null: no harness yet. `toAuto`: Stage picks the machine; this connection gives the rest. */
    chooseConnection(id: number | null, toAuto = false) {
      refresh.reset();
      setAuto(toAuto);
      if (toAuto && id === connection) return;
      setFellBack(null);
      // Look for the chosen (or still sought) workspace on the new connection.
      const match = id === null ? undefined : selected === undefined ? draft.match : { like: workspaceIdentity(selected), carried: true };
      setDraft({ connection: id, workspace: allowPrefill ? undefined : null, ...(match === undefined ? {} : { match }) });
    },
    chooseWorkspace(id: string) {
      const row = rows.find((w) => w.workspaceId === id);
      setDraft({ connection, workspace: row === undefined ? null : workspaceChoice(row) });
    },
    /** Selects a workspace the harness just added (the inventory already lists it: the add refreshed it). */
    selectAdded(result: AddedWorkspace) {
      setDraft({ connection, workspace: addedChoice(result) });
    },
    refresh() {
      if (connection === null) return;
      refresh.mutate(connection, { onSuccess: (data) => {
        client.setQueryData(queryKey, data);
        void client.invalidateQueries({ queryKey: [...keys.projects, "destinations"] });
        void client.invalidateQueries({ queryKey: ["capabilities", connection] });
      } });
    },
  };
}

export function TaskDestinationFields({ destination: d, readOnly, canClear, checkingLaunch, backlogNeedsWorkspace, repeat, projectMove, onConnection, onWorkspace, onAdded, onClose }: {
  destination: ReturnType<typeof useTaskDestination>;
  readOnly: boolean;
  canClear: boolean;
  /** The chosen workspace's launch support is still being read. */
  checkingLaunch: boolean;
  /** A backlog task with no workspace yet. */
  backlogNeedsWorkspace: boolean;
  /** Saving a schedule, with who runs its tasks (stage: with no harness yet it saves paused); undefined for a task. */
  repeat: RunBy | undefined;
  /** An edit's new workspace moves the work to another project on save: says which (null: it stays). */
  projectMove: ReactNode;
  /** Null: no harness yet. */
  onConnection: (id: number | null, auto: boolean) => void;
  onWorkspace: (id: string) => void;
  /** The inline Add workspace panel added one on this connection. */
  onAdded: (result: AddedWorkspace) => void;
  onClose: () => void;
}) {
  const [adding, setAdding] = useState(false);
  // A schedule's tasks each pick their machine by its connection: Auto is a task's choice.
  const auto = d.auto && repeat === undefined;
  const addTrigger = useRef<HTMLButtonElement>(null);
  const closeAdd = () => {
    setAdding(false);
    addTrigger.current?.focus();
  };
  // A new connection closes the panel: its connection is fixed to the form's.
  const [panelConnection, setPanelConnection] = useState(d.connection);
  if (panelConnection !== d.connection) {
    setPanelConnection(d.connection);
    setAdding(false);
  }
  const pathText = d.selected === undefined ? null : d.selected.workspace || d.selected.externalId;
  // Read-only shows the path alone. Editable always keeps one line under the workspace (see workspaceLine) and fixed
  // refresh/clear buttons, so picking a connection or workspace never moves the form.
  const line = workspaceLine({ status: d.status, loading: d.loading, path: pathText, checkingLaunch, backlogNeedsWorkspace, hasConnection: d.connection !== null, ...(repeat === undefined ? {} : { repeat }) });
  // The global New task drawer survives navigation. Leave it open only for a modified click into another tab.
  const leaveForSettings = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.button === 0 && !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey) onClose();
  };
  const workspaceHint = readOnly
    ? pathText === null ? undefined : <span className="font-mono wrap-anywhere">{pathText}</span>
    : <span role="status" className={line.isPath ? "font-mono wrap-anywhere" : undefined}>
        {line.pending === true ? <SkeletonLine label={line.text} className="w-48" /> : line.text}
        {d.repair === null ? null : <> <TextLink to={d.repair} onClick={leaveForSettings} variant="rest">Fix in Machines</TextLink> or choose another connection.</>}
      </span>;
  const noHarness = !readOnly && d.noChoices && d.repair === null;
  const settings = <TextLink to={d.footer.to} onClick={leaveForSettings} variant="rest">Settings</TextLink>;
  const footer = (
    <span className="inline-flex w-full min-w-0 items-center gap-2">
      {d.footer.text === null ? null : <><Marker tone="idle" />{d.footer.text}</>}
      <TextLink to={d.footer.to} onClick={leaveForSettings} variant="rest" className="ml-auto shrink-0 font-sans text-small text-fg">{d.footer.link}</TextLink>
    </span>
  );
  return (
    <div className="flex flex-col gap-2">
      <div className="grid min-w-0 grid-cols-1 gap-3 md:grid-cols-2">
        <Field label="Connection" hint={noHarness ? <>Connect a harness in {settings} to let Stage run it.</>
          : auto ? "Runs on a machine that has this project and isn't busy when it starts."
          : readOnly || d.fallbackHint === null && d.overload === null ? undefined
          : <span role="status">{[d.fallbackHint, d.overload === null ? null : `${d.overload}.`].filter((s) => s !== null).join(" ")}</span>}>
          {(id) => <Combobox id={id} value={d.connection === null ? NONE : auto && d.picked !== undefined ? autoValue(d.picked.harness) : String(d.connection)}
            options={repeat === undefined ? [...d.connectionOptions.slice(0, 1), ...d.autoOptions, ...d.connectionOptions.slice(1)] : d.connectionOptions}
            onChange={(next) => {
              const toAuto = d.autoOptions.some((o) => o.value === next);
              onConnection(toAuto ? d.autoHome(next) : next === NONE ? null : Number(next), toAuto);
            }} listLabel="Connections" placeholder="Choose a connection…" loading={d.unread ? "Loading connection" : undefined}
            searchable={false} showTag autoFocus={!readOnly} disabled={readOnly || d.connectionOptions.length === 0} footer={footer} />}
        </Field>
        <Field label="Workspace" hint={workspaceHint}>
          {(id) => (
            <div className="flex min-w-0 gap-1.5">
              <Combobox key={String(d.connection)} id={id} value={d.workspaceId ?? ""} options={d.workspaceOptions}
                onChange={onWorkspace} listLabel="Workspaces" placeholder={d.workspacePlaceholder} loading={d.loading ? "Loading workspaces" : undefined}
                className="min-w-0 flex-1"
                disabled={readOnly || d.selected === undefined && !d.canBrowse} />
              {readOnly ? null : (
                <IconButton variant="secondary" icon={IconRefresh} label="Refresh workspaces" busy={d.refreshing}
                  disabled={!d.canRefresh} onClick={d.refresh} />
              )}
              {readOnly ? null : (
                <IconButton ref={addTrigger} variant="secondary" icon={IconPlus} label="Add workspace"
                  aria-expanded={adding} disabled={!d.canRefresh} onClick={() => setAdding(!adding)} />
              )}
              {readOnly || !canClear ? null : (
                <IconButton variant="secondary" icon={IconClose} label="Clear workspace"
                  disabled={d.workspaceId === null} onClick={() => onWorkspace("")} />
              )}
            </div>
          )}
        </Field>
      </div>
      {projectMove === null ? null : <p role="status" className="text-meta text-muted">{projectMove}</p>}
      {adding && !readOnly && d.canRefresh && d.connection !== null ? (
        <AddWorkspacePanel connectionId={d.connection} projectId={d.projectId} onClose={closeAdd}
          onAdded={(result) => { onAdded(result); closeAdd(); }} />
      ) : null}
      <ErrorText error={d.harnesses.error} />
    </div>
  );
}

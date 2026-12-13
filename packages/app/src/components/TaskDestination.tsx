import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState, type MouseEvent } from "react";
import { keys, useHarnesses, useMachines } from "../api/queries.ts";
import type { AddedWorkspace, HarnessConnection, RunBy, Workspace } from "../api/types.ts";
import { connectionSettingsPath, pickerFooter } from "../lib/connectionAvailability.ts";
import { age, relativeTime } from "../lib/format.ts";
import { machinePresence } from "../lib/machines.ts";
import { POLL } from "../lib/polling.ts";
import { availableTaskWorkspaces, blockedTaskWorkspaces, suggestedTaskWorkspace, workspaceLine } from "../lib/taskForm.ts";
import { addedChoice } from "../lib/workspaceAdd.ts";
import { useApi } from "../platform/context.tsx";
import { AddWorkspacePanel } from "./AddWorkspace.tsx";
import { IconClose, IconMachine, IconPlus, IconRefresh } from "./icons.tsx";
import { useConnectionAvailability } from "./LaunchGate.tsx";
import { Combobox, ErrorText, Field, IconButton, Marker, TextLink, type ComboboxOption } from "./ui.tsx";
import { ConnectionLabel, HarnessMark } from "./HarnessMark.tsx";
import { NO_HARNESS } from "../lib/harnesses.ts";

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
 * (`allowPrefill`) without a default still auto-picks the only connected harness.
 */
export function useTaskDestination({ initialConnection, initialWorkspace, allowPrefill, projectId, enabled }: {
  initialConnection: number | null;
  initialWorkspace: WorkspaceChoice | null;
  allowPrefill: boolean;
  projectId: number | undefined;
  enabled: boolean;
}) {
  const api = useApi();
  const client = useQueryClient();
  const harnesses = useHarnesses();
  const { machines, isPending: loadingMachines } = useMachines();
  // Undefined: a new form without a default, until connections load and the only connected one is picked.
  const [draft, setDraft] = useState<{
    connection: number | null | undefined;
    workspace: WorkspaceChoice | null | undefined;
  }>(() => ({
    connection: allowPrefill ? undefined : initialConnection,
    workspace: allowPrefill ? undefined : initialWorkspace,
  }));
  const connection = draft.connection ?? null;
  const picked = harnesses.connection(connection);
  const { availability, choices, broken, sole } = useConnectionAvailability();
  const pickedState = availability(picked);
  const offline = pickedState.kind === "offline";
  const usable = pickedState.kind === "runnable" || offline;
  if (draft.connection === undefined && harnesses.loaded && !loadingMachines) {
    const preferred = choices.find((c) => c.id === initialConnection);
    setDraft({ connection: preferred?.id ?? sole ?? null, workspace: undefined });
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
  const prefill = draft.workspace !== undefined ? undefined : suggestedTaskWorkspace(rows, projectId);
  if (prefill !== undefined) setDraft({ connection, workspace: workspaceChoice(prefill) });

  const saved = draft.workspace;
  const selected = rows.find((row) => row.workspaceId === (saved?.id ?? prefill?.workspaceId));
  const option = (row: Workspace & { workspaceId: string }): ComboboxOption => {
    const choice = workspaceChoice(row);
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
    return {
      value: String(c.id), label: harnesses.kindName(c.harness), tag: machineLabel(c), tagIcon: <IconMachine />, detail: c.label || undefined,
      icon: <HarnessMark kind={c.harness} size={14} label={false} />,
      chip: now.kind === "offline" ? offlineChip : c.id === initialConnection && allowPrefill ? "default" : undefined,
      chipTone: presence?.tone === "need" ? "need" : undefined,
    };
  };
  const connectionOptions = [
    { value: NONE, label: NO_HARNESS },
    ...choices.map(describe),
  ];
  // A saved connection that can't take new work stays shown (never swapped silently), with why.
  if (connection !== null && !usable) {
    connectionOptions.push(picked === undefined
      ? { value: String(connection), label: harnesses.loaded ? "Saved connection" : "Loading connection…", disabled: true }
      : !picked.active ? { ...describe(picked), chip: "retired", disabled: true }
      : { ...describe(picked), chip: pickedState.kind === "broken" ? pickedState.label : "not set up", disabled: true });
  }

  const loading = connection !== null && (!harnesses.loaded || refreshing || (usable && (inventory.isPending || state === "pending" || state === "refreshing")));
  const machine = picked === undefined ? undefined : machineLabel(picked);
  let status: string | null = null;
  if (loading) status = "Discovering workspaces…";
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
  } else if (offline) {
    const when = inventory.data?.inventory?.refreshedAt ?? null;
    status = `Last-known workspaces from ${machine}${when == null ? "" : `, refreshed ${relativeTime(when)}`}.`;
  }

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
    workspacePlaceholder: connection === null ? "Choose a harness first" : loading ? "Discovering workspaces…" : "Choose a workspace…",
    connectionName: picked === undefined ? harnesses.name(connection) : <ConnectionLabel kind={picked.harness} machine={machineLabel(picked)} label={picked.label} />,
    /** Null: no harness yet. */
    chooseConnection(id: number | null) {
      refresh.reset();
      setDraft({ connection: id, workspace: allowPrefill ? undefined : null });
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

export function TaskDestinationFields({ destination: d, readOnly, canClear, checkingLaunch, backlogNeedsWorkspace, repeat, onConnection, onWorkspace, onAdded, onClose }: {
  destination: ReturnType<typeof useTaskDestination>;
  readOnly: boolean;
  canClear: boolean;
  /** The chosen workspace's launch support is still being read. */
  checkingLaunch: boolean;
  /** A backlog task with no workspace yet. */
  backlogNeedsWorkspace: boolean;
  /** Saving a schedule, with who runs its tasks (stage: with no harness yet it saves paused); undefined for a task. */
  repeat: RunBy | undefined;
  /** Null: no harness yet. */
  onConnection: (id: number | null) => void;
  onWorkspace: (id: string) => void;
  /** The inline Add workspace panel added one on this connection. */
  onAdded: (result: AddedWorkspace) => void;
  onClose: () => void;
}) {
  const [adding, setAdding] = useState(false);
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
  const line = workspaceLine({ status: d.status, path: pathText, checkingLaunch, backlogNeedsWorkspace, hasConnection: d.connection !== null, ...(repeat === undefined ? {} : { repeat }) });
  // The global New task drawer survives navigation. Leave it open only for a modified click into another tab.
  const leaveForSettings = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.button === 0 && !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey) onClose();
  };
  const workspaceHint = readOnly
    ? pathText === null ? undefined : <span className="font-mono wrap-anywhere">{pathText}</span>
    : <span role="status" className={line.isPath ? "font-mono wrap-anywhere" : undefined}>
        {line.text}
        {d.repair === null ? null : <> <TextLink to={d.repair} onClick={leaveForSettings} variant="rest">Fix in Settings</TextLink> or choose another connection.</>}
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
        <Field label="Connection" hint={!noHarness ? undefined : <>Connect a harness in {settings} to let Stage run it.</>}>
          {(id) => <Combobox id={id} value={d.connection === null ? NONE : String(d.connection)} options={d.connectionOptions}
            onChange={(next) => onConnection(next === NONE ? null : Number(next))} listLabel="Connections" placeholder="Choose a connection…"
            searchable={false} showTag autoFocus={!readOnly} disabled={readOnly || d.connectionOptions.length === 0} footer={footer} />}
        </Field>
        <Field label="Workspace" hint={workspaceHint}>
          {(id) => (
            <div className="flex min-w-0 gap-1.5">
              <Combobox key={String(d.connection)} id={id} value={d.workspaceId ?? ""} options={d.workspaceOptions}
                onChange={onWorkspace} listLabel="Workspaces" placeholder={d.workspacePlaceholder} searchable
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
      {adding && !readOnly && d.canRefresh && d.connection !== null ? (
        <AddWorkspacePanel connectionId={d.connection} projectId={d.projectId} onClose={closeAdd}
          onAdded={(result) => { onAdded(result); closeAdd(); }} />
      ) : null}
      <ErrorText error={d.harnesses.error} />
    </div>
  );
}

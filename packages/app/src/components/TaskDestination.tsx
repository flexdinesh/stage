import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState, type MouseEvent, type ReactNode } from "react";
import { connectionCapabilityOptions, keys, useDestinations, useHarnesses, useMachines } from "../api/queries.ts";
import type { AddedWorkspace, Harness, HarnessConnection, RunBy, Workspace } from "../api/types.ts";
import { pickerFooter } from "../lib/connectionAvailability.ts";
import { MACHINES_PATH, connectionSettingsPath } from "../lib/machinePages.ts";
import { age, relativeTime } from "../lib/format.ts";
import { machinePresence } from "../lib/machines.ts";
import { loadChip, overloadText } from "../lib/machineLoad.ts";
import { POLL } from "../lib/polling.ts";
import {
  autoHome, availableTaskWorkspaces, blockedTaskWorkspaces, fallbackHint, machineHarness, matchingTaskWorkspace, noMatchingWorkspace, projectConnections, projectRecency,
  startingConnection, suggestedTaskWorkspace, workspaceIdentity, workspaceLine, type LastDestination, type WorkspaceIdentity,
} from "../lib/taskForm.ts";
import { distinctLabel } from "../lib/projectGroups.ts";
import { addedChoice } from "../lib/workspaceAdd.ts";
import { useApi } from "../platform/context.tsx";
import { AUTO_MACHINE, offersAuto, targetConnection } from "../lib/runTarget.ts";
import { AddWorkspacePanel } from "./AddWorkspace.tsx";
import { AUTO_DETAIL, MachineIcon } from "./MachineLabel.tsx";
import { IconAutoMachine, IconClose, IconPlus, IconRefresh } from "./icons.tsx";
import { useConnectionAvailability } from "./LaunchGate.tsx";
import { Combobox, ErrorText, Field, IconButton, Marker, SkeletonLine, TextLink, type ComboboxOption } from "./ui.tsx";
import { ConnectionLabel, HarnessMark, useHarnessOrder } from "./HarnessMark.tsx";
import { useActiveTeam } from "./access/SessionContext.ts";

/** The Workspace line of saved work whose destination the caller cannot use (Teams v1). */
export const SAVED_WITHOUT_ACCESS = "You don't have access to this destination. Saving keeps it; choose one of yours to start it yourself.";

/** The Machine option for no machine, harness or workspace yet (connection null). */
const LATER = "later";
/** The option of a saved machine or harness that can't take new work. */
const SAVED = "saved";

/** A Machine or Harness choice as the connection it means, and whether Stage picks the machine. */
interface DestinationChoice {
  connection: number | null;
  auto: boolean;
}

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
 * The form's machine, harness and workspace. A connection is one harness on one machine, so the form holds that and
 * shows it as two choices. Null is a choice ("Decide later": no harness, no workspace, no config); a new form
 * (`allowPrefill`) opens on this device's last destination, else the default, else the only connected harness.
 * Changing machine keeps the harness it also runs (machineHarness), and either change keeps the same workspace when
 * the new connection lists it (matchingTaskWorkspace).
 */
export function useTaskDestination({ initialConnection, initialWorkspace, initialAuto, allowAuto, lastUsed, allowPrefill, projectId, enabled }: {
  initialConnection: number | null;
  initialWorkspace: WorkspaceChoice | null;
  /** The task is Auto: Stage picks its machine at start. */
  initialAuto: boolean;
  /** A schedule's tasks each run on its own machine: Auto is a task's choice. */
  allowAuto: boolean;
  /** The destination last used on this device: where a new form opens when still choosable, and each machine's harness. */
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
    /** The workspace chosen before changing connection, which this one (or none) lacks: the next change looks for it. */
    missed?: WorkspaceIdentity;
    /** Decide later: the harness chosen before, for the next machine. */
    harness?: Harness;
  }>(() => ({
    connection: allowPrefill ? undefined : initialConnection,
    workspace: allowPrefill ? undefined : initialWorkspace,
  }));
  // Auto (opt-in): the connection only gives the harness, workspace and models; Stage picks the machine at start.
  const [toAuto, setToAuto] = useState(initialAuto);
  // A machine or harness was picked by hand.
  const [touched, setTouched] = useState(false);
  // The connection the form opened on instead of the last used (or default) one, until a connection is chosen.
  const [fellBack, setFellBack] = useState<{ from: number; to: number } | null>(null);
  const connection = draft.connection ?? null;
  const picked = harnesses.connection(connection);
  const auto = toAuto && allowAuto && picked !== undefined;
  const { availability, choices, broken, sole } = useConnectionAvailability();
  const order = useHarnessOrder();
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
  const last = choices.find((c) => c.id === lastUsed?.connectionId);
  const candidates = projectId === undefined || catalog.data === undefined ? [] : projectConnections(choiceIds, catalog.data.destinations, projectId);
  const homeFor = (harness: Harness, project: number | undefined, current: number | null) => autoHome({
    harness, choices, current, runnable: (c) => availability(c).kind === "runnable",
    candidates: project === undefined || catalog.data === undefined ? [] : projectConnections(choiceIds, catalog.data.destinations, project),
  });
  const lastAuto = last !== undefined && lastUsed?.auto === true && allowAuto && offersAuto(last.harness, choices) ? last.harness : null;
  const start = last === undefined ? choices.find((c) => c.id === initialConnection)?.id ?? sole ?? null
    : lastAuto === null ? last.id : homeFor(lastAuto, projectId, last.id);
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
      const like = last !== undefined && lastUsed?.workspace != null && opened.connectionId !== null && (projectId === undefined || lastUsed.workspace.groupProjectId === projectId)
        ? lastUsed.workspace : undefined;
      const stillAuto = lastAuto !== null && choices.find((c) => c.id === opened.connectionId)?.harness === lastAuto;
      setToAuto(stillAuto);
      setDraft({ connection: opened.connectionId, workspace: undefined, ...(like === undefined ? {} : { match: { like, carried: false } }) });
      if (opened.fellBackFrom !== null && opened.connectionId !== null && !stillAuto) setFellBack({ from: opened.fellBackFrom, to: opened.connectionId });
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
      : { connection, workspace: allowPrefill ? undefined : null, ...(draft.match.carried ? { missed: draft.match.like } : {}) });
  }
  // After a miss only the same project is suggested: a machine's one other workspace is not what was chosen.
  const suggestIn = projectId ?? draft.missed?.groupProjectId;
  const prefill = draft.workspace !== undefined || draft.match !== undefined || suggestIn === null ? undefined : suggestedTaskWorkspace(rows, suggestIn);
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
  const byOrder = (a: Harness, b: Harness) => order.indexOf(a) - order.indexOf(b);
  const kindsOn = (machineId: number) => choices.filter((c) => c.machineId === machineId).map((c) => c.harness).toSorted(byOrder);
  // Auto needs a harness that runs on two or more machines; a saved Auto keeps its own.
  const autoKinds = [...new Set(choices.map((c) => c.harness))]
    .filter((kind) => allowAuto && (auto && picked?.harness === kind || offersAuto(kind, choices))).toSorted(byOrder);
  const defaultConnection = allowPrefill ? harnesses.connection(initialConnection) : undefined;
  const machineOption = (c: HarnessConnection): ComboboxOption => {
    const host = machineOf(c);
    const isOffline = availability(c).kind === "offline";
    // Offline: how long ("offline · 4d"), yellow once it needs a look; a connecting machine reads plain offline.
    const presence = isOffline && host !== undefined ? machinePresence(host) : null;
    const offlineChip = presence !== null && presence.kind !== "negotiating" ? presence.chip : "offline";
    const load = loadChip(host);
    return {
      value: String(c.machineId), label: machineLabel(c), icon: <MachineIcon look={host} />,
      chip: isOffline ? offlineChip : load !== null ? load.chip : c.machineId === defaultConnection?.machineId ? "default" : undefined,
      chipTone: isOffline ? (presence?.tone === "need" ? "need" : undefined) : load?.chipTone,
      marks: kindsOn(c.machineId).map((kind) => <HarnessMark key={kind} kind={kind} />),
    };
  };
  const harnessOption = (kind: Harness): ComboboxOption => ({
    value: kind, label: harnesses.kindName(kind), icon: <HarnessMark kind={kind} size={14} label={false} />,
  });
  const rank = (c: HarnessConnection) => {
    const at = machines.findIndex((m) => m.id === c.machineId);
    return at < 0 ? machines.length : at;
  };
  const machineOptions: ComboboxOption[] = [
    { value: LATER, label: "Decide later" },
    ...(autoKinds.length === 0 ? [] : [{ value: AUTO_MACHINE, label: "Auto", icon: <span className="machine-icon"><IconAutoMachine /></span>, detail: AUTO_DETAIL }]),
    ...choices.filter((c, i) => choices.findIndex((o) => o.machineId === c.machineId) === i).toSorted((a, b) => rank(a) - rank(b)).map(machineOption),
  ];
  const harnessOptions: ComboboxOption[] = auto ? autoKinds.map(harnessOption) : picked === undefined ? [] : choices
    .filter((c) => c.machineId === picked.machineId).toSorted((a, b) => byOrder(a.harness, b.harness)).map((c) => ({
      ...harnessOption(c.harness), detail: distinctLabel(c.label, harnesses.kindName(c.harness), machineLabel(c)),
      chip: c.id === defaultConnection?.id ? "default" : undefined,
    }));
  let machineValue = opening ? "" : connection === null ? LATER : auto ? AUTO_MACHINE : picked === undefined ? SAVED : String(picked.machineId);
  let harnessValue: string = picked?.harness ?? "";
  // A saved connection that can't take new work stays shown (never swapped silently), with why.
  const unread = connection !== null && picked === undefined && !harnesses.loaded;
  if (connection !== null && !usable && !unread && !auto) {
    harnessValue = SAVED;
    const chip = picked === undefined ? (noAccess ? "no access" : undefined) : !picked.active ? "retired" : pickedState.kind === "broken" ? pickedState.label : "not set up";
    harnessOptions.push(picked === undefined ? { value: SAVED, label: "Saved harness", chip, disabled: true }
      : { ...harnessOption(picked.harness), value: SAVED, chip, disabled: true });
    if (picked === undefined) machineOptions.push({ value: SAVED, label: "Saved machine", chip, disabled: true });
    else if (!machineOptions.some((o) => o.value === machineValue)) {
      machineOptions.push({ value: SAVED, label: machineLabel(picked), icon: <MachineIcon look={machineOf(picked)} />, chip, disabled: true });
      machineValue = SAVED;
    }
  }

  const loading = opening || connection !== null && (!harnesses.loaded || refreshing || (usable && (inventory.isPending || state === "pending" || state === "refreshing")));
  const machine = picked === undefined ? undefined : machineLabel(picked);
  const place = picked === undefined ? "The saved harness" : `${harnesses.kindName(picked.harness)} on ${machine}`;
  let status: string | null = null;
  if (noAccess) status = SAVED_WITHOUT_ACCESS;
  // The person asked for this one, so it says so; the first read shows as a bar (`loading`).
  else if (refreshing) status = "Discovering workspaces…";
  else if (loading) status = null;
  else if (connection !== null && pickedState.kind === "broken" && picked !== undefined) {
    status = `${place} is ${pickedState.label}.`;
  } else if (connection !== null && (!usable || state === "unavailable" || state === "retired")) {
    status = `${place} is unavailable.${saved == null ? "" : " The saved workspace needs verification."}`;
  } else if (offline && rows.length === 0 && blocked.length === 0) {
    status = `${machine} is offline. Its workspaces show once it is back.`;
  } else if (inventory.isError || refresh.isError || state === "stale") {
    status = "Couldn’t verify the workspace inventory. Refresh workspaces to try again.";
  } else if (savedBlocked !== undefined) {
    status = savedBlocked.blockedReason;
  } else if (ready && saved != null && selected === undefined) {
    status = "The selected workspace is no longer available. Choose a workspace to run this work.";
  } else if (ready && rows.length === 0 && blocked.length > 0) {
    status = "No workspace here can start work yet. Open the list to see why.";
  } else if (ready && rows.length === 0) {
    status = `${place} has no ${inventory.data?.workspaces.length === 0 ? "known" : "eligible"} workspaces.`;
  } else if (draft.missed !== undefined && saved == null && machine !== undefined) {
    status = noMatchingWorkspace(auto ? null : machine);
  }
  const projectTitle = catalog.data?.projects.find((p) => p.id === projectId)?.title;
  // Names what changed: the machine, the harness, or both.
  const fallbackNote = (from: number, to: number) => {
    const [a, b] = [harnesses.connection(from), harnesses.connection(to)];
    const name = (c: HarnessConnection | undefined, id: number) => c === undefined ? harnesses.name(id)
      : a?.harness === b?.harness ? machineLabel(c) : a?.machineId === b?.machineId ? harnesses.kindName(c.harness)
      : `${harnesses.kindName(c.harness)} · ${machineLabel(c)}`;
    return fallbackHint(projectTitle, name(a, from), name(b, to));
  };
  const pickedMachine = picked === undefined ? undefined : machineOf(picked);
  const overload = pickedMachine === undefined ? null : overloadText(pickedMachine);
  const refreshedAt = inventory.data?.inventory?.refreshedAt ?? null;
  // One line under the fields, in order: where the form opened, then what the machine means for the work.
  const note = fellBack !== null ? fallbackNote(fellBack.from, fellBack.to)
    : auto ? "Starts on a machine with this project that isn't busy."
    : overload !== null ? `${overload}.`
    : !offline ? null
    : allowAuto ? `${machine} is offline. The task waits in the backlog until it is back.`
    : `Last-known workspaces from ${machine}${refreshedAt == null ? "" : `, refreshed ${relativeTime(refreshedAt)}`}.`;
  const inHand = picked?.harness ?? draft.harness ?? null;
  const project = projectId ?? selected?.groupProjectId ?? draft.missed?.groupProjectId ?? undefined;
  const autoChoice = (kind: Harness | undefined): DestinationChoice =>
    ({ connection: kind === undefined ? null : homeFor(kind, project, connection), auto: kind !== undefined });
  // Broken harnesses on the picked machine are left out of its list, so its footer says so.
  const brokenHere = auto || picked === undefined ? [] : broken.filter((id) => id !== connection && harnesses.connection(id)?.machineId === picked.machineId);

  return {
    harnesses, picked, connection, machineOptions, machineValue, harnessOptions, harnessValue, note, workspaceOptions, selected, status, loading, projectId,
    /** The chosen connection's machine is offline: work saves to backlog and starts once it is back. */
    offline,
    /** No connection can take new work (none set up, or every one needs repair). */
    noChoices: harnesses.loaded && choices.length === 0,
    footer: pickerFooter(broken),
    harnessFooter: brokenHere.length === 0 ? null : pickerFooter(brokenHere),
    repair: connection !== null && broken.includes(connection) ? connectionSettingsPath(connection) : null,
    /** Blocked rows stay browsable so their reasons can be read. */
    canBrowse: rows.length > 0 || blocked.length > 0,
    workspaceId: saved?.id ?? prefill?.workspaceId ?? null,
    canRefresh: pickedState.kind === "runnable",
    refreshing,
    canPlan: usable,
    /** The saved machine and harness are not read yet. */
    unread,
    /** A new form that has not picked where it opens yet. */
    opening,
    workspacePlaceholder: connection === null ? "No workspace" : "Choose a workspace…",
    auto,
    /** A machine or harness was picked by hand (not the one the form opened on). */
    touched,
    connectionName: picked === undefined ? harnesses.name(connection) : <ConnectionLabel kind={picked.harness} machine={machineOf(picked) ?? { label: machineLabel(picked) }} label={picked.label} />,
    /** The connection a Machine option means: the harness in hand when it runs there. */
    machineChoice(value: string): DestinationChoice {
      if (value === LATER) return { connection: null, auto: false };
      if (value === AUTO_MACHINE) return autoChoice(machineHarness(autoKinds, inHand, undefined));
      const machineId = Number(value);
      const harness = machineHarness(kindsOn(machineId), inHand, lastUsed?.harnesses[value]);
      return { connection: targetConnection({ machineId, harness: harness ?? null }, choices)?.id ?? null, auto: false };
    },
    /** The connection a Harness option means on the chosen machine, or under Auto. */
    harnessChoice(kind: string): DestinationChoice {
      if (auto) return autoChoice(kind);
      return { connection: targetConnection({ machineId: picked?.machineId ?? null, harness: kind }, choices)?.id ?? null, auto: false };
    },
    /** Null: decide later. `auto`: Stage picks the machine; this connection gives the rest. */
    chooseConnection({ connection: id, auto: nextAuto }: DestinationChoice) {
      refresh.reset();
      setTouched(true);
      setToAuto(nextAuto);
      setFellBack(null);
      if (id === connection) return;
      // Look for the chosen (or still sought) workspace on the new connection.
      const like = selected === undefined ? draft.match?.like ?? draft.missed : workspaceIdentity(selected);
      const workspace = allowPrefill ? undefined : null;
      if (id === null) setDraft({ connection: id, workspace: null, ...(like === undefined ? {} : { missed: like }), ...(inHand === null ? {} : { harness: inHand }) });
      else setDraft({ connection: id, workspace, ...(like === undefined ? {} : { match: { like, carried: true } }) });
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

export function TaskDestinationFields({ destination: d, readOnly, canClear, checkingLaunch, backlogNeedsWorkspace, repeat, projectMove, onDestination, onWorkspace, onAdded, onClose }: {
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
  /** A machine or harness was picked. */
  onDestination: (choice: DestinationChoice) => void;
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
  // refresh/clear buttons, so picking a machine, harness or workspace never moves the form.
  const line = workspaceLine({ status: d.status, loading: d.loading, note: d.note, path: pathText, checkingLaunch, backlogNeedsWorkspace, hasConnection: d.connection !== null, ...(repeat === undefined ? {} : { repeat }) });
  // The global New task drawer survives navigation. Leave it open only for a modified click into another tab.
  const leaveForSettings = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.button === 0 && !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey) onClose();
  };
  const noHarness = !readOnly && d.noChoices && d.repair === null && d.connection === null;
  const workspaceHint = readOnly
    ? pathText === null ? undefined : <span className="font-mono wrap-anywhere">{pathText}</span>
    : noHarness ? <>Connect a harness in <TextLink to={MACHINES_PATH} onClick={leaveForSettings} variant="rest">Machines</TextLink> to let Stage run it.</>
    : <span role="status" className={line.isPath ? "font-mono wrap-anywhere" : undefined}>
        {line.pending === true ? <SkeletonLine label={line.text} className="w-48" /> : line.text}
        {d.repair === null ? null : <> <TextLink to={d.repair} onClick={leaveForSettings} variant="rest">Fix in Machines</TextLink> or choose another.</>}
      </span>;
  const footer = (f: typeof d.footer) => (
    <span className="inline-flex w-full min-w-0 items-center gap-2">
      {f.text === null ? null : <><Marker tone="idle" />{f.text}</>}
      <TextLink to={f.to} onClick={leaveForSettings} variant="rest" className="ml-auto shrink-0 font-sans text-small text-fg">{f.link}</TextLink>
    </span>
  );
  return (
    <div className="flex flex-col gap-2">
      <div className="grid min-w-0 grid-cols-2 gap-3">
        <Field label="Machine">
          {(id) => <Combobox id={id} value={d.machineValue} options={d.machineOptions} onChange={(next) => onDestination(d.machineChoice(next))}
            listLabel="Machines" loading={d.unread || d.opening ? "Loading machine" : undefined}
            searchable={false} autoFocus={!readOnly} disabled={readOnly} footer={footer(d.footer)} />}
        </Field>
        <Field label="Harness">
          {(id) => <Combobox id={id} value={d.harnessValue} options={d.harnessOptions} onChange={(next) => onDestination(d.harnessChoice(next))}
            listLabel="Harnesses" placeholder="No harness" loading={d.unread || d.opening ? "Loading harness" : undefined}
            searchable={false} disabled={readOnly || d.connection === null} footer={d.harnessFooter === null ? undefined : footer(d.harnessFooter)} />}
        </Field>
        <Field label="Workspace" hint={workspaceHint} className="col-span-2">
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

// The Harnesses tab of a machine's page: its harness connections as one-line rows (name, where, state,
// Manage), its closing Add harness row (a menu, with its reason when disabled), and the Manage drawer holding
// the harness's setup panel, where Disconnect and Remove connection also live. Rows never expand. On phone the whole
// row opens Manage.
// A disconnected connection stays a row until it is removed or connected again.
// A machine whose setup cannot run lists its connections on record, read-only.
// Logic: lib/connectionRows.ts.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { useSearchParams } from "react-router";
import { keys, useForgetConnection, useHarnesses, usePreferences, useScopedHarnessDescriptors } from "../api/queries.ts";
import type { HarnessConnection, HarnessDescriptor, HarnessStatus, Machine, MachinePackage, ReplacedConnection } from "../api/types.ts";
import { harnessSlots } from "../harnesses/index.ts";
import { addConnectionOptions, addConnectionReason, connectShortcuts, connectedElsewhere, connectionRows, emptyConnectionsHint, listNames, machineLive, type ConnectionRowModel } from "../lib/connectionRows.ts";
import { availableSetupActions } from "../lib/connectionSetup.ts";
import { isDisconnected, removeConnectionPrompt, usageText } from "../lib/harnesses.ts";
import { useApi } from "../platform/context.tsx";
import { machineSetupAlert } from "../lib/machines.ts";
import { fixStep } from "../lib/packages.ts";
import { connectionAccessLine, ownsConnection, ownsMachine } from "../lib/sharing.ts";
import { POLL } from "../lib/polling.ts";
import { distinctLabel } from "../lib/projectGroups.ts";
import { inventoryRefreshable } from "../lib/workspaceInventory.ts";
import { ConnectionDeclaredActions } from "./ConnectionDeclaredActions.tsx";
import { CheckConnection, ConfirmConnectionAction, HarnessFacts, OwnerActions, ReplacedConnectionNotice, type ConnectionConfirmation } from "./HarnessPresentation.tsx";
import { HarnessLabel } from "./HarnessMark.tsx";
import { IconMore, IconPlus, IconRefresh } from "./icons.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { MachineText } from "./MachineText.tsx";
import { ConnectionCapabilities } from "./ConnectionCapabilities.tsx";
import { ConnectionRow, ConnectionRowTarget, MachineScope, targetedRowClass } from "./ConnectionRow.tsx";
import { WorkspaceInventoryStatus } from "./WorkspaceInventoryStatus.tsx";
import { Alert, Button, Drawer, ErrorText, Hint, IconButton, Menu, MenuItem, Meta, Panel, QueryState, Row, RowList, cx, useMenu } from "./ui.tsx";

export { MachineScope } from "./ConnectionRow.tsx";

/** What a harness's package here needs first, in words; null: nothing, or the machine can't say; undefined: not known yet. */
export type PackageNeeds = (kind: string) => string | null | undefined;

/** A machine's rows and Add harness options; call inside its MachineScope. */
export function useMachineConnections(machine: Machine, machines: readonly Machine[], needs?: PackageNeeds) {
  const harnesses = useHarnesses();
  const live = machineLive(machine);
  const descriptors = useScopedHarnessDescriptors(live);
  const rows = connectionRows(machine, harnesses.connection);
  const kinds = live ? (descriptors.data?.harnesses ?? null) : [];
  const container = descriptors.data?.machine.profile.kind === "container";
  const elsewhere = (kind: string) => connectedElsewhere(machines, machine.id, harnesses.connection, kind);
  const options = kinds === null ? null : addConnectionOptions(kinds, rows, elsewhere, container, needs);
  const descriptor = (kind: string): HarnessDescriptor | undefined => kinds?.find((d) => d.kind === kind) ?? harnesses.descriptor(kind);
  const workers = machines.filter((o) => o.kind === "remote" && o.id !== machine.id).map((o) => o.label);
  return { live, rows, options, addReason: addConnectionReason(machine, options), descriptor, elsewhere, container, workers };
}

/**
 * The Manage (or Add) drawer's subject: a harness on the machine; `disconnected` when its row is a disconnected one;
 * `elsewhere`, when adding, the other machines it is already connected on.
 */
export type ManageTarget = { descriptor: HarnessDescriptor; disconnected?: ConnectionRowModel; actionId?: string; connectionId?: number; elsewhere?: readonly string[] };

/** The machine's last row: Add harness, a menu of its connectable harnesses (connected ones listed disabled); disabled, its reason beside it. */
function AddConnectionRow({ machine, connections, onPick }: { machine: Machine; connections: ReturnType<typeof useMachineConnections>; onPick: (t: ManageTarget) => void }) {
  const menu = useMenu();
  const trigger = useRef<HTMLButtonElement>(null);
  const reason = connections.addReason;
  // Offline, the machine's header already says so: the reason stays on the button's title only.
  const quiet = machine.status === "offline";
  return (
    <div className="relative flex min-h-11 flex-wrap items-center gap-x-3 gap-y-1 px-3 py-1.5 before:absolute before:inset-x-3 before:top-0 before:h-px before:bg-line md:min-h-control">
      {/* Not every browser shows a disabled button's title, so it sits on a wrapper. */}
      <span title={quiet && reason !== null ? reason : undefined} className="inline-flex">
        <Button ref={trigger} small variant="ghost" className="-ml-2 max-md:h-11" disabled={reason !== null} aria-label={quiet && reason !== null ? `Add harness on ${machine.label}: ${reason}` : `Add harness on ${machine.label}`} {...menu.triggerProps}>
          <IconPlus size={14} /> Add harness
        </Button>
      </span>
      {reason === null || quiet ? null : <Hint className="wrap-anywhere"><MachineText text={reason} machine={machine.label} /></Hint>}
      <Menu menu={menu} label={`Add harness on ${machine.label}`} className="bottom-auto max-h-[44dvh] w-64 overflow-y-auto [position-try-fallbacks:flip-block,flip-inline,flip-block_flip-inline]!">
        {(connections.options ?? []).map((o) => (
          <MenuItem
            key={o.kind}
            reason={o.reason}
            note={o.note === null ? null : <MachineText text={o.note} machine={connections.elsewhere(o.kind)} />}
            detail={o.detail}
            onSelect={() => {
              const descriptor = connections.descriptor(o.kind);
              if (descriptor !== undefined) {
                trigger.current?.focus();
                onPick({ descriptor, elsewhere: connections.elsewhere(o.kind) });
              }
            }}
          >
            {o.name}
          </MenuItem>
        ))}
      </Menu>
    </div>
  );
}

/** What Share opens: one connection of the machine. */
export type ShareConnection = { id: number; name: string };

/**
 * The machine's connection rows, then Add harness; a live machine without any offers a Connect button per harness
 * it can add. `onShare` (Teams v1, the owner) puts Share on each row.
 */
export function ConnectionRowList({ machine, connections, onManage, onShare }: {
  machine: Machine;
  connections: ReturnType<typeof useMachineConnections>;
  onManage: (t: ManageTarget) => void;
  onShare?: ((c: ShareConnection) => void) | undefined;
}) {
  return (
    <>
      <ConnectionRowItems machine={machine} connections={connections} onManage={onManage} onShare={onShare} />
      <AddConnectionRow machine={machine} connections={connections} onPick={onManage} />
    </>
  );
}

/**
 * A machine reached only through connection grants (Teams v1): the permitted connections, read-only. No setup,
 * descriptors, inventory, Manage or Share: none of them are the recipient's.
 */
export function GrantedConnectionRows({ machine }: { machine: Machine }) {
  const harnesses = useHarnesses();
  const defaultId = usePreferences().data?.defaultConnectionId ?? null;
  const targetId = useTargetConnection();
  if (machine.connections.length === 0) return <Hint className="px-3 py-2">No connections shared with you here.</Hint>;
  const offline = machine.status === "offline";
  return (
    <RowList label={`${machine.label} connections`}>
      {machine.connections.map((c) => {
        const known = harnesses.connection(c.id);
        return (
          <ConnectionRowTarget key={c.id} value={{ id: c.id, targeted: c.id === targetId, access: connectionAccessLine(known, machine) }}>
            <ConnectionRow
              kind={c.harness}
              name={harnesses.kindName(c.harness)}
              machine={machine}
              detail={offline ? <MachineText text={`waiting for ${machine.label}`} machine={machine.label} /> : c.label}
              chip={null}
              isDefault={c.id === defaultId}
            />
          </ConnectionRowTarget>
        );
      })}
    </RowList>
  );
}

/**
 * A live machine without connections: what runs there, then a Connect button per harness it can add. A harness whose
 * one-click local setup can't run there shows disabled, its reason listed under the buttons (a container's is the
 * hint itself); Add harness still pairs it by URL.
 */
function EmptyMachine({ machine, connections, onManage }: { machine: Machine; connections: ReturnType<typeof useMachineConnections>; onManage: (t: ManageTarget) => void }) {
  const hintId = useId();
  const shortcuts = connectShortcuts(connections.options);
  const blocked = connections.container ? [] : shortcuts.filter((o) => o.reason !== null);
  const hint = emptyConnectionsHint(machine, connections.container, connections.workers, blocked.map((o) => o.name));
  return (
    <div className="flex flex-col gap-1.5 px-3 py-2">
      <div className="flex min-h-11 flex-wrap items-center gap-x-3 gap-y-2 md:min-h-control">
        <Hint id={hintId}><MachineText text={hint} machine={[machine.label, ...connections.workers]} /></Hint>
        {shortcuts.map((o) => (
          // Not every browser shows a disabled button's title, so it sits on a wrapper.
          <span key={o.kind} title={o.reason ?? undefined} className="inline-flex">
            <Button
              small
              className="max-md:h-11"
              disabled={o.reason !== null}
              aria-label={`${o.label} on ${machine.label}`}
              aria-describedby={o.reason === null ? undefined : connections.container ? hintId : `${hintId}-${o.kind}`}
              onClick={() => {
                const descriptor = connections.descriptor(o.kind);
                if (descriptor !== undefined) onManage({ descriptor, elsewhere: connections.elsewhere(o.kind) });
              }}
            >
              {o.label}
            </Button>
          </span>
        ))}
      </div>
      {blocked.length === 0 ? null : (
        <ul aria-label={`Why ${machine.label} can't connect these automatically`} className="flex flex-col gap-0.5">
          {blocked.map((o) => (
            <li key={o.kind} id={`${hintId}-${o.kind}`}><Hint inline className="wrap-anywhere"><span className="mr-2 font-medium text-fg">{o.name}</span>{o.reason}</Hint></li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** The connection a link targets (`?connection=id`, as pickers and launch alerts link here); null when none. */
export function useTargetConnection(): number | null {
  const [params] = useSearchParams();
  const raw = params.get("connection");
  const id = raw === null ? Number.NaN : Number(raw);
  return Number.isInteger(id) ? id : null;
}

/** A linked row stays outlined until the page is used. */
export function useClearTarget() {
  const targetId = useTargetConnection();
  const [, setParams] = useSearchParams();
  useEffect(() => {
    if (targetId === null) return;
    const clear = () => setParams((params) => {
      params.delete("connection");
      return params;
    }, { replace: true });
    window.addEventListener("pointerdown", clear, { once: true });
    window.addEventListener("keydown", clear, { once: true });
    return () => {
      window.removeEventListener("pointerdown", clear);
      window.removeEventListener("keydown", clear);
    };
  }, [targetId, setParams]);
}

function ConnectionRowItems({ machine, connections, onManage, onShare }: {
  machine: Machine;
  connections: ReturnType<typeof useMachineConnections>;
  onManage: (t: ManageTarget) => void;
  onShare: ((c: ShareConnection) => void) | undefined;
}) {
  const defaultId = usePreferences().data?.defaultConnectionId ?? null;
  const targetId = useTargetConnection();
  const harnesses = useHarnesses();
  if (connections.rows.length === 0) {
    if (!connections.live) return <Hint className="px-3 py-2">No harness connections.</Hint>;
    return <EmptyMachine machine={machine} connections={connections} onManage={onManage} />;
  }
  const row = (r: ConnectionRowModel) => {
    const descriptor = connections.descriptor(r.harness);
    const isDefault = r.id === defaultId;
    const target = descriptor === undefined ? undefined : { descriptor, connectionId: r.id };
    if (!connections.live || descriptor === undefined || !descriptor.available || !descriptor.connectable) {
      return <RecordedRow machine={machine} row={r} isDefault={isDefault} descriptor={descriptor}
        onManage={target === undefined ? undefined : () => onManage(target)} />;
    }
    if (r.disconnected) return <DisconnectedRow machine={machine} row={r} isDefault={isDefault}
      onManage={() => onManage({ descriptor, connectionId: r.id, disconnected: r })} />;
    const { Row: HarnessRow } = harnessSlots(r.harness);
    return <HarnessRow descriptor={descriptor} machine={machine} onManage={() => onManage({ descriptor, connectionId: r.id })}
      overflow={<ConnectionActionMenu descriptor={descriptor} machine={machine} onPick={(actionId) => onManage({ descriptor, connectionId: r.id, actionId })} />}
      isDefault={isDefault} />;
  };
  return (
    <RowList label={`${machine.label} connections`}>
      {connections.rows.map((r) => (
        <ConnectionRowTarget key={r.id} value={{
          id: r.id,
          targeted: r.id === targetId,
          access: connectionAccessLine(harnesses.connection(r.id), machine),
          onShare: onShare === undefined ? undefined : () => onShare({ id: r.id, name: harnesses.kindName(r.harness) }),
        }}>{row(r)}</ConnectionRowTarget>
      ))}
    </RowList>
  );
}

function ConnectionActionMenu({ descriptor, machine, onPick }: {
  descriptor: HarnessDescriptor;
  machine: Machine;
  onPick: (id: string) => void;
}) {
  const { Presentation } = harnessSlots(descriptor.kind);
  return (
    <Presentation kind={descriptor.kind} enabled>
      {(status) => <ConnectionActionItems descriptor={descriptor} machine={machine} status={status} onPick={onPick} />}
    </Presentation>
  );
}

function ConnectionActionItems({ descriptor, machine, status, onPick }: {
  descriptor: HarnessDescriptor;
  machine: Machine;
  status: HarnessStatus | undefined;
  onPick: (id: string) => void;
}) {
  const menu = useMenu();
  const trigger = useRef<HTMLButtonElement>(null);
  const actions = status === undefined ? [] : availableSetupActions(descriptor.setup.actions, status.actions);
  if (actions.length === 0) return null;
  const label = `${descriptor.name} actions on ${machine.label}`;
  return (
    <>
      <IconButton ref={trigger} small label={label} icon={IconMore} data-focus-return={`connection-actions:${machine.id}:${descriptor.name}`} aria-haspopup="menu" {...menu.triggerProps} />
      <Menu menu={menu} label={label} align="right" className="w-64">
        {actions.map((action) => (
          <MenuItem key={action.id} danger={action.destructive}
            reason={action.availability.available ? null : action.availability.reason || "Unavailable"}
            onSelect={() => {
              trigger.current?.focus();
              onPick(action.id);
            }}>
            {action.label}
          </MenuItem>
        ))}
      </Menu>
    </>
  );
}

/** The steps of the harness's package, from Manage: `p` undefined where they can't run. */
export type PackageFix = { p: MachinePackage | undefined; open: (step: "install" | "signIn") => void };

/** The harness's setup, or a scoped action selected from the invoking row. */
export function ManageDrawer({ machine, target, fix, onClose }: { machine: Machine; target: ManageTarget; fix?: PackageFix; onClose: () => void }) {
  return (
    <Drawer title={`${target.descriptor.name} on ${machine.label}`} heading={<><HarnessLabel kind={target.descriptor.kind} /> on <MachineName name={machine.label} look={machine} /></>} onClose={onClose}>
      <MachineScope machine={machine}>
        <ManageBody machine={machine} target={target} {...(fix === undefined ? {} : { fix })} onClose={onClose} />
      </MachineScope>
    </Drawer>
  );
}

/** Inside its machine's MachineScope. */
export function ManageBody(props: ManageBodyProps) {
  // Teams v1: a machine grantee configures but never disconnects or removes.
  return <OwnerActions value={ownsMachine(props.machine)}><HarnessManage {...props} /></OwnerActions>;
}

type ManageBodyProps = { machine: Machine; target: ManageTarget; fix?: PackageFix; onClose: () => void };

function HarnessManage({ machine, target, fix, onClose }: ManageBodyProps) {
  const [actionId, select] = useState(target.actionId);
  const [replaced, setReplaced] = useState<ReplacedConnection | null>(null);
  const descriptors = useScopedHarnessDescriptors(machineLive(machine));
  const descriptor = descriptors.data?.harnesses.find((entry) => entry.kind === target.descriptor.kind) ?? target.descriptor;
  const { Setup, Presentation, handledSetupActions, packageStep } = harnessSlots(descriptor.kind);
  const live = machineLive(machine) && descriptor.available && descriptor.connectable;
  // Adding (no row yet): the other machines it is already connected on.
  const elsewhere = target.connectionId === undefined && target.disconnected === undefined ? (target.elsewhere ?? []) : [];
  if (!live) {
    return <RecordedConnection machine={machine} descriptor={descriptor} id={target.connectionId}
      {...(machineLive(machine) && descriptors.error !== null ? { retry: () => descriptors.refetch({ throwOnError: true }) } : {})} />;
  }
  return (
    <Presentation kind={descriptor.kind} enabled>
      {(status) => {
        const changed = actionId !== undefined && status !== undefined && status.connectionId !== target.connectionId;
        const actions = status === undefined || changed ? [] : availableSetupActions(descriptor.setup.actions, status.actions)
          .filter((action) => actionId === undefined ? !handledSetupActions(action.id) : action.id === actionId);
        const step = actionId !== undefined || fix?.p === undefined || status === undefined ? null : fixStep(fix.p, packageStep?.(status) ?? null);
        return (
          <div className="flex min-w-0 flex-col gap-3.5">
            <ReplacedConnectionNotice replaced={replaced} />
            {step === null ? null : (
              <Alert actions={<Button small className="max-md:h-11" onClick={() => fix?.open(step)}>{step === "install" ? "Install" : "Sign in"}</Button>}>
                {step === "install" ? <>You can install {descriptor.name} on <MachineName name={machine.label} look={machine} className="align-bottom" /> from here.</>
                  : <>You can sign in to {descriptor.name} on <MachineName name={machine.label} look={machine} className="align-bottom" /> from here.</>}
              </Alert>
            )}
            {elsewhere.length === 0 || status?.configured === true ? null : (
              <Hint className="wrap-anywhere">
                <MachineText text={`${descriptor.name} is already connected on ${listNames(elsewhere)}. Check whether you need another connection.`} machine={elsewhere} />
              </Hint>
            )}
            {actionId === undefined ? <Setup descriptor={descriptor} remoteOnly={descriptors.data?.machine.profile.kind === "container"} /> : (
              <div><Button small onClick={() => select(undefined)}>Back to Manage</Button></div>
            )}
            {changed ? <Hint>This connection changed. Open its current row to run an action.</Hint> : null}
            {actions.length === 0 || status === undefined ? null : (
              <Panel title={actionId === undefined ? "Actions" : actions[0]?.label ?? "Action"}>
                <ConnectionDeclaredActions descriptor={descriptor} status={status} actions={actions} onReplaced={setReplaced} />
              </Panel>
            )}
            {actionId !== undefined || target.disconnected !== undefined ? null : <ConnectionCapabilities descriptor={descriptor} />}
            {actionId === undefined && status?.configured && status.connectionId > 0 ? <ConnectionInventory id={status.connectionId} /> : null}
            {actionId !== undefined || target.disconnected === undefined ? null : <RemoveDisconnected id={target.disconnected.id} onRemoved={onClose} />}
          </div>
        );
      }}
    </Presentation>
  );
}

function RecordedConnection({ machine, descriptor, id, retry }: {
  machine: Machine;
  descriptor: HarnessDescriptor;
  id: number | undefined;
  retry?: () => Promise<unknown>;
}) {
  const api = useApi();
  const { Presentation } = harnessSlots(descriptor.kind);
  const saved = useQuery({
    queryKey: ["connection-facts", id],
    queryFn: () => api.connectionFacts(id ?? 0),
    enabled: id !== undefined,
    retry: false,
  });
  const reason = machineSetupAlert(machine) || descriptor.reason || "Connection setup is unavailable.";
  return (
    <Presentation kind={descriptor.kind} enabled={false}>
      {(status) => (
        <div className="flex flex-col gap-3">
          <Hint className="wrap-anywhere"><MachineText text={reason} machine={machine.label} /></Hint>
          <HarnessFacts facts={saved.data?.facts ?? (status?.connectionId === id ? status?.facts : undefined)}
            offline={machine.status === "offline"} />
          {id === undefined ? null : <ConnectionInventory id={id} />}
          {retry === undefined ? null : <CheckConnection run={retry} />}
        </div>
      )}
    </Presentation>
  );
}

function ConnectionInventory({ id }: { id: number }) {
  const api = useApi();
  const inventory = useQuery({
    queryKey: [...keys.workspaces, id, "status"],
    queryFn: () => api.workspaces(id, false),
    refetchInterval: (q) => {
      const state = q.state.data?.inventory?.state;
      return state === "pending" || state === "refreshing" ? POLL.live : POLL.slow;
    },
    retry: false,
  });
  const qc = useQueryClient();
  const refresh = useMutation({
    mutationFn: () => api.workspaces(id),
    onSuccess: async (data) => {
      qc.setQueryData([...keys.workspaces, id, "status"], data);
      await Promise.all([
        // Other readers of this inventory (the task form's Workspace field).
        qc.invalidateQueries({ queryKey: [...keys.workspaces, id] }),
        qc.invalidateQueries({ queryKey: [...keys.projects, "destinations"] }),
        qc.invalidateQueries({ queryKey: ["capabilities", id] }),
      ]);
    },
  });
  if (inventory.data !== undefined && inventory.data.inventory === undefined) return null;
  return (
    <Panel title="Workspace inventory" actions={
      <IconButton small variant="secondary" icon={IconRefresh} label="Refresh workspaces" busy={refresh.isPending}
        disabled={!inventoryRefreshable(inventory.data?.inventory?.state)} onClick={() => refresh.mutate()} />
    }>
      <QueryState isPending={inventory.isPending} error={inventory.error} hasData={inventory.data !== undefined}>
        {inventory.data === undefined ? null : <WorkspaceInventoryStatus data={inventory.data} refreshing={refresh.isPending} />}
        <ErrorText error={refresh.error} />
        {inventory.data === undefined || inventory.data.workspaces.length === 0 ? null : (
          <details className="mt-2">
            <summary className="cursor-pointer text-small font-medium">Browse workspaces</summary>
            <ul className="mt-2 divide-y divide-line border-y border-line">
              {inventory.data.workspaces.map((row) => (
                <li key={row.workspaceId ?? JSON.stringify([row.externalId, row.workspace])} className="flex min-w-0 flex-col gap-0.5 py-2">
                  <span className="wrap-anywhere text-small font-medium">{row.title || row.externalId}</span>
                  {row.workspace === "" || row.workspace === row.title ? null : <Meta className="wrap-anywhere">{row.workspace}</Meta>}
                </li>
              ))}
            </ul>
          </details>
        )}
      </QueryState>
    </Panel>
  );
}

/** "devbox · 400 tasks · 27 bindings": the instance and what stays on a disconnected connection. */
function disconnectedDetail(row: ConnectionRowModel, c: Parameters<typeof usageText>[0] | undefined): string {
  const usage = c === undefined ? null : usageText(c);
  return [row.label === "" ? null : row.label, usage].filter((p) => p !== null).join(" · ");
}

/** A disconnected connection can be reconnected or removed. */
function DisconnectedRow({ machine, row, isDefault, onManage }: { machine: Machine; row: ConnectionRowModel; isDefault: boolean; onManage: () => void }) {
  const harnesses = useHarnesses();
  const c = harnesses.connection(row.id);
  return (
    <ConnectionRow
      kind={row.harness}
      name={harnesses.kindName(row.harness)}
      machine={machine}
      detail={disconnectedDetail(row, c)}
      chip={{ tone: "idle", label: "disconnected" }}
      onManage={onManage}
      manageLabel="Reconnect"
      isDefault={isDefault}
    />
  );
}

function RemoveDisconnected({ id, onRemoved }: { id: number; onRemoved: () => void }) {
  const connection = useHarnesses().connection(id);
  return (
    <div className="border-t border-line pt-3.5">
      <RemoveConnection connection={connection && isDisconnected(connection) ? connection : undefined} onRemoved={onRemoved} />
    </div>
  );
}

function useRemoveAction(connection: HarnessConnection | undefined, onRemoved?: () => void): ConnectionConfirmation | null {
  const forget = useForgetConnection();
  if (connection === undefined) return null;
  return {
    label: "Remove connection",
    prompt: removeConnectionPrompt(connection),
    busy: forget.isPending,
    error: forget.error,
    run: (done) => forget.mutate(connection.id, { onSuccess: () => { done(); onRemoved?.(); } }),
    reset: forget.reset,
  };
}

function RemoveConnection({ connection, machine, onRemoved, children }: {
  connection: HarnessConnection | undefined;
  machine?: string;
  onRemoved?: () => void;
  children?: ReactNode;
}) {
  const action = useRemoveAction(connection, onRemoved);
  if (connection === undefined || action === null) return null;
  const label = `Remove connection ${connection.label || `#${connection.id}`}${machine ? ` on ${machine}` : ""}`;
  return <ConfirmConnectionAction action={action} accessibleLabel={label}>{children}</ConfirmConnectionAction>;
}

/** Replaced connections whose history stays. Removing one is the owner's (Teams v1): a grantee's are not theirs to tidy. */
export function usePreviousConnections(): HarnessConnection[] {
  return useHarnesses().list.filter((connection) => !connection.active && connection.forgottenAt === null && ownsConnection(connection));
}

export function PreviousConnections({ machines }: { machines: readonly Machine[] }) {
  const harnesses = useHarnesses();
  const previous = usePreviousConnections();
  const targetId = useTargetConnection();
  return (
    <RowList label="Previous connections" className="overflow-clip rounded-panel border border-line bg-surface">
      {previous.map((connection) => {
        const host = machines.find((m) => m.id === connection.machineId);
        const machine = host?.label || `Machine #${connection.machineId}`;
        return (
          <Row key={connection.id} id={`connection-${connection.id}`} className={cx(connection.id === targetId && targetedRowClass)}
            ref={connection.id === targetId ? (row) => row?.scrollIntoView({ block: "center" }) : undefined}>
            <RemoveConnection connection={connection} machine={machine}>
              <div className="min-w-0 flex-[1_1_14rem]">
                <p className="text-ui font-medium wrap-anywhere"><HarnessLabel kind={connection.harness} /> · {distinctLabel(connection.label, harnesses.kindName(connection.harness), machine) ?? `#${connection.id}`}</p>
                <Hint className="wrap-anywhere"><MachineName name={machine} look={host} /> · {usageText(connection)}</Hint>
              </div>
            </RemoveConnection>
          </Row>
        );
      })}
    </RowList>
  );
}

/** A connection on a machine whose setup cannot run now: as Stage last recorded it, no actions. */
function RecordedRow({ machine, row, isDefault, descriptor, onManage }: { machine: Machine; row: ConnectionRowModel; isDefault: boolean; descriptor: HarnessDescriptor | undefined; onManage: (() => void) | undefined }) {
  const { kindName } = useHarnesses();
  const alert = machineSetupAlert(machine);
  // A machine that cannot answer carries the state on its header; offline, the row only says it waits for the machine.
  const offline = machine.status === "offline";
  return (
    <ConnectionRow
      kind={row.harness}
      name={kindName(row.harness)}
      machine={machine}
      detail={offline ? <MachineText text={`waiting for ${machine.label}`} machine={machine.label} /> : alert ? <MachineText text={alert} machine={machine.label} /> : descriptor?.reason || row.label || `Connection #${row.id}`}
      chip={machineLive(machine) ? { tone: "idle", label: "Unavailable" } : null}
      {...(onManage === undefined ? {} : { onManage })}
      isDefault={isDefault}
    />
  );
}

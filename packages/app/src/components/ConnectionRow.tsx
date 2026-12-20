// One Settings > Connections row (name and where, state, Manage and a confirmed Disconnect; on phone the whole
// row opens Manage) and the harness scope of a machine. A harness's own row (src/harnesses/) fills it in.
import { createContext, useContext, useEffect, useId, useMemo, useRef, useState, type ReactNode } from "react";
import { HarnessScopeProvider, LOCAL_SCOPE, type HarnessScope } from "../api/harnessScope.tsx";
import type { Harness, Machine } from "../api/types.ts";
import { confirmParts } from "../lib/confirm.ts";
import { machineScopeId } from "../lib/machines.ts";
import type { ConnectionConfirmation } from "./HarnessPresentation.tsx";
import { HarnessMark } from "./HarnessMark.tsx";
import { IconStep } from "./icons.tsx";
import { Button, Chip, ConfirmDialog, Row, RowButton, SkeletonLine, StateText, cx, type ChipTone } from "./ui.tsx";
import { CHECKING_STATE } from "../lib/connections.ts";

/** The harness scope of a machine: the local routes for the main machine, its worker's for a remote one. */
export function MachineScope({ machine, children }: { machine: Pick<Machine, "id" | "kind" | "label">; children: ReactNode }) {
  const { id, kind, label } = machine;
  const scope = useMemo<HarnessScope>(() => {
    const machineId = machineScopeId({ id, kind });
    return machineId === null ? LOCAL_SCOPE : { machineId, label };
  }, [id, kind, label]);
  return <HarnessScopeProvider scope={scope}>{children}</HarnessScopeProvider>;
}

/**
 * The connection a row shows and whether a link targets it (Settings › Connections ?connection=id). Teams v1 adds the
 * viewer's access: its neutral owner line, Share for the owner, and whether owner actions (Disconnect) apply.
 */
export const ConnectionRowTarget = createContext<{
  id: number;
  targeted: boolean;
  access?: string | null;
  onShare?: (() => void) | undefined;
  owner?: boolean;
} | null>(null);

/** Outlines the targeted row (ink, so it reads on any state) until the page is used. */
export const targetedRowClass = "shadow-[inset_0_0_0_2px_var(--fg)]";

/** One connection: name (and the default chip) and where, state, Manage and Disconnect (laptop) or a whole-row button (phone). */
export function ConnectionRow({
  kind,
  name,
  machine,
  detail,
  chip,
  onManage,
  manageLabel = "Manage",
  disconnect: disconnectAction,
  isDefault,
  overflow,
}: {
  /** Its harness, for the mark before the name. */
  kind: Harness;
  name: string;
  machine: Machine;
  detail: ReactNode;
  /** Its state, drawn as plain text; null: no state of its own (its machine's header chip carries it, as while the machine is offline). */
  chip: { tone: ChipTone; label: string } | null;
  onManage?: () => void;
  /** The primary button's label: Manage, or Reconnect on a disconnected row. */
  manageLabel?: string;
  /** null: the harness cannot disconnect from here. */
  disconnect: ConnectionConfirmation | null;
  /** New tasks start on this connection (Preferences.defaultConnectionId). */
  isDefault: boolean;
  overflow?: ReactNode;
}) {
  const [confirm, setConfirm] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const row = useRef<HTMLLIElement>(null);
  const statusDescription = useId();
  const target = useContext(ConnectionRowTarget);
  // Disconnect is the owner's (Teams v1); a machine grantee configures but never disconnects.
  const disconnect = target?.owner === false ? null : disconnectAction;
  const action = disconnect?.label ?? "Disconnect";
  const prompt = confirmParts(disconnect?.prompt ?? "", `${action}?`);
  const onShare = target?.onShare;
  const accessLine = target?.access ?? null;
  const targeted = target?.targeted === true;
  useEffect(() => {
    if (targeted) row.current?.scrollIntoView({ block: "center" });
  }, [targeted]);
  // A row in trouble (needs login, unreachable, ...) leads with Fix: its setup is where it is repaired.
  const fix = manageLabel === "Manage" && (chip?.tone === "need" || chip?.tone === "bad");
  const primaryLabel = fix ? "Fix" : manageLabel;
  const state = chip === null ? null : chip.label === CHECKING_STATE ? <SkeletonLine label={chip.label} className="h-5 w-20" /> : (
    <StateText tone={chip.tone} className="shrink-0 justify-self-start">
      {chip.label}
    </StateText>
  );
  const nameLine = (
    <span className="flex min-w-0 items-center gap-x-2">
      <HarnessMark kind={kind} size={14} label={false} />
      <span className="min-w-0 text-body font-medium text-fg wrap-anywhere">{name}</span>
      {isDefault ? <Chip className="shrink-0" title="New tasks start on this connection">default</Chip> : null}
    </span>
  );
  const title = accessLine === null ? nameLine : (
    <span className="flex min-w-0 flex-col gap-0.5">
      {nameLine}
      <span className="min-w-0 font-mono text-meta wrap-anywhere text-muted">{accessLine}</span>
    </span>
  );
  const shareName = `Share ${name} on ${machine.label}`;
  const reason = detail ? <span className="min-w-0 font-mono text-meta wrap-anywhere text-muted">{detail}</span> : null;
  const manageName = `${primaryLabel} ${name} on ${machine.label}`;
  return (
    <Row bare ref={row} id={target === null ? undefined : `connection-${target.id}`} className={cx(targeted && targetedRowClass)}>
      <div className="flex items-start gap-1 pr-3 md:items-center md:gap-0">
        <div className="flex min-w-0 flex-1 items-start gap-1 md:hidden">
          {onManage === undefined ? (
            <div className="flex min-h-11 min-w-0 flex-1 flex-col gap-1 px-3 py-2">
              <span className="flex flex-wrap items-center justify-between gap-2">{title}{state}</span>
              {reason}
            </div>
          ) : (
            <RowButton className="min-w-0 flex-1 items-start gap-2" onClick={onManage} data-focus-return={`connection:${machine.id}:${name}`} aria-label={manageName} aria-describedby={[state === null ? null : `${statusDescription}-state`, detail ? `${statusDescription}-reason` : null].filter((id) => id !== null).join(" ") || undefined}>
              <span className="flex min-w-0 flex-1 flex-col gap-1 text-left">
                <span className="flex flex-wrap items-center justify-between gap-2">{title}{state === null ? null : <span id={`${statusDescription}-state`}>{state}</span>}</span>
                {reason === null ? null : <span id={`${statusDescription}-reason`}>{reason}</span>}
              </span>
              <span className="mt-0.5 text-muted"><IconStep /></span>
            </RowButton>
          )}
          {onShare === undefined ? null : <Button small variant="ghost" className="mt-1 h-11 shrink-0" onClick={onShare} data-focus-return={`share:${machine.id}:${name}`} aria-label={shareName}>Share</Button>}
        </div>
        <div className="grid min-h-control min-w-0 flex-1 grid-cols-[minmax(8rem,12rem)_8rem_minmax(0,1fr)_auto] items-center gap-x-3 py-1.5 pl-3 max-md:hidden">
          {title}
          {state ?? <span />}
          {reason ?? <span />}
          <div className="flex items-center gap-1.5">
            {onShare === undefined ? null : <Button small variant="ghost" onClick={onShare} data-focus-return={`share:${machine.id}:${name}`} aria-label={shareName}>Share</Button>}
            {onManage === undefined ? null : <Button small variant={fix ? "primary" : "secondary"} onClick={onManage} data-focus-return={`connection:${machine.id}:${name}`} aria-label={manageName}>{primaryLabel}</Button>}
            {disconnect === null ? null : (
              <Button ref={trigger} small variant="danger" aria-expanded={confirm} aria-label={`${action} ${name} on ${machine.label}`}
                onClick={() => {
                  if (disconnect.busy) return;
                  disconnect.reset();
                  setConfirm(true);
                }}>
                {action}
              </Button>
            )}
          </div>
        </div>
        {overflow === undefined ? null : <div className="shrink-0 max-md:pt-1 md:pl-1.5">{overflow}</div>}
      </div>
      {confirm && disconnect !== null ? (
        <ConfirmDialog title={prompt.title} confirmLabel={action} busy={disconnect.busy} error={disconnect.error} onConfirm={() => {
          if (!disconnect.busy) disconnect.run(() => setConfirm(false));
        }} onCancel={() => {
          setConfirm(false);
          trigger.current?.focus();
        }}>
          <p>{prompt.body}</p>
        </ConfirmDialog>
      ) : null}
    </Row>
  );
}

// Settings > Connections: one panel per machine, folded to a row (presence, what is in it or what needs a look) that
// opens to its harness connections, ending in Add connection (components/ConnectionRows.tsx), then its Machine settings
// row (components/MachineSettings.tsx). Add machine opens a drawer that creates a one-time pairing link and waits for the
// worker to join. Logic: lib/machines.ts, lib/machineFold.ts, lib/connectionRows.ts. API: docs/api.md "Machines".
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useState, type FormEvent, type ReactNode } from "react";
import { useSearchParams } from "react-router";
import { ApiError } from "../api/client.ts";
import { keys, useHarnesses, useLoadHistory, useMachines, useRemovedMachines, useUpdateMachine } from "../api/queries.ts";
import type { Harness, Machine, MachinePairing, PairingStatus } from "../api/types.ts";
import { connectedRows, machineRole } from "../lib/connectionRows.ts";
import { dateTime } from "../lib/format.ts";
import { machineContents, machineProblem, machineUpdating } from "../lib/machineFold.ts";
import { useNow } from "../lib/now.ts";
import { countdown, machinePresence, machineStatusLabel, pairingEndedText, pairingTeamHint, machineSetupAlert, offlineGuide, osLabel, pairingPhase, pairingSteps, removedMachineOption, rowUpdateAction, shortRef, type OfflineGuide } from "../lib/machines.ts";
import { parsePinned, togglePin } from "../lib/scope.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { connectionOnly, machineAccessLine, ownsMachine, sharesMachine } from "../lib/sharing.ts";
import { useActiveTeam } from "./access/SessionContext.ts";
import { ConnectionRowList, GrantedConnectionRows, MachineScope, ManageDrawer, useMachineConnections, useTargetConnection, type ManageTarget } from "./ConnectionRows.tsx";
import { HarnessMarks } from "./HarnessMark.tsx";
import { useConnectionAvailability } from "./LaunchGate.tsx";
import { ShareDrawer, type ShareTarget } from "./Sharing.tsx";
import { useTargetMachine } from "./MachineLoad.tsx";
import { MachineRuns } from "./MachineRuns.tsx";
import { MachineSettingsDrawer, MachineSettingsRow, RemoveMachineDialog } from "./MachineSettings.tsx";
import { MachineIcon, MachineName } from "./MachineLabel.tsx";
import { LoadStrip } from "./LoadHistory.tsx";
import { MachineText } from "./MachineText.tsx";
import { Step, Steps } from "./Steps.tsx";
import { Alert, Button, Chip, Combobox, CopyButton, Detail, Details, DisclosureButton, Drawer, EmptyState, ErrorText, Field, Hint, Input, Marker, Meta, Muted, QueryState, Segmented, SubHeading, CommandBox, cx } from "./ui.tsx";

const OPEN_KEY = "stage-open-machines";

export interface MachineFold {
  /** False with one machine: it is always open. */
  foldable: boolean;
  allOpen: boolean;
  isOpen: (id: number) => boolean;
  toggle: (id: number) => void;
  toggleAll: () => void;
}

/** Which machines are open, remembered on this device; all start folded. A link to a connection opens its machine. */
export function useMachineFold(): MachineFold {
  const { storage } = usePlatform();
  const { machines } = useMachines();
  const [open, setOpen] = useState<readonly number[]>(() => parsePinned(storage.get(OPEN_KEY)));
  const connection = useTargetConnection();
  const target = connection === null ? null : (machines.find((m) => m.connections.some((c) => c.id === connection))?.id ?? null);
  const [seen, setSeen] = useState<number | null>(null);
  if (target !== seen) {
    setSeen(target);
    if (target !== null && !open.includes(target)) setOpen([...open, target]);
  }
  const save = (next: readonly number[]) => {
    setOpen(next);
    storage.set(OPEN_KEY, next.length === 0 ? null : JSON.stringify(next));
  };
  const foldable = machines.length > 1;
  const allOpen = machines.every((m) => open.includes(m.id));
  return {
    foldable,
    allOpen,
    isOpen: (id) => !foldable || open.includes(id),
    toggle: (id) => save(togglePin(open, id)),
    toggleAll: () => save(allOpen ? [] : machines.map((m) => m.id)),
  };
}

/** Every machine as its own panel, the main machine first; place inside a 14px-gap column. */
export function MachinePanels({ fold }: { fold: MachineFold }) {
  const machines = useMachines();
  const team = useActiveTeam()?.team.name ?? null;
  return (
    <>
      <QueryState isPending={machines.isPending} error={machines.error} hasData={machines.data !== undefined}>
        {machines.machines.length === 0 ? (
          // Teams v1 only: a personal or pre-Teams server always lists its own machine.
          <EmptyState className="rounded-panel border border-line bg-surface px-3 py-3">
            No machines you can use{team === null ? "" : ` in ${team}`}. Add one, or ask a teammate to share theirs.
          </EmptyState>
        ) : (
          <ul aria-label="Machines" className="flex flex-col gap-2 max-md:gap-0">
            {machines.machines.map((m) => (
              <li key={m.id} className="min-w-0 max-md:not-first:-mt-px">
                <MachineScope machine={m}>
                  {connectionOnly(m) ? <GrantedMachinePanel machine={m} fold={fold} /> : <MachinePanel machine={m} machines={machines.machines} fold={fold} />}
                </MachineScope>
              </li>
            ))}
          </ul>
        )}
      </QueryState>
      <Hint>Stage Worker connects out to the main machine. Harness credentials stay on each machine.</Hint>
    </>
  );
}

/**
 * One machine: its row (presence, what is in it, or what needs a look), which opens to `children`. White rows are its
 * connections; Bench Gray ones are the machine itself.
 */
function MachineFrame({ machine: m, fold, chip, meta, contents, load = null, action = null, error = null, children }: {
  machine: Machine;
  fold: MachineFold;
  chip: ReactNode;
  /** Role and system, laptop only. */
  meta: ReactNode;
  contents: ReactNode;
  /** Its day of load: before the contents, a line of its own on phone. */
  load?: ReactNode;
  /** A button beside the row, outside its fold. */
  action?: ReactNode;
  /** Why the action failed, under the row. */
  error?: unknown;
  children: ReactNode;
}) {
  const bodyId = useId();
  const open = fold.isOpen(m.id);
  const access = machineAccessLine(m);
  const head = (
    <span className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 md:flex md:flex-wrap">
      <MachineName name={m.label} look={m} className="min-w-0 text-body font-semibold text-fg" />
      {chip}
      <span className="contents max-md:hidden">{meta}</span>
      <span className="flex min-w-0 items-center gap-x-4 gap-y-2 max-md:col-span-2 max-md:flex-col-reverse max-md:items-stretch md:ml-auto">
        {load}
        <span className="flex min-w-0 items-center gap-1.5 font-mono text-meta text-muted tabular">{contents}</span>
      </span>
      {access === null ? null : <span className="min-w-0 font-mono text-meta font-normal wrap-anywhere text-muted max-md:col-span-2 md:basis-full">{access}</span>}
    </span>
  );
  return (
    <section aria-label={m.label} className="page-panel min-w-0 overflow-clip rounded-panel border border-line bg-surface">
      <div className={cx("flex items-center", fold.foldable && "transition-colors duration-150 hover:bg-row-hover", open && "border-b border-line bg-panel")}>
        <h2 className="min-w-0 flex-1">
          {fold.foldable ? (
            <DisclosureButton open={open} aria-controls={bodyId} onClick={() => fold.toggle(m.id)}
              className="w-full px-3 py-2 text-left focus-visible:-outline-offset-2 max-md:items-start max-md:py-2.5 max-md:[&>span:first-child]:mt-1.5">
              {head}
            </DisclosureButton>
          ) : <span className="flex px-3 py-2">{head}</span>}
        </h2>
        {action === null ? null : <span className="shrink-0 pr-3">{action}</span>}
      </div>
      {error === null ? null : <div className={cx("px-3 pb-2", open && "border-b border-line pt-2")}><ErrorText error={error} /></div>}
      {/* In line with the name, past the chevron. */}
      {open ? <div id={bodyId} className={cx(fold.foldable && "[--machine-inset:1.125rem]")}>{children}</div> : null}
    </section>
  );
}

function MachineStrip({ machine: m }: { machine: Machine }) {
  // Older servers and workers keep none.
  const history = useLoadHistory(m.id, "strip", m.load !== undefined && m.load.unknownReason !== "unsupported");
  return history.data === undefined ? null : <LoadStrip slots={history.data} className="md:w-40" />;
}

const insetClass = "pl-(--machine-inset,0px)";

/** The harness marks and count of what a machine holds. */
function Contents({ kinds, text }: { kinds: readonly Harness[]; text: string }) {
  return <><HarnessMarks kinds={kinds} />{text}</>;
}

/**
 * A machine reached only through connection grants (Teams v1): its name, reachability and the permitted connections.
 * No inventory, version, setup, Add connection, owner actions or sharing, and no harness setup reads.
 */
function GrantedMachinePanel({ machine: m, fold }: { machine: Machine; fold: MachineFold }) {
  return (
    <MachineFrame machine={m} fold={fold}
      chip={<Chip tone={m.online ? "ok" : "idle"} dot className="shrink-0">{m.online ? "online" : machineStatusLabel(m.status)}</Chip>}
      meta={<Meta>{machineRole(m)}</Meta>}
      contents={<Contents kinds={m.connections.map((c) => c.harness)} text={machineContents(m.connections.length, {})} />}>
      <div className={insetClass}><GrantedConnectionRows machine={m} /></div>
    </MachineFrame>
  );
}

function MachinePanel({ machine: m, machines, fold }: { machine: Machine; machines: readonly Machine[]; fold: MachineFold }) {
  const harnesses = useHarnesses();
  const { broken, availability } = useConnectionAvailability();
  const connections = useMachineConnections(m, machines);
  const [manage, setManage] = useState<ManageTarget | null>(null);
  const [sharing, setSharing] = useState<ShareTarget | null>(null);
  const [settings, setSettings] = useState(false);
  const [removing, setRemoving] = useState(false);
  const targeted = useTargetMachine() === m.id;
  const [, setParams] = useSearchParams();
  // Teams v1: owner actions are the owner's; a machine grantee sets up and adds connections only.
  const owner = ownsMachine(m);
  const share = sharesMachine(m);
  const alert = m.status === "negotiating" || m.status === "needs_update" ? machineSetupAlert(m) : null;
  // A minute is the finest step the time offline or updating shows.
  const now = useNow(60_000, m.status === "offline" || m.update?.last?.state === "running");
  const presence = machinePresence(m, now);
  // Bringing the worker back happens on its owner's computer.
  const offline = owner ? offlineGuide(m, now) : null;
  const connected = connectedRows(connections.rows);
  const problem = machineProblem(m, m.connections.filter((c) => broken.includes(c.id)).map((c) => {
    const state = availability(harnesses.connection(c.id));
    return { name: harnesses.kindName(c.harness), state: state.kind === "broken" ? state.label : "unavailable" };
  }));
  const update = useUpdateMachine();
  const updating = machineUpdating(m, now);
  const updateAction = owner ? rowUpdateAction(m) : null;
  const target = m.update?.target ?? null;
  const closeSettings = () => {
    setSettings(false);
    if (targeted) setParams((params) => {
      params.delete("machine");
      return params;
    }, { replace: true });
  };
  return (
    <>
      <MachineFrame machine={m} fold={fold}
        chip={(
          <Chip tone={presence.tone} dot className="shrink-0" {...(m.lastSeenAt === null || presence.kind === "online" ? {} : { title: `Last seen ${dateTime(m.lastSeenAt)}` })}>
            {presence.chip}
          </Chip>
        )}
        meta={<Meta>{machineRole(m)} · {osLabel(m.os, m.distro)}</Meta>}
        action={updateAction === null ? null : updateAction === "fix" ? (
          <Button small className="hit-y" onClick={() => setSettings(true)} aria-label={`Fix updates on ${m.label}`}>Fix</Button>
        ) : (
          <Button small className="hit-y" busy={update.isPending} onClick={() => update.mutate({ id: m.id })}
            title={target === null ? undefined : `Update to ${shortRef(target)}. Running sessions keep going.`}
            aria-label={`${updateAction === "retry" ? "Retry the update of" : "Update"} ${m.label}`}>
            {updateAction === "retry" ? "Retry" : "Update"}
          </Button>
        )}
        error={update.error}
        load={<MachineStrip machine={m} />}
        contents={updating !== null ? <><Marker tone="run" />{updating}</> : problem === null ? <Contents kinds={connected.map((r) => r.harness)} text={machineContents(connected.length, m)} /> : (
          <>
            <Marker tone={problem.tone} />
            <span className={cx("min-w-0 wrap-anywhere", problem.tone === "bad" ? "text-bad" : "text-need-fg")}>{problem.text}</span>
          </>
        )}>
        {alert === null && offline === null ? null : (
          <div className={cx("border-b border-line bg-panel", insetClass)}>
            <div className="flex flex-col gap-2 px-3 py-2">
              {alert === null ? null : <Hint className="wrap-anywhere"><MachineText text={alert} machine={m.label} /></Hint>}
              {offline === null ? null : <OfflineGuideView key={`${m.id}:${offline.kind}`} guide={offline} machine={m.label} onRemove={() => setRemoving(true)} />}
            </div>
          </div>
        )}
        <div className={insetClass}>
          <ConnectionRowList machine={m} connections={connections} onManage={setManage}
            onShare={share ? (c) => setSharing({ kind: "connection", id: c.id, name: c.name }) : undefined} />
          {/* Teams v1 owner in person (the one who can share): stop runs here without reading them (#900, #908). */}
          <MachineRuns machineId={m.id} enabled={share} />
        </div>
        <MachineSettingsRow machine={m} onOpen={() => setSettings(true)} />
      </MachineFrame>
      {removing ? <RemoveMachineDialog machine={m} onClose={() => setRemoving(false)} /> : null}
      {manage === null ? null : <ManageDrawer machine={m} target={manage} onClose={() => setManage(null)} />}
      {sharing === null ? null : <ShareDrawer machine={m} target={sharing} onClose={() => setSharing(null)} onOpenMachine={() => setSharing({ kind: "machine" })} />}
      {settings || targeted ? (
        <MachineSettingsDrawer machine={m} machines={machines} container={connections.container} runLimit={connected.length > 0} onClose={closeSettings}
          onShare={share ? () => { closeSettings(); setSharing({ kind: "machine" }); } : undefined} />
      ) : null}
    </>
  );
}

/**
 * How to bring an offline worker back. Away (likely just off): a calm line, the start command and checks folded under
 * "Not coming back?". Stale or never connected: the start command in view, checks under "Still offline?", and for a
 * stale one Remove as the other way out.
 */
function OfflineGuideView({ guide, machine, onRemove }: { guide: OfflineGuide; machine: string; onRemove: (() => void) | null }) {
  const [open, setOpen] = useState(guide.open);
  const moreId = useId();
  const start = (
    <>
      <CommandBox command={guide.start} />
      {guide.caveat === null ? null : <Hint><MachineText text={guide.caveat} machine={machine} /></Hint>}
    </>
  );
  return (
    <section className="flex flex-col gap-2" aria-label={`Bring ${machine} online`}>
      <p className={guide.kind === "away" ? "text-small text-muted" : "text-small text-fg"}><MachineText text={guide.lead} machine={machine} /></p>
      {guide.folded ? null : start}
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
        <DisclosureButton open={open} aria-controls={moreId} onClick={() => setOpen((v) => !v)} className="min-h-control self-start text-small text-muted hover:text-fg">
          {guide.toggle}
        </DisclosureButton>
        {guide.offerRemove && onRemove !== null ? (
          <span className="flex items-center gap-1 text-small text-muted">
            No longer used?
            <Button small variant="ghost" onClick={onRemove} aria-label={`Remove ${machine}`}>Remove it</Button>
          </span>
        ) : null}
      </div>
      {open ? (
        <div id={moreId} className="flex flex-col gap-2">
          {guide.folded ? (
            <>
              <p className="text-small text-fg"><MachineText text={guide.startLead} machine={machine} /></p>
              {start}
            </>
          ) : null}
          <Details>
            {guide.more.map((c) => (
              <Detail key={c.label} label={c.label}>
                <span className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
                  <span className="min-w-0 wrap-anywhere text-fg">{c.command}</span>
                  <CopyButton text={c.command} label="Copy" accessibleLabel={`Copy ${c.command}`} variant="ghost" />
                </span>
              </Detail>
            ))}
          </Details>
          <Hint><MachineText text={guide.reach} machine={machine} /></Hint>
        </div>
      ) : null}
    </section>
  );
}

const PAIRING_POLL_MS = 1500;

/** Add machine: name (optional), then the one-time link and command, a live countdown and the worker's join. */
export function AddMachineDrawer({ onClose }: { onClose: () => void }) {
  const api = useApi();
  const [pairing, setPairing] = useState<MachinePairing | null>(null);
  // The name of the removed machine the code re-pairs (null: a new machine).
  const [repairing, setRepairing] = useState<string | null>(null);
  const [now, setNow] = useState(Date.now);
  const status = useQuery({
    queryKey: [...keys.pairing, pairing?.id ?? 0],
    enabled: pairing !== null,
    queryFn: () => (pairing === null ? Promise.reject(new Error("no pairing")) : api.pairingStatus(pairing.id)),
    refetchInterval: (q) => (q.state.data === undefined || q.state.data.state === "waiting" ? PAIRING_POLL_MS : false),
    retry: false,
  });
  // A revoked or pruned code (404) can no longer join: shown as expired.
  const gone = status.error instanceof ApiError && status.error.status === 404;
  const phase = pairing === null ? null : gone ? "expired" : pairingPhase(status.data, pairing.expiresAt, now);
  const waiting = phase === "waiting";

  useEffect(() => {
    if (!waiting) return;
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [waiting]);

  // Closing while the code still works revokes it (best effort: it expires on its own within 10 minutes).
  const close = () => {
    if (waiting && pairing !== null) api.revokePairing(pairing.id).catch(() => undefined);
    onClose();
  };

  const formId = useId();
  return (
    <Drawer
      title="Add machine"
      onClose={close}
      footer={
        pairing === null ? (
          <>
            <Button variant="primary" type="submit" form={formId}>
              Create pairing link
            </Button>
            <Button variant="ghost" onClick={close}>
              Cancel
            </Button>
          </>
        ) : phase === "joined" ? (
          <Button variant="primary" onClick={close}>
            Done
          </Button>
        ) : phase === "expired" ? (
          <>
            <Button variant="primary" onClick={() => setPairing(null)}>
              Create new link
            </Button>
            <Button variant="ghost" onClick={close}>
              Close
            </Button>
          </>
        ) : (
          <Button variant="ghost" onClick={close}>
            Cancel
          </Button>
        )
      }
    >
      {pairing === null || phase === null ? (
        <PairingForm
          id={formId}
          onCreated={(p, repaired) => {
            setNow(Date.now());
            setRepairing(repaired);
            setPairing(p);
          }}
        />
      ) : (
        <PairingView pairing={pairing} repair={repairing} status={status.data} phase={phase} now={now} gone={gone} />
      )}
    </Drawer>
  );
}

type PairingKind = "new" | "repair";

const PAIRING_KINDS: readonly { value: PairingKind; label: string; short: string }[] = [
  { value: "new", label: "New machine", short: "New" },
  { value: "repair", label: "Re-pair a removed machine", short: "Re-pair" },
];

function PairingForm({ id, onCreated }: { id: string; onCreated: (p: MachinePairing, repaired: string | null) => void }) {
  const api = useApi();
  const removed = useRemovedMachines();
  const [kind, setKind] = useState<PairingKind>("new");
  const [picked, setPicked] = useState("");
  const [label, setLabel] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const canRepair = removed.machines.length > 0;
  const repair = canRepair && kind === "repair";
  // The removed machine to re-pair: the one picked, else the most recently removed.
  const target = removed.machines.find((m) => String(m.id) === picked) ?? removed.machines[0];
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    const repaired = repair ? target : undefined;
    setBusy(true);
    setError(null);
    api
      .createPairing(label.trim(), repaired?.id)
      .then((p) => onCreated(p, repaired === undefined ? null : label.trim() || repaired.label), (err: unknown) => setError(err))
      .finally(() => setBusy(false));
  };
  const team = useActiveTeam()?.team.name ?? null;
  const needsPublicURL = error instanceof ApiError && error.code === "public_url_required";
  const stillJoined = error instanceof ApiError && error.code === "machine_active";
  return (
    <form id={id} onSubmit={submit} aria-busy={busy} className="flex flex-col gap-4">
      {canRepair ? (
        <div className="md:self-start">
          <Segmented<PairingKind>
            fill
            label="Machine to pair"
            value={kind}
            options={PAIRING_KINDS}
            onChange={(next) => {
              setKind(next);
              setError(null);
            }}
          />
        </div>
      ) : null}
      {repair ? (
        <>
          <p className="text-small text-fg">
            It comes back with its id, tasks and connections. Reconnect its harnesses after it joins. Run the link with{" "}
            <code className="font-mono text-detail">stage worker join</code> on that machine.
          </p>
          <Field label="Machine">
            {(fieldId) => (
              <Combobox
                id={fieldId}
                searchable={false}
                value={target === undefined ? "" : String(target.id)}
                onChange={setPicked}
                options={removed.machines.map((m) => ({ ...removedMachineOption(m), icon: <MachineIcon /> }))}
                listLabel="Removed machines"
              />
            )}
          </Field>
        </>
      ) : (
        <p className="text-small text-fg">
          A worker runs its harnesses for the main machine. Stage creates a one-time link; run it with{" "}
          <code className="font-mono text-detail">stage worker join</code> on the machine to add. A machine that left and joins again from the
          same host gets its id and tasks back.
        </p>
      )}
      {team === null ? null : (
        <Hint>{pairingTeamHint(team)}</Hint>
      )}
      <Field label="Name" hint={repair ? "Optional. Empty = keeps its name." : "Optional. Empty = the name its worker suggests."}>
        {(fieldId) => (
          <Input
            id={fieldId}
            data-autofocus
            value={label}
            maxLength={100}
            placeholder={repair && target !== undefined ? target.label : "work laptop"}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => setLabel(e.target.value)}
          />
        )}
      </Field>
      {needsPublicURL ? (
        <Alert tone="plain">
          <p className="font-medium">Stage has no public address.</p>
          <p className="mt-1">
            Set <code className="font-mono text-detail">STAGE_PUBLIC_URL</code> to the address the new machine reaches Stage at, restart Stage, then
            add the machine again.
          </p>
        </Alert>
      ) : stillJoined ? (
        <Alert tone="plain">
          <p className="font-medium">{error.message}</p>
        </Alert>
      ) : (
        <ErrorText error={error} />
      )}
      {busy ? <Muted>Creating link…</Muted> : null}
    </form>
  );
}

/** Step 1: install a worker pinned to this server's build, or how to install one when it cannot be pinned. */
function InstallStep({ install, target }: { install: string | null; target: ReactNode }) {
  return (
    <section className="flex flex-col gap-2" aria-label="Install">
      <SubHeading title={<>1. Install Stage Worker on {target}</>} />
      {install === null ? (
        <Hint>Use a Stage Worker build compatible with this server. This server has no exact install command.</Hint>
      ) : (
        <CommandBox command={install} />
      )}
      <Hint>Skip if Stage Worker is already installed. Use an account without a Stage desktop or server installation.</Hint>
    </section>
  );
}

/** Step 3: start the worker service, which keeps it running and restarts it with the machine. */
function StartStep({ steps }: { steps: ReturnType<typeof pairingSteps> }) {
  return (
    <section className="flex flex-col gap-2" aria-label="Start the worker">
      <SubHeading title="3. Start the worker" />
      <CommandBox command={steps.start} />
      <Hint>
        Runs in the background and starts with the machine. On Linux, <code className="font-mono text-detail">{steps.linger}</code> keeps it running
        after you log out.
      </Hint>
    </section>
  );
}

const PHASE_ANNOUNCE: Record<PairingStatus["state"], string> = {
  waiting: "Waiting for the worker to join.",
  joined: "The machine joined.",
  expired: "The pairing link expired.",
};

function PairingView({
  pairing,
  repair,
  status,
  phase,
  now,
  gone,
}: {
  pairing: MachinePairing;
  /** The name of the removed machine the code re-pairs (null: it adds a new machine). */
  repair: string | null;
  status: PairingStatus | undefined;
  phase: PairingStatus["state"];
  now: number;
  /** The server no longer knows the code here: revoked, pruned, or issued in another team. */
  gone: boolean;
}) {
  const qc = useQueryClient();
  const team = useActiveTeam()?.team.name ?? null;
  const { machines } = useMachines();
  const joinedId = status?.machineId ?? null;
  useEffect(() => {
    if (phase === "joined") void qc.invalidateQueries({ queryKey: keys.machines });
  }, [phase, qc]);
  const joined = joinedId === null ? undefined : machines.find((m) => m.id === joinedId);
  const name = joined?.label ?? (pairing.label === "" ? `machine #${joinedId ?? ""}` : pairing.label);
  const steps = pairingSteps(pairing);
  // The machine the commands run on, as the steps name it.
  const named = repair ?? (pairing.label === "" ? null : pairing.label);
  const target = named === null ? "the new machine" : <MachineName name={named} look={joined} />;
  const [showLink, setShowLink] = useState(false);
  return (
    <div className="flex flex-col gap-4">
      <div className="overflow-clip rounded-control border border-line">
        <Steps label="Pairing">
          <Step
            label="link"
            status="ok"
            note={repair !== null ? `re-pairs ${repair} · one use` : pairing.label === "" ? "created · one use" : `created for ${pairing.label} · one use`}
            machine={named ?? undefined}
          />
          {team === null ? null : <Step label="team" status="idle" note={`joins ${team}`} />}
          <Step
            label="worker"
            status={phase === "waiting" ? "active" : phase === "joined" ? "ok" : "bad"}
            note={phase === "waiting" ? `waiting for ${pairing.cli} worker join` : phase === "joined" ? `joined as ${name}` : "not joined"}
            machine={name}
          />
          <Step
            label="expires"
            status={phase === "waiting" ? "idle" : phase === "joined" ? "ok" : "bad"}
            note={phase === "waiting" ? `in ${countdown(pairing.expiresAt, now)}` : phase === "joined" ? "used" : "expired"}
            tabular
          />
        </Steps>
      </div>
      <p className="sr-only" aria-live="polite">
        {phase === "joined" ? `${name} joined.` : PHASE_ANNOUNCE[phase]}
      </p>
      {phase === "waiting" ? (
        <>
          <InstallStep install={steps.install} target={target} />
          <section className="flex flex-col gap-2" aria-label="Join">
            <SubHeading title={<>2. Join from {target}</>} />
            <CommandBox command={pairing.command} />
            <DisclosureButton open={showLink} onClick={() => setShowLink((v) => !v)} className="min-h-control self-start text-small text-muted hover:text-fg">
              Or give it the link
            </DisclosureButton>
            {showLink ? <CommandBox command={pairing.link} /> : null}
          </section>
          <StartStep steps={steps} />
          <Muted>
            Shown once. The link {repair === null ? "adds one machine" : <>brings <MachineName name={repair} look={undefined} /> back</>} and works for 10 minutes. Closing this drawer revokes it.
          </Muted>
        </>
      ) : null}
      {phase === "joined" ? (
        <>
          <Muted>
            <MachineName name={name} look={joined} />
            {repair !== null
              ? " is back under Machines with its tasks. Once its worker connects, reconnect its harnesses there to bring back their connections."
              : " is listed under Machines. It shows online once its worker connects; then add its harness connections there."}
          </Muted>
          <StartStep steps={steps} />
        </>
      ) : null}
      {phase === "expired" ? (
        <Muted>{pairingEndedText(gone, team)}</Muted>
      ) : null}
    </div>
  );
}

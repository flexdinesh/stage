// Settings > Connections: one panel per machine. Its header bar is the machine (presence, role, build, connection
// count; inline rename, remove for a worker), its rows are its harness connections ending in Add connection
// (components/ConnectionRows.tsx), and a worker's footer is its update line (status against the main machine, policy,
// Update now). Add machine opens a drawer that creates a one-time pairing link and waits for the worker to join.
// Logic: lib/machines.ts, lib/connectionRows.ts. API: docs/api.md "Machines".
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useState, type FormEvent, type ReactNode } from "react";
import { ApiError } from "../api/client.ts";
import { keys, useHarnesses, useMachines, useRemoveMachine, useRemovedMachines, useRenameMachine, useSetMachineColor, useSetMachineIcon, useSetMachineUpdatePolicy, useUpdateMachine } from "../api/queries.ts";
import type { Machine, MachineIconName, MachinePairing, MachineUpdatePolicy, PairingStatus } from "../api/types.ts";
import { connectedRows, machineRole } from "../lib/connectionRows.ts";
import { dateTime } from "../lib/format.ts";
import { useNow } from "../lib/now.ts";
import { MACHINE_COLORS, MACHINE_ICONS, MACHINE_ICON_LABEL, UPDATE_POLICIES, countdown, machineIcon, machinePresence, machineStatusLabel, pairingEndedText, pairingTeamHint, machineSetupAlert, offlineGuide, osLabel, pairingPhase, pairingSteps, removePrompt, removedMachineOption, targetHint, updateView, type MachineLook, type OfflineGuide } from "../lib/machines.ts";
import { useApi } from "../platform/context.tsx";
import { connectionOnly, machineAccessLine, ownsMachine, sharesMachine } from "../lib/sharing.ts";
import { useActiveTeam } from "./access/SessionContext.ts";
import { ConnectionRowList, GrantedConnectionRows, MachineScope, ManageDrawer, useMachineConnections, type ManageTarget } from "./ConnectionRows.tsx";
import { ShareDrawer, type ShareTarget } from "./Sharing.tsx";
import { MachineRuns } from "./MachineRuns.tsx";
import { MachineIcon, MachineName } from "./MachineLabel.tsx";
import { MachineText } from "./MachineText.tsx";
import { Step, Steps } from "./Steps.tsx";
import { Alert, Button, Chip, Combobox, ConfirmInline, CopyButton, Detail, Details, DisclosureButton, Drawer, EmptyState, ErrorText, Field, Hint, Input, Marker, Meta, Muted, QueryState, Segmented, SubHeading, CommandBox, cx } from "./ui.tsx";

/** Every machine as its own panel, the main machine first; place inside a 14px-gap column. */
export function MachinePanels() {
  const machines = useMachines();
  const team = useActiveTeam()?.team.name ?? null;
  const cli = machines.machines.find((m) => m.kind === "local")?.cli || "stage";
  return (
    <>
      <QueryState isPending={machines.isPending} error={machines.error} hasData={machines.data !== undefined}>
        {machines.machines.length === 0 ? (
          // Teams v1 only: a personal or pre-Teams server always lists its own machine.
          <EmptyState className="border border-line bg-surface px-3 py-3">
            No machines you can use{team === null ? "" : ` in ${team}`}. Add one, or ask a teammate to share theirs.
          </EmptyState>
        ) : (
          <ul aria-label="Machines" className="flex flex-col gap-3.5">
            {machines.machines.map((m) => (
              <li key={m.id} className="min-w-0">
                <MachineScope machine={m}>
                  {connectionOnly(m) ? <GrantedMachinePanel machine={m} /> : <MachinePanel machine={m} machines={machines.machines} />}
                </MachineScope>
              </li>
            ))}
          </ul>
        )}
      </QueryState>
      <Hint>
        Workers run <code className="font-mono text-fg">{cli} worker</code> and connect out to the main machine. Harness credentials stay on each machine.
      </Hint>
    </>
  );
}

const connectionCount = (n: number) => `${n} connection${n === 1 ? "" : "s"}`;

/** The owner and how the viewer has access (Teams v1): neutral mono metadata under the machine's name. */
function MachineAccessLine({ machine }: { machine: Machine }) {
  const line = machineAccessLine(machine);
  return line === null ? null : <p className="min-w-0 font-mono text-meta wrap-anywhere text-muted">{line}</p>;
}

/**
 * A machine reached only through connection grants (Teams v1): its name, reachability and the permitted connections.
 * No inventory, version, setup, Add connection, owner actions or sharing, and no harness setup reads.
 */
function GrantedMachinePanel({ machine: m }: { machine: Machine }) {
  return (
    <section aria-label={m.label} className="min-w-0 border border-line bg-surface">
      <div className="flex flex-col gap-1 border-b border-line bg-panel px-3 py-2">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
          <h2 className="min-w-0 truncate text-body font-semibold text-fg"><MachineName name={m.label} look={m} /></h2>
          <Chip tone={m.online ? "ok" : "idle"} dot className="shrink-0">{m.online ? "online" : machineStatusLabel(m.status)}</Chip>
          <Meta>{machineRole(m)}</Meta>
        </div>
        <MachineAccessLine machine={m} />
      </div>
      <GrantedConnectionRows machine={m} />
    </section>
  );
}

const DETECTED_TEXT: Record<MachineIconName, string> = {
  macos: "macOS", arch: "Arch Linux", debian: "Debian", ubuntu: "Ubuntu", windows: "Windows",
  laptop: "a laptop", desktop: "a desktop", server: "a server",
};

/** One setting of a machine's appearance: its presets as rows of pressable buttons, "auto" first, then what Auto means. */
function AppearancePicker<T extends string>({ label, name, options, text, selected, look, note, busy, error, onPick }: {
  label: string;
  /** The group's accessible name. */
  name: string;
  options: readonly (readonly T[])[];
  /** An option's words; its own name, capitalized, without one. */
  text?: Record<T, string>;
  selected: T;
  /** The icon an option shows, as it would look; undefined for none. */
  look: (option: T) => MachineLook | undefined;
  note: string;
  busy: boolean;
  error: unknown;
  onPick: (option: T) => void;
}) {
  return (
    <div className="flex flex-col gap-1.5 md:grid md:grid-cols-[4.5rem_minmax(0,1fr)] md:items-baseline md:gap-x-3">
      <span aria-hidden className="label-caps">{label}</span>
      <div role="group" aria-label={name} className="flex flex-col gap-1.5" aria-busy={busy}>
        {options.map((row) => (
          <div key={row.join()} className="flex flex-wrap gap-1.5">
            {row.map((option) => {
              const sample = look(option);
              return (
                <Button
                  key={option}
                  small
                  aria-pressed={selected === option}
                  className={cx("aria-pressed:outline aria-pressed:-outline-offset-1 aria-pressed:outline-fg max-md:h-11", text === undefined && "capitalize")}
                  disabled={busy}
                  onClick={() => {
                    if (option !== selected) onPick(option);
                  }}
                >
                  {sample === undefined ? null : <MachineIcon look={sample} />}
                  {text === undefined ? option : text[option]}
                </Button>
              );
            })}
          </div>
        ))}
      </div>
      <p className="text-meta wrap-anywhere text-muted md:col-start-2" role="status">{note}</p>
      <div className="empty:hidden md:col-start-2"><ErrorText error={error} /></div>
    </div>
  );
}

/** A machine's icon and color, for everyone who sees it (DESIGN.md "Machine icons"). */
function MachineAppearance({ machine, machines }: { machine: Machine; machines: readonly Machine[] }) {
  const saveColor = useSetMachineColor();
  const saveIcon = useSetMachineIcon();
  const icon = machineIcon(machine);
  const same = machines.filter((m) => m.id !== machine.id && m.color === machine.color);
  const colorNote = machine.colorOverride === undefined ? `Auto uses ${machine.color}.` : "Choose Auto to restore the original color.";
  return (
    <div className="flex flex-col gap-3 py-1">
      {machine.icon === undefined ? null : (
        <AppearancePicker
          label="icon"
          name={`Icon for ${machine.label}`}
          options={MACHINE_ICONS}
          text={MACHINE_ICON_LABEL}
          selected={machine.iconOverride ?? "auto"}
          look={(i) => (i === "auto" ? undefined : { ...machine, icon: i })}
          note={machine.iconOverride !== undefined ? "Choose Auto to use the system or type it detects."
            : icon === null ? "Auto has not detected its system or type yet. A worker reports them once updated and connected."
            : `Auto detected ${DETECTED_TEXT[icon]}.`}
          busy={saveIcon.isPending}
          error={saveIcon.error}
          onPick={(i) => saveIcon.mutate({ id: machine.id, icon: i })}
        />
      )}
      <AppearancePicker
        label="color"
        name={`Color for ${machine.label}`}
        options={[MACHINE_COLORS]}
        selected={machine.colorOverride ?? "auto"}
        look={(c) => (c === "auto" ? undefined : { ...machine, color: c })}
        note={`${colorNote}${same.length === 0 ? "" : ` Also used by ${same.map((m) => m.label).join(", ")}.`}`}
        busy={saveColor.isPending}
        error={saveColor.error}
        onPick={(c) => saveColor.mutate({ id: machine.id, color: c })}
      />
    </div>
  );
}

function MachinePanel({ machine: m, machines }: { machine: Machine; machines: readonly Machine[] }) {
  const harnesses = useHarnesses();
  const connections = useMachineConnections(m, machines);
  const [mode, setMode] = useState<"view" | "rename" | "remove" | "appearance">("view");
  const [manage, setManage] = useState<ManageTarget | null>(null);
  const [sharing, setSharing] = useState<ShareTarget | null>(null);
  const remove = useRemoveMachine();
  // Teams v1: owner actions are the owner's; a machine grantee sets up and adds connections only.
  const owner = ownsMachine(m);
  const share = sharesMachine(m);
  const remote = m.kind === "remote";
  const role = machineRole(m);
  // Usage counts come from GET /connections (which lists only connections this server can reach); unknown ones show none.
  const usage = m.connections.map((c) => harnesses.connection(c.id) ?? c);
  const alert = m.status === "negotiating" || m.status === "needs_update" ? machineSetupAlert(m) : null;
  // A minute is the finest step the time offline shows; only an offline worker needs the clock.
  const now = useNow(60_000, m.status === "offline");
  const presence = machinePresence(m, now);
  // Bringing the worker back happens on its owner's computer.
  const offline = owner ? offlineGuide(m, now) : null;
  const askRemove = () => {
    remove.reset();
    setMode("remove");
  };
  return (
    <section aria-label={m.label} className="min-w-0 border border-line bg-surface">
      <div className="flex flex-col gap-2 border-b border-line bg-panel px-3 py-2">
        {mode === "rename" ? (
          <RenameForm machine={m} onDone={() => setMode("view")} />
        ) : (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
              <h2 className="min-w-0 truncate text-body font-semibold text-fg"><MachineName name={m.label} look={m} /></h2>
              <Chip tone={presence.tone} dot className="shrink-0" {...(m.lastSeenAt === null || presence.kind === "online" ? {} : { title: `Last seen ${dateTime(m.lastSeenAt)}` })}>
                {presence.chip}
              </Chip>
              <Meta title={role === "main" ? "Stage runs here; workers connect to it" : "Runs harnesses for the main machine"}>{role}</Meta>
              {connections.container ? <Meta title="Stage runs in a container. Pair remote services by URL.">container</Meta> : null}
              <Meta title={m.os === null ? "Its worker reports no OS; update the worker to see it" : `Runs ${osLabel(m.os, m.distro)}`}>
                {osLabel(m.os, m.distro)}
              </Meta>
              {m.version === null ? null : <span className="font-mono text-meta wrap-anywhere text-muted tabular" title="The Stage build it runs">{m.version}</span>}
            </div>
            <div className="flex flex-wrap items-center gap-1.5 max-md:w-full">
              <Meta small className="tabular max-md:order-last max-md:ml-auto md:mr-1.5">{connectionCount(connectedRows(connections.rows).length)}</Meta>
              {share ? (
                <Button small variant="ghost" className="max-md:h-11" data-focus-return={`share:${m.id}`} onClick={() => setSharing({ kind: "machine" })} aria-label={`Share ${m.label}`}>
                  Share
                </Button>
              ) : null}
              {owner && m.color !== undefined ? (
                <DisclosureButton
                  open={mode === "appearance"}
                  aria-label={`Appearance of ${m.label}`}
                  disabled={mode === "remove"}
                  className="h-control-sm px-2 text-meta font-medium text-muted hover:text-fg disabled:opacity-45 max-md:h-11"
                  onClick={() => setMode(mode === "appearance" ? "view" : "appearance")}
                >
                  Appearance
                </DisclosureButton>
              ) : null}
              {owner ? (
                <Button small variant="ghost" disabled={mode === "remove"} onClick={() => setMode("rename")} aria-label={`Rename ${m.label}`}>
                  Rename
                </Button>
              ) : null}
              {remote && owner ? (
                <Button
                  small
                  variant="danger"
                  disabled={mode === "remove"}
                  aria-label={`Remove ${m.label}`}
                  onClick={askRemove}
                >
                  Remove
                </Button>
              ) : null}
            </div>
          </div>
        )}
        {mode === "appearance" && owner ? <MachineAppearance machine={m} machines={machines} /> : null}
        {mode === "remove" ? (
          <ConfirmInline
            danger
            confirmLabel="Remove machine"
            busy={remove.isPending}
            error={remove.error}
            onConfirm={() => remove.mutate(m.id)}
            onCancel={() => setMode("view")}
          >
            {removePrompt(m, usage, harnesses.kindName).map((line, i) => (
              <p key={i} className={i === 0 ? "font-medium" : "mt-1"}>
                {i === 0 ? <MachineText text={line} machine={m.label} /> : line}
              </p>
            ))}
          </ConfirmInline>
        ) : null}
        <MachineAccessLine machine={m} />
        {alert === null ? null : <Hint className="wrap-anywhere"><MachineText text={alert} machine={m.label} /></Hint>}
        {offline === null ? null : <OfflineGuideView key={`${m.id}:${offline.kind}`} guide={offline} machine={m.label} onRemove={mode === "remove" ? null : askRemove} />}
      </div>
      <ConnectionRowList machine={m} connections={connections} onManage={setManage}
        onShare={share ? (c) => setSharing({ kind: "connection", id: c.id, name: c.name }) : undefined} />
      {/* Teams v1 owner in person (the one who can share): stop runs here without reading them (#900, #908). */}
      <MachineRuns machineId={m.id} enabled={share} />
      {remote && owner && m.update !== null ? <MachineUpdateRow machine={m} /> : null}
      {manage === null ? null : <ManageDrawer machine={m} target={manage} onClose={() => setManage(null)} />}
      {sharing === null ? null : <ShareDrawer machine={m} target={sharing} onClose={() => setSharing(null)} onOpenMachine={() => setSharing({ kind: "machine" })} />}
    </section>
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

/** A worker's update footer: its status against the main machine, the policy, Update now and another version. */
function MachineUpdateRow({ machine: m }: { machine: Machine }) {
  const view = updateView(m);
  const setPolicy = useSetMachineUpdatePolicy();
  const update = useUpdateMachine();
  const [picking, setPicking] = useState(false);
  const [to, setTo] = useState("");
  if (view === null || m.update === null) return null;
  const policy = m.update.policy;
  const send = (target: string) => update.mutate({ id: m.id, to: target }, { onSuccess: () => setPicking(false) });
  return (
    <div className="flex flex-col gap-1.5 border-t border-line bg-panel px-3 py-2">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
        <span className="label-caps shrink-0 md:w-[4.5rem]">updates</span>
        <Marker tone={view.tone} />
        <span className="min-w-0 flex-1 text-detail wrap-anywhere text-muted max-md:basis-full">{view.line}</span>
        <Segmented<MachineUpdatePolicy>
          small
          label={`Update policy for ${m.label}`}
          value={policy}
          options={UPDATE_POLICIES.map((p) => ({ ...p, disabled: setPolicy.isPending }))}
          onChange={(next) => setPolicy.mutate({ id: m.id, policy: next })}
        />
        {view.canUpdate ? (
          <Button small variant="primary" busy={update.isPending && !picking} onClick={() => send("")} aria-label={`Update ${m.label}`}>
            Update now
          </Button>
        ) : null}
        {view.canPick && !picking ? (
          <Button small variant="ghost" onClick={() => setPicking(true)} aria-label={`Update ${m.label} to another version`}>
            Other version
          </Button>
        ) : null}
      </div>
      {picking ? (
        <form
          className="flex flex-wrap items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            send(to.trim());
          }}
        >
          <Input
            aria-label={`Version for ${m.label}`}
            className="min-w-0 flex-1 basis-56 font-mono"
            placeholder={targetHint(m.build?.channel)}
            value={to}
            autoFocus
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => setTo(e.target.value)}
          />
          <Button small type="submit" variant="primary" busy={update.isPending} disabled={to.trim() === ""}>
            Update
          </Button>
          <Button small variant="ghost" disabled={update.isPending} onClick={() => setPicking(false)}>
            Cancel
          </Button>
        </form>
      ) : null}
      <ErrorText error={update.error ?? setPolicy.error} />
    </div>
  );
}

function RenameForm({ machine, onDone }: { machine: Machine; onDone: () => void }) {
  const [label, setLabel] = useState(machine.label);
  const rename = useRenameMachine();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (label.trim() === machine.label) {
      onDone();
      return;
    }
    rename.mutate({ id: machine.id, label }, { onSuccess: onDone });
  };
  return (
    <form onSubmit={submit} className="flex flex-col gap-1.5">
      <div className="flex flex-wrap items-center gap-2">
        <Input
          aria-label="Machine name"
          className="min-w-0 flex-1 basis-48"
          value={label}
          maxLength={100}
          autoFocus
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => setLabel(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              e.stopPropagation();
              onDone();
            }
          }}
        />
        <Button small type="submit" variant="primary" busy={rename.isPending} disabled={label.trim() === ""}>
          Save
        </Button>
        <Button small variant="ghost" disabled={rename.isPending} onClick={onDone}>
          Cancel
        </Button>
      </div>
      <ErrorText error={rename.error} />
    </form>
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
      <SubHeading title={<>1. Install Stage on {target}</>} />
      {install === null ? (
        <Hint>
          Install Stage on it headless, without its own server (<code className="font-mono text-detail">--headless --no-service</code>). A machine runs the
          Stage server or a worker, not both.
        </Hint>
      ) : (
        <>
          <CommandBox command={install} />
          <Hint>Skip if Stage is already installed there. Headless, without its own server: a machine runs the Stage server or a worker, not both.</Hint>
        </>
      )}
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
      <div className="border border-line">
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

// Add machine: a drawer that creates a one-time pairing link and waits for the worker to join.
// Logic: lib/machines.ts. API: docs/api.md "Machines".
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useState, type FormEvent, type ReactNode } from "react";
import { ApiError } from "../api/client.ts";
import { keys, useMachines, useRemovedMachines } from "../api/queries.ts";
import type { MachinePairing, PairingStatus } from "../api/types.ts";
import { countdown, pairingEndedText, pairingPhase, pairingSteps, pairingTeamHint, removedMachineOption } from "../lib/machines.ts";
import { useApi } from "../platform/context.tsx";
import { useActiveTeam } from "./access/SessionContext.ts";
import { MachineIcon, MachineName } from "./MachineLabel.tsx";
import { Step, Steps } from "./Steps.tsx";
import { Alert, Button, Combobox, CommandBox, DisclosureButton, Drawer, ErrorText, Field, Hint, Input, Muted, Segmented, SubHeading } from "./ui.tsx";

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
              : " is listed under Machines. It shows online once its worker connects; then add its harnesses there."}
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

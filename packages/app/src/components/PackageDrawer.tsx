// One package's steps on a machine, in order (DESIGN.md "Machines"): install, start its service, sign in, connect. All but the
// last run the vendor's own command through the command runner (ElevatedRun.tsx) and only after a press. What is open there is
// found again by its command, so closing this or reloading loses nothing. Links in output open only on the site the package
// declares. Connect is the harness's own setup, as its Manage drawer has it.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState, type ReactNode, type Ref } from "react";
import { useHarnessApi, useScopedKey } from "../api/harnessScope.tsx";
import { invalidateConnectionChange, keys, useHarnesses, useMachines } from "../api/queries.ts";
import type { ElevatedCommand, HarnessDescriptor, HarnessStatus, Machine, MachineCommands, MachinePackage, PackageSignIn } from "../api/types.ts";
import { harnessSlots } from "../harnesses/index.ts";
import { connectedElsewhere } from "../lib/connectionRows.ts";
import { commandMeta, commandOpen } from "../lib/elevated.ts";
import { useNow } from "../lib/now.ts";
import { missedText, packageStep, runMissed, signInAsk, startedLately, type PackageAgain, type PackageRun, type PackageStepId, type SignInAsk } from "../lib/packages.ts";
import { useApi } from "../platform/context.tsx";
import { MachineScope, ManageBody } from "./ConnectionRows.tsx";
import { Fact, Output, RunOutput, useElevatedActions, useSend, type ElevatedActions } from "./ElevatedRun.tsx";
import { HarnessMark } from "./HarnessMark.tsx";
import { ReplacedConnectionNotice } from "./HarnessPresentation.tsx";
import { IconCommand, IconOpen } from "./icons.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { MachineText } from "./MachineText.tsx";
import { PrivateInput, takeValue } from "./PrivateInput.tsx";
import { Alert, Button, CommandBox, CopyButton, DisclosureButton, Drawer, ErrorText, ExternalButton, Marker, Meta, SkeletonRows, cx, type ChipTone } from "./ui.tsx";
import type { PackageItem, Packages } from "./usePackages.ts";

export function PackageMark({ pkg: p }: { pkg: MachinePackage }) {
  return p.kind === "" ? <IconCommand size={14} /> : <HarnessMark kind={p.kind} size={14} label={false} />;
}

const TITLE: Record<PackageStepId, string> = { install: "Install", start: "Start its service", signIn: "Sign in", connect: "Connect to Stage" };

const STEPS: readonly PackageStepId[] = ["install", "start", "signIn", "connect"];

type Props = {
  machine: Machine;
  item: PackageItem;
  packages: Packages;
  commands: MachineCommands;
  /** A step the person asked for; null: the next one. */
  again: PackageAgain | null;
  onAgain: (again: PackageAgain | null) => void;
  onClose: () => void;
};

const drawerTitle = (m: Machine, name: string, mark: ReactNode) => ({
  title: `${name} on ${m.label}`,
  heading: <span className="inline-flex max-w-full items-center gap-1.5">{mark}<span className="truncate">{name}</span> on <MachineName name={m.label} look={m} /></span>,
});

/** A harness was picked and the machine has not said yet what its package needs. */
export function PackagePending({ machine: m, descriptor: d, onConnect, onClose }: { machine: Machine; descriptor: HarnessDescriptor; onConnect: () => void; onClose: () => void }) {
  return (
    <Drawer {...drawerTitle(m, d.name, <HarnessMark kind={d.kind} size={14} label={false} />)} onClose={onClose}>
      <SkeletonRows label={`Checking ${d.name} on ${m.label}`} />
      <AnotherWay onConnect={onConnect} />
    </Drawer>
  );
}

export function PackageDrawer(props: Props) {
  return <MachineScope machine={props.machine}><PackageSteps {...props} /></MachineScope>;
}

function PackageSteps(props: Props) {
  const { machine: m, item, packages, commands: { support }, again, onAgain, onClose } = props;
  const { p, run, view } = item;
  const open = run !== null && commandOpen(run.command);
  const ended = run === null || open || item.checking ? null : run.command.id;
  const works = useWorks(p.kind, item.connected, ended);
  const connected = item.connected && works !== false;
  const settling = (item.checking || works === undefined) && !open && again === null;
  const ran = run === null ? null : run.step === "update" ? "install" : run.step;
  const at = settling ? ran : packageStep(p, run, connected, again);
  const now = useNow(1000, open);
  const current = useRef<HTMLHeadingElement>(null);
  // A pressed button goes away with its step: the keyboard and the screen reader go on at the next one.
  const place = `${at ?? "none"} ${open ? "open" : settling ? "settling" : "ended"} ${run?.command.id ?? ""}`;
  const placed = useRef(place);
  useEffect(() => {
    if (placed.current === place) return;
    placed.current = place;
    const focused = document.activeElement;
    if (focused === null || focused === document.body || focused instanceof HTMLHeadingElement) current.current?.focus();
  }, [place]);
  useReadAgain(p.kind, ended);
  const replaced = useReplaced(m, p.kind, item.connected);
  // An update or a second sign-in that failed is told at its step, though another one may be next.
  const missed = !open && !settling && again === null && runMissed(p, run) ? run : null;
  const done: Record<PackageStepId, boolean> = {
    install: p.path !== "",
    start: p.state === "signed_out" || p.state === "ready",
    signIn: p.state === "ready",
    connect: connected,
  };
  const steps = STEPS.filter((step) => (step === "start" || step === "signIn" ? p.steps[step] !== null : step === "install" || p.kind !== ""));
  const path = p.path.startsWith(`${support.home}/`) ? `~${p.path.slice(support.home.length)}` : p.path;
  const note = (step: PackageStepId): string | undefined => {
    if (step === ran && run !== null && (open || missed !== null)) return commandMeta(run.command, now);
    if (!done[step]) return undefined;
    return step === "install" ? [p.version, path].filter((s) => s !== "").join(" · ") : step === "start" ? "running" : step === "signIn" ? "signed in" : "connected";
  };
  const waits = open && view.tone === "need";
  const updating = again === "update" || (again === null && run?.step === "update" && (open || settling));
  const tone = (step: PackageStepId): ChipTone | undefined =>
    step === ran && missed !== null && missed.command.state !== "stopped" ? "bad" : step !== at ? undefined : waits ? "need" : open || settling ? "run" : undefined;
  return (
    <Drawer {...drawerTitle(m, p.name, <PackageMark pkg={p} />)} onClose={onClose}>
      <p role="status" className="sr-only">{p.name}: {view.text}</p>
      {p.state !== "unknown" || open || settling || again !== null ? null : (
        <Alert className="mb-4" actions={<Button small className="max-md:h-11" busy={packages.reading} onClick={packages.check}>Check again</Button>}><span className="wrap-anywhere">{p.problem}</span></Alert>
      )}
      <ol aria-label={`Set up ${p.name}`} className="flex flex-col">
        {steps.map((step) => (
          <StepBlock key={step} title={step === "install" && updating ? "Update" : TITLE[step]} note={note(step)} heading={step === at ? current : undefined}
            phase={step === at ? "now" : done[step] ? "done" : "later"}
            tone={tone(step)} live={step === at && !waits && (open || settling)}>
            {missed !== null && step === ran ? (
              <>
                {missed.command.output === "" ? null : <Output text={missed.command.output} />}
                <p className="text-small"><MachineText text={missedText(p, missed, m.label)} machine={m.label} /></p>
              </>
            ) : null}
            {step !== at ? null : open && run !== null ? <OpenRun key={run.command.id} {...props} run={run} />
              : settling && run !== null ? (
                <>
                  {run.command.output === "" ? null : <Output text={run.command.output} />}
                  <p className="text-small text-muted">Checking <MachineName name={m.label} look={m} className="align-bottom text-fg" />…</p>
                </>
              )
              : step === "connect" ? <Connect machine={m} p={p} run={run} onBack={again === "connect" ? () => onAgain(null) : null} onClose={onClose} /> : <Offer {...props} step={step} missed={step === ran ? missed : null} />}
          </StepBlock>
        ))}
      </ol>
      {p.kind === "" || item.connected || open || settling || at === "connect" ? null : <AnotherWay onConnect={() => onAgain("connect")} />}
      {replaced}
      {at !== null || (p.state === "unknown" && !connected) ? null : (
        <div className="mt-4 flex flex-wrap items-center gap-3 border-t border-line pt-4">
          <p className="min-w-0 flex-1 text-small">{p.name} is {connected ? "connected" : "ready"} on <MachineName name={m.label} look={m} className="align-bottom" />.</p>
          <Button variant="primary" onClick={onClose}>Done</Button>
        </div>
      )}
    </Drawer>
  );
}

function StepBlock({ title, note, phase, tone, live, heading, children }: {
  title: string;
  note: string | undefined;
  phase: "done" | "now" | "later";
  tone: ChipTone | undefined;
  live: boolean;
  heading: Ref<HTMLHeadingElement> | undefined;
  children: ReactNode;
}) {
  return (
    <li aria-current={phase === "now" ? "step" : undefined} className="flex gap-3 border-t border-line py-3.5 first:border-t-0 first:pt-0 last:pb-0">
      <span className="flex h-5 w-2 shrink-0 items-center justify-center"><Marker tone={tone ?? (phase === "done" ? "ok" : phase === "now" ? "plain" : "idle")} live={live} hollow={phase === "later"} /></span>
      <div className="flex min-w-0 flex-1 flex-col gap-2.5">
        <div className="flex min-h-5 items-baseline justify-between gap-3">
          <h3 ref={heading} tabIndex={-1} className={cx("shrink-0 text-ui", phase === "later" ? "font-medium text-muted" : "font-semibold")}>{title}{phase === "done" ? <span className="sr-only">, done</span> : null}</h3>
          {note === undefined || note === "" ? null : <span title={note} className="min-w-0 truncate"><Meta className="tabular">{note}</Meta></span>}
        </div>
        {children}
      </div>
    </li>
  );
}

/** A step before it runs (`missed`: once more): the exact command, whose it is and as whom it runs. */
function Offer({ machine: m, item: { p }, step, again, missed, commands: { support }, packages: { problem, reading, check }, onAgain, onClose }: Props & { step: "install" | "start" | "signIn"; missed: PackageRun | null }) {
  const api = useApi();
  const { busy, error, send } = useSend();
  const update = step === "install" && again === "update";
  const command = (update ? p.steps.update : p.steps[step])?.command ?? "";
  const label = missed !== null ? "Try again" : update ? "Update" : step === "install" ? "Install" : step === "start" ? "Start" : "Sign in";
  async function start() {
    if (await send(() => api.runMachineCommand(m.id, { command, root: false, dir: "" }))) onAgain(null);
  }
  return (
    <>
      {command === "" ? null : <CommandBox command={command} />}
      {step === "signIn" && p.steps.signIn !== null ? (
        <p className="text-small text-muted">
          You sign in on {p.steps.signIn.host} in your own browser, on any device. The sign-in stays on <MachineName name={m.label} look={m} className="align-bottom text-fg" />. Stage doesn’t keep it.
        </p>
      ) : step === "start" ? <p className="text-small text-muted">Stage talks to {p.name} through this service.</p> : null}
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-small">
        {step === "install" ? <Fact label="Made by">{p.maker}</Fact> : null}
        <Fact label="Runs as">{support.user}</Fact>
      </dl>
      {step === "install" && !update && p.note !== "" ? <p className="text-small text-muted">{p.note}</p> : null}
      {problem !== null ? <p className="text-small">{problem}</p> : command === "" ? null : (
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" busy={busy} onClick={() => void start()}>{label}</Button>
          {missed?.command.state === "succeeded" ? <Button busy={reading} onClick={check}>Check again</Button> : null}
          <Button variant="ghost" disabled={busy} onClick={onClose}>Not now</Button>
        </div>
      )}
      <ErrorText error={error} />
    </>
  );
}

/** For a harness the steps don't fit: in another place, on another machine, under another command. */
function AnotherWay({ onConnect }: { onConnect: () => void }) {
  return (
    <div className="mt-4 flex flex-wrap items-center gap-x-3 gap-y-2 border-t border-line pt-4">
      <p className="min-w-0 flex-[1_1_14rem] text-small text-muted">Installed in another place, or running on another machine?</p>
      <Button small className="max-md:h-11" onClick={onConnect}>Connect it another way</Button>
    </div>
  );
}

/**
 * Whether a harness that is set up works after a command that ended here: one that was gone can need its Connect again. Null: no
 * command ended or it can't be read; undefined: being read.
 */
function useWorks(kind: string, setUp: boolean, ended: string | null): boolean | null | undefined {
  const api = useHarnessApi();
  const scoped = useScopedKey();
  const enabled = setUp && ended !== null;
  const read = useQuery({
    queryKey: scoped(["package-harness", kind, ended ?? ""]),
    queryFn: () => api.harnessStatus(kind),
    enabled,
    retry: false,
    gcTime: 0,
    refetchInterval: (q) => (q.state.data?.connected === false ? 2000 : false),
  });
  return !enabled || read.error !== null ? null : read.data?.connected;
}

/** What Stage knows of the harness is from before a command that ended here: it is read again. */
function useReadAgain(kind: string, ended: string | null) {
  const qc = useQueryClient();
  const scoped = useScopedKey();
  const seen = useRef(ended);
  useEffect(() => {
    if (ended === null || ended === seen.current) return;
    seen.current = ended;
    if (kind === "") return;
    void qc.resetQueries({ queryKey: scoped(harnessSlots(kind).statusKey(kind)) });
    void invalidateConnectionChange(qc, scoped);
  }, [ended, kind, qc, scoped]);
}

/** Connecting here can put another connection in the place of a disconnected one: that is said once. */
function useReplaced(m: Machine, kind: string, connected: boolean): ReactNode {
  const { list } = useHarnesses();
  const [before] = useState(() => (connected || kind === "" ? null : (list.find((c) => c.active && c.harness === kind && c.machineId === m.id)?.id ?? null)));
  const old = connected && before !== null ? list.find((c) => c.id === before && !c.active) : undefined;
  return old === undefined ? null : <div className="mt-4"><ReplacedConnectionNotice replaced={old} /></div>;
}

/** The harness answers Stage too, so its setup offers what it can. */
function answers(d: HarnessDescriptor, s: HarnessStatus): boolean {
  const main = d.setup.actions.find((a) => a.primary === true);
  return s.phase !== "unavailable" && s.actions.find((a) => a.id === main?.id)?.available !== false;
}

function Connect({ machine: m, p, run, onBack, onClose }: { machine: Machine; p: MachinePackage; run: PackageRun | null; onBack: (() => void) | null; onClose: () => void }) {
  const harnesses = useHarnesses();
  const { machines } = useMachines();
  const api = useHarnessApi();
  const scoped = useScopedKey();
  const descriptor = harnesses.descriptor(p.kind);
  const waits = startedLately(run, useNow(1000));
  const asked = useQuery({
    queryKey: scoped([...keys.harnessStatus, p.kind, "started", run?.command.id ?? ""]),
    queryFn: () => api.harnessStatus(p.kind),
    enabled: waits && descriptor !== undefined,
    retry: false,
    gcTime: 0,
    refetchInterval: (q) => (descriptor === undefined || (q.state.data !== undefined && answers(descriptor, q.state.data)) ? false : 2000),
  });
  if (descriptor === undefined) return <p className="text-small text-muted">Connection setup is unavailable.</p>;
  const settled = !waits || asked.error !== null || (asked.data !== undefined && answers(descriptor, asked.data));
  return (
    <>
      {/* Above the setup, whose own button ends the step: some are long. */}
      <div className="flex flex-wrap items-start gap-x-3 gap-y-2">
        <p className="min-w-0 flex-[1_1_14rem] text-small text-muted">Lets Stage run tasks with {p.name} on <MachineName name={m.label} look={m} className="align-bottom text-fg" />.{onBack === null ? " Skip it if you only want it installed." : null}</p>
        {onBack === null ? <Button small className="max-md:h-11" onClick={onClose}>Not now</Button> : <Button small className="max-md:h-11" onClick={onBack}>Back to the steps</Button>}
      </div>
      {settled ? <ManageBody machine={m} target={{ descriptor, elsewhere: connectedElsewhere(machines, m.id, harnesses.connection, p.kind) }} onClose={onClose} />
        : <SkeletonRows label={`Checking ${p.name} on ${m.label}`} />}
    </>
  );
}

function OpenRun({ machine: m, item: { p }, run, commands: { answerable } }: Props & { run: PackageRun }) {
  const actions = useElevatedActions(run.command.id);
  const step = run.step === "signIn" ? p.steps.signIn : null;
  const ask = signInAsk(step, run.command.output);
  if (step !== null && ask !== null && run.command.state !== "screen" && (answerable || step.how === "device")) {
    return <SignIn machine={m} step={step} ask={ask} command={run.command} answerable={answerable} actions={actions} />;
  }
  return (
    <>
      <CommandBox command={run.command.command} />
      <RunOutput command={run.command} answerable={answerable} actions={actions} />
    </>
  );
}

/** What the sign-in waits for: a code to enter on its site, or one to bring back. What it printed stays one press away. */
function SignIn({ machine: m, step, ask, command: c, answerable, actions }: { machine: Machine; step: PackageSignIn; ask: SignInAsk; command: ElevatedCommand; answerable: boolean; actions: ElevatedActions }) {
  const input = useRef<HTMLInputElement>(null);
  const [sent, setSent] = useState(false);
  const [shown, setShown] = useState(false);
  const checking = sent && c.state === "running";
  const site = <ExternalButton variant="primary" href={ask.link}>Open {step.host} <IconOpen size={14} /></ExternalButton>;
  const stop = <Button variant="ghost" disabled={actions.busy} onClick={actions.onStop}>Cancel sign-in</Button>;
  return (
    <>
      {ask.code !== null ? (
        <>
          <p className="text-small text-muted">Enter this code on {step.host}.</p>
          <div className="flex items-center gap-3 rounded-control border border-line bg-panel px-3 py-2.5">
            <span className="min-w-0 flex-1 font-mono text-headline font-semibold wrap-anywhere">{ask.code}</span>
            <CopyButton small={false} text={ask.code} label="Copy" accessibleLabel="Copy code" />
          </div>
          <div className="flex flex-wrap gap-2">{site}{stop}</div>
          <p className="flex items-center gap-2 font-mono text-meta text-muted"><Marker tone="need" /> waiting for you on {step.host}</p>
        </>
      ) : (
        <form className="flex flex-col gap-3" autoComplete="off" onSubmit={(e) => {
          e.preventDefault();
          if (actions.busy || checking) return;
          const value = takeValue(input.current);
          if (value === undefined) return;
          setSent(true);
          // Hidden: the code works once, and must not stay in the output.
          actions.onReply(value, true);
        }}>
          <p className="text-small text-muted">Sign in on {step.host}. It gives you a code to bring back here.</p>
          <div className="flex flex-wrap gap-2">{site}<CopyButton small={false} text={ask.link} label="Copy link" /></div>
          <PrivateInput input={input} label={`Code from ${step.host}`} />
          <div className="flex flex-wrap gap-2"><Button type="submit" busy={actions.busy || checking}>Finish sign-in</Button>{stop}</div>
          <p role="status" className="text-small text-muted empty:hidden">{checking ? "Checking the code…" : sent && !actions.busy && actions.error === null && c.state === "asking" ? "It asks for the code again. The last one may have been wrong or too old." : null}</p>
        </form>
      )}
      <p className="text-small text-muted">The sign-in stays on <MachineName name={m.label} look={m} className="align-bottom text-fg" />. Stage doesn’t keep it.</p>
      <ErrorText error={actions.error} />
      <div>
        <DisclosureButton open={shown} className="text-small text-muted hover:text-fg max-md:min-h-11" onClick={() => setShown((s) => !s)}>What it printed</DisclosureButton>
      </div>
      {!shown ? null : ask.code !== null && c.state === "asking" ? <RunOutput command={c} answerable={answerable} actions={actions} /> : <Output text={c.output} />}
    </>
  );
}

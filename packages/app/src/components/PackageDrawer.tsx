// One package's steps on a machine, in order (DESIGN.md "Machines"): install, start its service, sign in, connect. Each runs the
// vendor's own command through the command runner (ElevatedRun.tsx) and only after a press. What is open there is found again
// by its command, so closing this or reloading loses nothing. Links in output open only on the site the package declares.
import { useEffect, useRef, useState, type ReactNode, type Ref } from "react";
import { Link } from "react-router";
import type { ElevatedCommand, Machine, MachineCommands, MachinePackage, PackageSignIn } from "../api/types.ts";
import { commandMeta, commandOpen } from "../lib/elevated.ts";
import { machinePath } from "../lib/machinePages.ts";
import { useNow } from "../lib/now.ts";
import { missedText, packageStep, runMissed, signInAsk, type PackageAgain, type PackageRun, type PackageStepId, type PackageView, type SignInAsk } from "../lib/packages.ts";
import { useApi } from "../platform/context.tsx";
import { Fact, Output, RunOutput, useElevatedActions, useSend, type ElevatedActions } from "./ElevatedRun.tsx";
import { HarnessMark } from "./HarnessMark.tsx";
import { IconCommand, IconOpen } from "./icons.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { MachineText } from "./MachineText.tsx";
import { PrivateInput, takeValue } from "./PrivateInput.tsx";
import { Alert, Button, CommandBox, CopyButton, DisclosureButton, Drawer, ErrorText, ExternalButton, Marker, Meta, buttonClass, cx, type ChipTone } from "./ui.tsx";

export function PackageMark({ pkg: p }: { pkg: MachinePackage }) {
  return p.kind === "" ? <IconCommand size={14} /> : <HarnessMark kind={p.kind} size={14} label={false} />;
}

const TITLE: Record<PackageStepId, string> = { install: "Install", start: "Start its service", signIn: "Sign in", connect: "Connect to Stage" };

const STEPS: readonly PackageStepId[] = ["install", "start", "signIn", "connect"];

type Props = {
  machine: Machine;
  p: MachinePackage;
  run: PackageRun | null;
  view: PackageView;
  connected: boolean;
  /** Its command ended and the machine has not said yet what came of it. */
  checking: boolean;
  /** A step asked for again from the row's menu. */
  again: PackageAgain | null;
  support: MachineCommands["support"];
  answerable: boolean;
  /** Why this page can't run commands there; null when it can. */
  problem: ReactNode;
  /** The packages are being read. */
  reading: boolean;
  onCheck: () => void;
  onStarted: () => void;
  onClose: () => void;
};

export function PackageDrawer(props: Props) {
  const { machine: m, p, run, view, connected, checking, again, support, reading, onCheck, onClose } = props;
  const open = run !== null && commandOpen(run.command);
  const settling = checking && !open && again === null;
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
    <Drawer title={`${p.name} on ${m.label}`} heading={<span className="inline-flex max-w-full items-center gap-1.5"><PackageMark pkg={p} /><span className="truncate">{p.name}</span> on <MachineName name={m.label} look={m} /></span>} onClose={onClose}>
      <p role="status" className="sr-only">{p.name}: {view.text}</p>
      {p.state !== "unknown" || open || settling || again !== null ? null : (
        <Alert className="mb-4" actions={<Button small className="max-md:h-11" busy={reading} onClick={onCheck}>Check again</Button>}><span className="wrap-anywhere">{p.problem}</span></Alert>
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
              : step === "connect" ? <Connect machine={m} name={p.name} onClose={onClose} /> : <Offer {...props} step={step} missed={step === ran ? missed : null} />}
          </StepBlock>
        ))}
      </ol>
      {at !== null || p.state === "unknown" ? null : (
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
function Offer({ machine: m, p, step, again, missed, support, problem, reading, onCheck, onStarted, onClose }: Props & { step: "install" | "start" | "signIn"; missed: PackageRun | null }) {
  const api = useApi();
  const { busy, error, send } = useSend();
  const update = step === "install" && again === "update";
  const command = (update ? p.steps.update : p.steps[step])?.command ?? "";
  const label = missed !== null ? "Try again" : update ? "Update" : step === "install" ? "Install" : step === "start" ? "Start" : "Sign in";
  async function start() {
    if (await send(() => api.runMachineCommand(m.id, { command, root: false, dir: "" }))) onStarted();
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
          {missed?.command.state === "succeeded" ? <Button busy={reading} onClick={onCheck}>Check again</Button> : null}
          <Button variant="ghost" disabled={busy} onClick={onClose}>Not now</Button>
        </div>
      )}
      <ErrorText error={error} />
    </>
  );
}

function Connect({ machine: m, name, onClose }: { machine: Machine; name: string; onClose: () => void }) {
  return (
    <>
      <p className="text-small text-muted">Lets Stage run tasks with {name} on <MachineName name={m.label} look={m} className="align-bottom text-fg" />. Skip it if you only want it installed.</p>
      <div className="flex flex-wrap gap-2">
        <Link to={machinePath(m.id, "harnesses")} className={buttonClass("primary")}>Connect in Harnesses</Link>
        <Button variant="ghost" onClick={onClose}>Not now</Button>
      </div>
    </>
  );
}

function OpenRun({ machine: m, p, run, answerable }: Props & { run: PackageRun }) {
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

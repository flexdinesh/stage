// Packages of a machine (DESIGN.md "Machines", docs/adr/0051-machine-packages.md): where each stands, its one next action, and
// what a sign-in asks the person to do. The machine's answer decides, never a command's exit code.
import type { ElevatedCommand, MachinePackage, PackageSignIn } from "../api/types.ts";
import type { ChipTone } from "../components/ui/tone.tsx";
import { commandNote, commandOpen, commandShown, commandWaits } from "./elevated.ts";

export type PackageStepId = "install" | "start" | "signIn" | "connect";
/** Asked for by the person: a step that may not be the next one. */
export type PackageAgain = "update" | PackageStepId;

/** A command that ran one of a package's steps, and which: `update` is the installer run again. */
export interface PackageRun {
  step: "install" | "update" | "start" | "signIn";
  command: ElevatedCommand;
}

/** The step a command is, by its text alone: so it is found again after a reload, or from another device. */
function stepOf(p: MachinePackage, c: ElevatedCommand): PackageRun["step"] | null {
  const { install, update, start, signIn } = p.steps;
  if (c.root || c.taskId !== null || c.command === "") return null;
  if (c.command === signIn?.command) return "signIn";
  if (c.command === start?.command) return "start";
  if (p.state !== "missing" && c.command === update?.command) return "update";
  return c.command === install.command ? "install" : null;
}

/** The package's open command among the viewer's own, else the one that ended last, for an hour. */
export function packageRun(p: MachinePackage, own: readonly ElevatedCommand[], now: number): PackageRun | null {
  const command = commandShown(own.filter((c) => stepOf(p, c) !== null), now);
  const step = command === null ? null : stepOf(p, command);
  return command === null || step === null ? null : { step, command };
}

/** The command that ended last. */
export function lastEnded(own: readonly ElevatedCommand[]): ElevatedCommand | null {
  let last: ElevatedCommand | null = null;
  let at = 0;
  for (const c of own) {
    const ended = c.endedAt === null ? 0 : Date.parse(c.endedAt);
    if (ended > at) [last, at] = [c, ended];
  }
  return last;
}

/** A service can take some seconds to answer after the command that started it ended. */
const START_SETTLES = 15_000;
export const serviceStarting = (p: MachinePackage, last: ElevatedCommand | null, now: number): boolean =>
  p.state === "stopped" && last !== null && last.state === "succeeded" && stepOf(p, last) === "start" && last.endedAt !== null && now - Date.parse(last.endedAt) < START_SETTLES;

/** Its last command ended without reaching what its step is for. */
export function runMissed(p: MachinePackage, run: PackageRun | null): run is PackageRun {
  if (run === null || commandOpen(run.command)) return false;
  switch (run.step) {
    case "install": return p.state === "missing";
    case "start": return p.state === "stopped";
    case "update": return run.command.state !== "succeeded";
    case "signIn": return p.state === "signed_out" || (p.state === "ready" && run.command.state !== "succeeded");
  }
}

/** The step the drawer stands on; null: nothing is left to do, or the check failed. */
export function packageStep(p: MachinePackage, run: PackageRun | null, connected: boolean, again: PackageAgain | null): PackageStepId | null {
  if (run !== null && commandOpen(run.command)) return run.step === "update" ? "install" : run.step;
  if (again !== null) return again === "update" ? "install" : again;
  switch (p.state) {
    // A harness connected through another path or address than the check knows.
    case "missing": return connected ? null : "install";
    case "stopped": return connected ? null : "start";
    case "signed_out": return "signIn";
    case "ready": return p.kind !== "" && !connected ? "connect" : null;
    case "unknown": return null;
  }
}

/** It has a step left before its harness can connect. Not known is not a step. */
export const packageUnready = (p: MachinePackage): boolean => p.state === "missing" || p.state === "stopped" || p.state === "signed_out";

/** The step that fixes what a set-up harness reports (HarnessSlots.packageStep); null where this package has none for it. */
export function fixStep(p: MachinePackage, lacks: "install" | "signIn" | null): "install" | "signIn" | null {
  if (lacks === "install") return p.state === "missing" ? "install" : null;
  return lacks === "signIn" && p.steps.signIn !== null && p.steps.signIn.command !== "" ? "signIn" : null;
}

/** Stage's own look at a service can be this old when the machine already says it runs. */
const PROBE_KEPT = 15_000;
export const startedLately = (run: PackageRun | null, now: number): boolean =>
  run !== null && run.step === "start" && run.command.state === "succeeded" && run.command.endedAt !== null && now - Date.parse(run.command.endedAt) < PROBE_KEPT;

export type PackageAction = "open" | "check";
export interface PackageView {
  tone: ChipTone;
  text: string;
  /** Its one next action; null: none. `check` reads the packages again, `open` is the drawer. */
  next: { action: PackageAction; label: string } | null;
}

const view = (tone: ChipTone, text: string, label: string | null): PackageView => ({ tone, text, next: label === null ? null : { action: "open", label } });
const BUSY = { install: "installing", update: "updating", start: "starting", signIn: "signing in" } as const;

/**
 * A package's row. `connected`: the machine has a connection to its harness. `checking`: its command ended and the
 * machine has not said yet what came of it.
 */
export function packageView(p: MachinePackage, run: PackageRun | null, { connected, checking }: { connected: boolean; checking: boolean }): PackageView {
  if (run !== null && commandOpen(run.command)) {
    const waits = commandWaits(run.command) || (run.step === "signIn" && signInAsk(p.steps.signIn, run.command.output) !== null);
    return waits ? view("need", "waiting for you", "Continue") : view("run", BUSY[run.step], "Show");
  }
  if (run !== null && checking) return view("run", run.step === "start" ? "starting" : "checking", "Show");
  if (connected && p.state !== "signed_out") return view("ok", "connected", null);
  switch (p.state) {
    case "missing":
      if (!runMissed(p, run) || run.command.state === "stopped") return view("idle", "not installed", "Install");
      return run.command.state === "succeeded" ? view("bad", "not found", "Try again") : view("bad", "install failed", "Try again");
    case "stopped": return view("idle", "not running", "Start");
    case "signed_out": return view("idle", "not signed in", "Sign in");
    case "ready": return p.kind !== "" ? view("idle", "not connected", "Connect") : view("ok", p.steps.signIn === null ? "installed" : "signed in", null);
    case "unknown": return { tone: "need", text: "not checked", next: { action: "check", label: "Check again" } };
  }
}

/** Why a step's last command did not get there, in plain words. */
export function missedText(p: MachinePackage, { step, command: c }: PackageRun, machine: string): string {
  const note = commandNote(c);
  if (note !== null) return note;
  const ok = c.state === "succeeded";
  const see = c.output === "" ? "" : " What it printed may say why.";
  switch (step) {
    case "install":
      return ok ? `The installer ended without an error, but ${p.name} isn’t on ${machine}.${see}`
        : `The installer ended with an error, and ${p.name} isn’t on ${machine}. Check that ${machine} can reach the internet, then try again.`;
    case "update": return `The command ended with an error, but ${p.name}${p.version === "" ? "" : ` ${p.version}`} is on ${machine}.${see}`;
    case "start":
      return ok ? `The command ended without an error, but ${p.name}’s service doesn’t answer.${see}` : `${p.name}’s service didn’t start.${see}`;
    case "signIn":
      return p.state === "ready" ? "This sign-in wasn’t finished. The earlier one is still there."
        : "The sign-in ended before it was finished. Its code works only for a short time. Trying again gets a new one.";
  }
}

/** What a sign-in asks for, read from what it printed. `code`: the one to enter on the site; null: bring one back. */
export interface SignInAsk {
  link: string;
  code: string | null;
}

const LINK = /https:\/\/[^\s<>"'`]+/g;

/** `text` as a link to `host` or a site below it, over https; null for any other: the output is the command's, not Stage's. */
export function siteLink(text: string, host: string): string | null {
  let url: URL;
  try {
    url = new URL(text.replace(/[.,;:!?)\]}]+$/, ""));
  } catch {
    return null;
  }
  if (host === "" || url.protocol !== "https:" || url.port !== "" || url.username !== "" || url.password !== "") return null;
  return url.hostname === host || url.hostname.endsWith(`.${host}`) ? url.href : null;
}

/** Null where the output has no link to the declared site, or no code where one is declared. The last of each counts: it may ask twice. */
export function signInAsk(step: PackageSignIn | null, output: string): SignInAsk | null {
  if (step === null) return null;
  const link = [...output.matchAll(LINK)].flatMap(([text]) => siteLink(text, step.host) ?? []).at(-1);
  if (link === undefined) return null;
  if (step.how === "paste") return { link, code: null };
  let code: string | undefined;
  try {
    code = step.code === "" ? undefined : output.replace(LINK, " ").match(new RegExp(step.code, "g"))?.at(-1);
  } catch {
    return null; // not an expression this browser reads
  }
  return code === undefined ? null : { link, code };
}

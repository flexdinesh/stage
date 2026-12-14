// Teams v1 run control in the app (#900, #908, docs/api.md "Machine runs" and "Machine and connection sharing"). A
// machine's owner lists and stops the active runs on it by opaque handle without reading them; a revocation that
// would cut active runs off asks the owner to let them finish or stop them. Stops are persisted: a pending stop waits
// for the machine to confirm it (it may be offline) and is retried by Stage. Pure: no React, no platform.
import { ApiError } from "../api/client.ts";
import type { GrantImpact, MachineRun, RevocationDisposition, RunStop } from "../api/types.ts";

/** A stop's state as one sentence for an Alert (session view) or a row's status line; null without a stop. */
export function stopNotice(stop: RunStop | null | undefined): { text: string; tone: "plain" | "bad" } | null {
  switch (stop?.state) {
    case undefined:
      return null;
    case "pending":
      return { text: "Stop requested. The machine hasn't confirmed it yet and may be offline; Stage sends it again when the machine is back.", tone: "plain" };
    case "acknowledged":
      return { text: "Stopping. The harness accepted the stop; the run ends once Stage sees it stop.", tone: "plain" };
    case "unsupported":
      return { text: "This connection can't stop runs.", tone: "bad" };
    case "failed":
      return { text: "Stop failed: the harness refused it. Try again.", tone: "bad" };
    case "stopped":
      return { text: "Stopped.", tone: "plain" };
  }
}

/** A run row's short mono stop word; null without a stop. */
export function stopWord(stop: RunStop | null): string | null {
  switch (stop?.state) {
    case undefined:
      return null;
    case "pending":
      return "stop not confirmed";
    case "acknowledged":
      return "stopping";
    case "unsupported":
      return "can't stop";
    case "failed":
      return "stop failed";
    case "stopped":
      return "stopped";
  }
}

/** Whether Stop may be sent now: not while one is pending or acknowledged (a repeat changes nothing), nor once stopped. */
export const canRequestStop = (run: Pick<MachineRun, "stop">): boolean =>
  run.stop === null || run.stop.state === "failed" || run.stop.state === "unsupported";

/** Stop's label: Retry once a stop failed or was unsupported. */
export const stopLabel = (run: Pick<MachineRun, "stop">): string =>
  run.stop?.state === "failed" || run.stop?.state === "unsupported" ? "Retry stop" : "Stop";

/** A run's name for its owner: its task when the owner sees the work, else nothing about it. */
export const runName = (run: Pick<MachineRun, "task">): string => run.task?.title ?? "Private run";

const RUN_STATE: Readonly<Record<string, string>> = { launching: "launching", running: "running", needs_input: "needs input" };

/** A run row's mono meta parts: connection and state. */
export function runMeta(run: Pick<MachineRun, "state">, connection: string): string[] {
  return [connection, RUN_STATE[run.state] ?? run.state.replaceAll("_", " ")];
}

/** Who started a run, after its start time ("by Bob"); null for work the owner can't see. */
export function runStarter(run: Pick<MachineRun, "initiator">): string | null {
  if (run.initiator === undefined) return null;
  return run.initiator.displayName === "" ? "by a former member" : `by ${run.initiator.displayName}`;
}

/** The confirm line of a Stop: the owner stops it without seeing it. */
export const stopPrompt = (run: Pick<MachineRun, "task">): string =>
  run.task === undefined
    ? "Stop this run? It ends on your machine; you won't see its session."
    : `Stop “${run.task.title}”? It ends on your machine; you won't see its session.`;

/** A refused stop's state (409 unsupported or not active, 502 failed carry it), else null. */
export function refusedStop(err: unknown): RunStop | null {
  if (!(err instanceof ApiError) || typeof err.details !== "object" || err.details === null || !("stop" in err.details)) return null;
  const stop = err.details.stop;
  return typeof stop === "object" && stop !== null && "state" in stop && typeof stop.state === "string" ? parseStop(stop) : null;
}

function parseStop(value: object): RunStop | null {
  const v: Record<string, unknown> = { ...value };
  const states = ["pending", "acknowledged", "unsupported", "failed", "stopped"] as const;
  const state = states.find((s) => s === v.state);
  if (state === undefined) return null;
  return {
    state,
    requestedAt: typeof v.requestedAt === "string" ? v.requestedAt : null,
    updatedAt: typeof v.updatedAt === "string" ? v.updatedAt : null,
    ...(typeof v.errorCode === "string" ? { errorCode: v.errorCode } : {}),
  };
}

/** A refused stop as words: run gone, unsupported, failed; anything else is the error's own message. */
export function stopFailureText(err: unknown): string | null {
  if (!(err instanceof ApiError)) return null;
  if (err.code === "run_not_active" || err.code === "run_unavailable") return "This run already ended.";
  if (err.code === "operation_unavailable") return "This connection can't stop runs.";
  if (err.code === "stop_failed") return "Stop failed: the harness refused it. Try again.";
  return null;
}

// Revocation with active runs.

/** The two run choices, in the order offered; neither is preselected. */
export const DISPOSITIONS: readonly { value: RevocationDisposition; label: string; hint: string }[] = [
  { value: "finish", label: "Let runs finish", hint: "They keep running under whoever started them. New starts here are blocked." },
  { value: "stop", label: "Stop runs", hint: "Stage stops them now. A machine that is offline stops them when it's back." },
];

/** The affected runs line of a revocation confirm: how many runs lose access, by connection name. */
export function impactLine(impact: Pick<GrantImpact, "affectedRuns" | "runs">, connectionName: (id: number) => string): string {
  const n = impact.affectedRuns;
  const names = [...new Set(impact.runs.map((run) => connectionName(run.connectionId)))];
  const where = names.length === 0 ? "" : ` on ${names.join(", ")}`;
  return `${n} active run${n === 1 ? "" : "s"}${where} would lose access.`;
}

/** The impact a stale revocation (409 revocation_impact_stale) carries: the current one, to confirm again. */
export function staleImpact(err: unknown): GrantImpact | null {
  if (!(err instanceof ApiError) || err.code !== "revocation_impact_stale") return null;
  const d = err.details;
  if (typeof d !== "object" || d === null || !("impactRevision" in d) || !("affectedRuns" in d) || !("runs" in d) || !("accessLoss" in d)) return null;
  if (typeof d.impactRevision !== "string" || typeof d.affectedRuns !== "number" || !Array.isArray(d.runs)) return null;
  const runs: GrantImpact["runs"] = [];
  for (const run of d.runs) {
    if (typeof run === "object" && run !== null && "handle" in run && "connectionId" in run && typeof run.handle === "string" && typeof run.connectionId === "number") {
      runs.push({ handle: run.handle, connectionId: run.connectionId });
    }
  }
  const loss = d.accessLoss;
  if (typeof loss !== "object" || loss === null) return null;
  return { impactRevision: d.impactRevision, affectedRuns: d.affectedRuns, runs, accessLoss: toAccessLoss(loss, d.affectedRuns) };
}

const numbers = (x: unknown): number[] => (Array.isArray(x) ? x.filter((n): n is number => typeof n === "number") : []);

function toAccessLoss(value: object, affectedRuns: number): GrantImpact["accessLoss"] {
  const v: Record<string, unknown> = { ...value };
  const connections: GrantImpact["accessLoss"]["connections"] = [];
  if (Array.isArray(v.connections)) {
    for (const c of v.connections) {
      if (typeof c === "object" && c !== null && "connectionId" in c && typeof c.connectionId === "number") {
        connections.push({ connectionId: c.connectionId, users: "users" in c ? numbers(c.users) : [] });
      }
    }
  }
  return {
    teamId: typeof v.teamId === "number" ? v.teamId : 0,
    machineId: typeof v.machineId === "number" ? v.machineId : 0,
    users: numbers(v.users),
    connections,
    affectedRuns,
    disposition: v.disposition === "stop" || v.disposition === "finish" ? v.disposition : null,
  };
}

/** The announcement after a revocation that carried a run choice; the stops' own progress shows in Active runs. */
export function dispositionResult(disposition: RevocationDisposition | null, affectedRuns: number): string | null {
  if (disposition === null || affectedRuns === 0) return null;
  const runs = `${affectedRuns} run${affectedRuns === 1 ? "" : "s"}`;
  return disposition === "stop"
    ? `Stop requested for ${runs}; follow them under Active runs.`
    : `${runs} keep${affectedRuns === 1 ? "s" : ""} running until done.`;
}

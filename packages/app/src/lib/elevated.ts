// Elevated commands (DESIGN.md "Elevated commands", docs/adr/0048-elevated-commands.md): what a command's state means to the person who answers it.
import type { ElevatedCommand } from "../api/types.ts";
import type { ChipTone } from "../components/ui/tone.tsx";
import { duration, relativeTime } from "./format.ts";

/** Not ended: it waits for the person or runs. */
export const commandOpen = (c: Pick<ElevatedCommand, "state">): boolean => ENDED[c.state] === undefined;

/** It waits for the person: the approval, a reply, or a menu only they can stop. */
export const commandWaits = (c: Pick<ElevatedCommand, "state">): boolean => c.state === "pending" || c.state === "asking" || c.state === "screen";

const ENDED: Partial<Record<ElevatedCommand["state"], { tone: ChipTone; text: string }>> = {
  succeeded: { tone: "ok", text: "succeeded" },
  failed: { tone: "bad", text: "failed" },
  denied: { tone: "idle", text: "denied" },
  expired: { tone: "idle", text: "expired" },
  stopped: { tone: "idle", text: "stopped" },
  lost: { tone: "bad", text: "result unknown" },
};

export function commandChip(c: Pick<ElevatedCommand, "state" | "taskId" | "private">, own = true): { tone: ChipTone; text: string } {
  if (commandWaits(c)) return own ? { tone: "need", text: "needs you" } : { tone: "idle", text: "waiting" };
  if (c.state === "denied" && c.taskId === null && c.private !== true) return { tone: "idle", text: "canceled" };
  return ENDED[c.state] ?? { tone: "run", text: "running" };
}

/** Whether it is the viewer's (`account`, on a shared server): a machine's owner also lists everyone else's. */
export const commandOwn = (c: Pick<ElevatedCommand, "private" | "by">, account: number | undefined): boolean =>
  c.private !== true && (c.by === undefined || c.by.userId === account);

/** Whose it is, in a machine's list; null where its task alone says so. */
export function commandBy(c: Pick<ElevatedCommand, "taskId" | "private" | "by">, account: number | undefined): string | null {
  if (c.private === true) return "Private run";
  if (commandOwn(c, account)) return c.taskId === null ? "You" : null;
  return c.by === undefined || c.by.displayName === "" ? "Former member" : c.by.displayName;
}

/** Beside the title: time left to approve, time running, or how it ended and how long it took. */
export function commandMeta(c: ElevatedCommand, now: number): string | undefined {
  if (c.state === "pending") return c.rejected ? undefined : `expires ${relativeTime(c.expiresAt, now)}`;
  if (c.startedAt === null) return undefined;
  if (commandOpen(c)) {
    const s = Math.max(0, Math.floor((now - Date.parse(c.startedAt)) / 1000));
    return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
  }
  const took = duration(c.startedAt, c.endedAt);
  return [...(c.exitCode === null ? [] : [`exit ${c.exitCode}`]), ...(took === null ? [] : [`took ${took}`])].join(" · ");
}

/** What the person should know about how it stands. */
export function commandNote(c: Pick<ElevatedCommand, "state" | "taskId" | "overtime" | "offline">): string | null {
  const asked = c.taskId !== null;
  switch (c.state) {
    case "denied": return asked ? "You denied this. Nothing ran, and the agent was told." : "You canceled this. Nothing ran.";
    case "expired": return "Nobody answered in time. Nothing ran.";
    case "stopped": return `${c.overtime ? "Stage stopped this at its 30 minute limit." : "This was stopped."} Changes it already made stay.`;
    case "lost": return "Stage lost contact with the machine while this ran. Check the machine before running it again.";
  }
  return c.offline && c.state !== "pending" ? "The machine is offline. This may still be running there and catches up when it reconnects." : null;
}

/** How long an ended command keeps its panel: as long as the server keeps what it printed. */
const SHOW_ENDED = 3_600_000;

/** The command to show in full: the open one, else the one that ended last, for an hour. */
export function commandShown(commands: readonly ElevatedCommand[], now: number): ElevatedCommand | null {
  const open = commands.find(commandOpen);
  if (open !== undefined) return open;
  const [last] = commands;
  return last !== undefined && last.endedAt !== null && now - Date.parse(last.endedAt) < SHOW_ENDED ? last : null;
}

// Enrollment keys (GET /api/machines/enrollment-keys, ADR 0034): reusable keys that join unattended workers from an
// init script or a container's start command. Settings lists them; the new-key drawer shows a key once with the boot
// command. Rendering: components/EnrollmentKeys.tsx.
import type { EnrollmentKey, EnrollmentKeyInput, MachineUpdatePolicy, NewEnrollmentKey } from "../api/types.ts";
import { relativeTime } from "./format.ts";

export type KeyExpiry = "1y" | "90d" | "30d" | "never";

/** Expiry choices; the drawer suggests a year (a baked image keeps working until then) and allows never. */
export const KEY_EXPIRIES: readonly { value: KeyExpiry; label: string }[] = [
  { value: "1y", label: "1 year" },
  { value: "90d", label: "90 days" },
  { value: "30d", label: "30 days" },
  { value: "never", label: "Never" },
];

export const SUGGESTED_EXPIRY: KeyExpiry = "1y";

const DAY_MS = 86_400_000;
const EXPIRY_DAYS: Record<Exclude<KeyExpiry, "never">, number> = { "1y": 365, "90d": 90, "30d": 30 };

/** The expiry a choice sets at now (ISO); undefined for never. */
export function keyExpiresAt(choice: KeyExpiry, now: number = Date.now()): string | undefined {
  return choice === "never" ? undefined : new Date(now + EXPIRY_DAYS[choice] * DAY_MS).toISOString();
}

export type KeyPolicy = MachineUpdatePolicy | "default";

export const KEY_POLICIES: readonly { value: KeyPolicy; label: string }[] = [
  { value: "default", label: "Default" },
  { value: "off", label: "Off" },
  { value: "notify", label: "Notify" },
  { value: "auto", label: "Auto" },
];

/**
 * The create body from the drawer's fields. maxUses is the raw input: blank is no limit; anything but a whole number
 * of at least 1 is an error message.
 */
export function keyInput(fields: { label: string; expiry: KeyExpiry; maxUses: string; policy: KeyPolicy }, now: number = Date.now()): EnrollmentKeyInput | string {
  const input: EnrollmentKeyInput = {};
  const label = fields.label.trim();
  if (label !== "") input.label = label;
  const expiresAt = keyExpiresAt(fields.expiry, now);
  if (expiresAt !== undefined) input.expiresAt = expiresAt;
  const uses = fields.maxUses.trim();
  if (uses !== "") {
    if (!/^\d+$/.test(uses) || Number(uses) < 1) return "Machines must be a whole number of at least 1, or empty for no limit.";
    input.maxUses = Number(uses);
  }
  if (fields.policy !== "default") input.updatePolicy = fields.policy;
  return input;
}

const noun = (n: number) => `machine${n === 1 ? "" : "s"}`;

/** "2 machines", "1 of 3 machines"; re-joins are free, so this counts machines the key added. */
export function keyUsage(k: Pick<EnrollmentKey, "uses" | "maxUses">): string {
  return k.maxUses === null ? `${k.uses} ${noun(k.uses)}` : `${k.uses} of ${k.maxUses} ${noun(k.maxUses)}`;
}

/** The key's expiry as a row reads it, and whether it still joins machines. */
export function keyExpiry(k: Pick<EnrollmentKey, "expiresAt" | "expired" | "uses" | "maxUses">, now: number = Date.now()): { text: string; usable: boolean } {
  const usedUp = k.maxUses !== null && k.uses >= k.maxUses;
  if (k.expired || (k.expiresAt !== null && Date.parse(k.expiresAt) <= now)) return { text: "expired", usable: false };
  const text = k.expiresAt === null ? "never expires" : `expires ${relativeTime(k.expiresAt, now)}`;
  return { text: usedUp ? `${text} · used up (re-joins still work)` : text, usable: true };
}

/** What a machine runs on every boot: join (a no-op once joined) and run the worker in the foreground. */
export function keyBootCommand(k: Pick<NewEnrollmentKey, "command" | "cli">): string {
  return `${k.command} && ${k.cli} worker run`;
}

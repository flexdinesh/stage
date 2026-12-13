// The one-time "Get notified" ask (DESIGN.md "Notification ask"): after this device's first task launch, while
// its notifications are off. Stored per device in platform.storage.

import type { NotificationDelivery, PushState } from "../platform/index.ts";

export const NOTIFY_ASK_KEY = "stage-notify-ask";

/** `pending`: a launch happened and the ask waits for an answer. `done`: answered (either way); never ask again. */
export type NotifyAskStored = "pending" | "done";

export function parseNotifyAsk(raw: string | null): NotifyAskStored | null {
  return raw === "pending" || raw === "done" ? raw : null;
}

/** The stored value after a launch: the first launch arms the ask; an answer is never undone. */
export function afterLaunch(stored: NotifyAskStored | null): NotifyAskStored {
  return stored ?? "pending";
}

/**
 * What the ask offers, or null for no ask: `enable` turns notifications on from the click; `install` explains that
 * iOS needs the Home Screen app first. Blocked, insecure, unsupported and on never ask.
 */
export function notifyAskVariant(
  stored: NotifyAskStored | null,
  state: PushState | undefined,
  channel: NotificationDelivery["channel"],
): "enable" | "install" | null {
  if (stored !== "pending") return null;
  if (state === "off") return "enable";
  if (state === "ios-install" && channel !== "native") return "install";
  return null;
}

import type { NotificationDelivery, PushState } from "../platform/index.ts";

export type { PushState };

/** Website guide: push and installing stage on other devices, and the HTTPS address they need. */
export const HTTPS_DOCS_URL = "https://stage.hoplabs.dev/docs/guides/phone";

/** Notifications drawer footer for a push state; null when push is on (or not yet known). */
export function pushFooterNote(state: PushState | undefined, channel?: NotificationDelivery["channel"]): string | null {
  if (state === undefined || state === "on") return null;
  if (channel === "native") return "Notifications are off on this device";
  return state === "insecure" ? "Push needs HTTPS or localhost" : "Push is off on this device";
}

/**
 * Teams v1 (#903): a browser's Web Push delivers for one team at a time. The device intro names the team and, with
 * more than one membership, says that enabling here moves the browser from the other team.
 */
export function teamPushIntro(teamName: string, teamCount: number): string {
  const intro = `Web Push to this browser for the checked events in ${teamName}.`;
  return teamCount > 1 ? `${intro} A browser gets one team's notifications at a time; enabling here moves them from another team.` : intro;
}

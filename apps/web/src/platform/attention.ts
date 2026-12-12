import type { AppIdentity, Attention } from "@stage/app/platform";

export const FAVICON_IDLE = "/favicon.svg";
export const FAVICON_NEED = "/favicon-need.svg";

/**
 * Tab favicon: the yellow-step variant while anything needs input; idle while the count is unknown. `version` (the
 * server's icon version) makes a changed icon a new URL, so the tab shows it at once.
 */
export function faviconHref(needsInput: number | undefined, version?: string): string {
  const path = needsInput !== undefined && needsInput > 0 ? FAVICON_NEED : FAVICON_IDLE;
  return version === undefined || version === "" ? path : `${path}?v=${encodeURIComponent(version)}`;
}

export interface AttentionDeps {
  setFavicon: (href: string) => void;
  /** Installed-app icon badge; null where the Badging API does not exist. */
  badge: { set: (count: number) => Promise<void>; clear: () => Promise<void> } | null;
}

function setFavicon(href: string): void {
  const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
  if (link !== null && link.getAttribute("href") !== href) link.href = href;
}

const badgingApi = (): AttentionDeps["badge"] =>
  "setAppBadge" in navigator ? { set: (n) => navigator.setAppBadge(n), clear: () => navigator.clearAppBadge() } : null;

/**
 * Tab favicon swaps to its yellow-step variant, and the installed app icon shows the count. As the app identity it
 * follows the server's icon version. The tab title carries the name already (the app sets it).
 */
export function browserAttention(deps: AttentionDeps = { setFavicon, badge: badgingApi() }): Attention & AppIdentity {
  let count: number | undefined;
  let version: string | undefined;
  return {
    setNeedsInput(next) {
      count = next;
      deps.setFavicon(faviconHref(count, version));
      if (next === undefined || deps.badge === null) return;
      (next > 0 ? deps.badge.set(next) : deps.badge.clear()).catch(() => undefined);
    },
    set(identity) {
      if (identity.iconVersion === version) return;
      version = identity.iconVersion;
      deps.setFavicon(faviconHref(count, version));
    },
  };
}

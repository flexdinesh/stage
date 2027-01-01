import type { AppIdentity, AppIdentityInfo, Attention } from "@stage/app/platform";

export const FAVICON_IDLE = "/favicon.svg";
export const FAVICON_NEED = "/favicon-need.svg";

function iconHref(path: string, version?: string): string {
  return version === undefined || version === "" ? path : `${path}?v=${encodeURIComponent(version)}`;
}

/** Show the corner dot while anything needs input. Keep it off while the count is unknown. */
export function faviconHref(needsInput: number | undefined, version?: string): string {
  return iconHref(needsInput !== undefined && needsInput > 0 ? FAVICON_NEED : FAVICON_IDLE, version);
}

export interface AttentionDeps {
  setFavicon: (href: string) => void;
  setInstallIdentity: (identity: AppIdentityInfo, changed: boolean) => void;
  /** Installed-app icon badge; null where the Badging API does not exist. */
  badge: { set: (count: number) => Promise<void>; clear: () => Promise<void> } | null;
}

function setFavicon(href: string): void {
  const link = document.querySelector<HTMLLinkElement>('link[rel="icon"][type="image/svg+xml"]');
  if (link !== null && link.getAttribute("href") !== href) link.href = href;
}

function setInstallIdentity({ iconVersion, name }: AppIdentityInfo, changed: boolean): void {
  const touch = document.querySelector<HTMLLinkElement>('link[rel="apple-touch-icon"]');
  const href = iconHref("/icons/apple-touch-icon.png", iconVersion);
  if (touch !== null && touch.getAttribute("href") !== href) touch.href = href;
  const title = document.querySelector<HTMLMetaElement>('meta[name="apple-mobile-web-app-title"]');
  if (title !== null && title.content !== name) title.content = name;

  // Replacing the link prompts Chromium to recheck the manifest at its stable URL.
  // The initial page load already does this. The browser may still require approval.
  if (!changed) return;
  const manifest = document.querySelector<HTMLLinkElement>('link[rel="manifest"]');
  manifest?.replaceWith(manifest.cloneNode());
}

const badgingApi = (): AttentionDeps["badge"] =>
  "setAppBadge" in navigator ? { set: (n) => navigator.setAppBadge(n), clear: () => navigator.clearAppBadge() } : null;

/**
 * Tab favicon swaps to its dotted variant, and the installed app icon shows the count. As the app identity it
 * follows the server's icon version. The tab title carries the name already (the app sets it).
 */
export function browserAttention(deps: AttentionDeps = { setFavicon, setInstallIdentity, badge: badgingApi() }): Attention & AppIdentity {
  let count: number | undefined;
  let version: string | undefined;
  return {
    // Full-bleed: macOS cuts the tile itself.
    iconDownloadUrl: (v) => iconHref("/icons/icon-maskable-512.png", v),
    setNeedsInput(next) {
      count = next;
      deps.setFavicon(faviconHref(count, version));
      if (next === undefined || deps.badge === null) return;
      (next > 0 ? deps.badge.set(next) : deps.badge.clear()).catch(() => undefined);
    },
    set(identity) {
      if (identity.iconVersion === version) return;
      const changed = version !== undefined;
      version = identity.iconVersion;
      deps.setFavicon(faviconHref(count, version));
      deps.setInstallIdentity(identity, changed);
    },
  };
}

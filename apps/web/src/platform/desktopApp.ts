import type { DesktopApp } from "@stage/app/platform";

export interface DesktopAppDeps {
  /** A phone or tablet: no desktop app, and an unknown link shows an error there. */
  mobile: () => boolean;
  /** An installed web app window: the person chose where links open. */
  installed: () => boolean;
  navigation: () => string | undefined;
  referrer: () => string;
  origin: () => string;
  path: () => string;
  visible: () => boolean;
  /** Milliseconds since the page started loading. */
  age: () => number;
}

/** A page still signing in after this long is no longer a link just opened. */
const ARRIVAL_MS = 15_000;

/** iPadOS reports a Mac with a touch screen. */
const isMobile = () => /Android|iPhone|iPad|Mobile/i.test(navigator.userAgent) || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);

function navigationType(): string | undefined {
  const [entry] = performance.getEntriesByType("navigation");
  return entry instanceof PerformanceNavigationTiming ? entry.type : undefined;
}

/** Hands this tab's links to the desktop app; undefined on a device that cannot have it. */
export function browserDesktopApp(
  deps: DesktopAppDeps = {
    mobile: isMobile,
    installed: () => window.matchMedia("(display-mode: standalone), (display-mode: minimal-ui), (display-mode: window-controls-overlay)").matches,
    navigation: navigationType,
    referrer: () => document.referrer,
    origin: () => window.location.origin,
    path: () => window.location.pathname + window.location.search,
    visible: () => document.visibilityState === "visible",
    age: () => performance.now(),
  },
): DesktopApp | undefined {
  if (deps.mobile()) return undefined;
  // Read at startup: the app rewrites its address as it navigates.
  const fresh = deps.navigation() === "navigate" && !deps.installed() && !sameOrigin(deps.referrer(), deps.origin());
  let arrival = fresh ? deps.path() : null;
  return {
    takeArrival() {
      const path = arrival;
      arrival = null;
      return deps.visible() && deps.age() < ARRIVAL_MS ? path : null;
    },
  };
}

function sameOrigin(url: string, origin: string): boolean {
  return URL.canParse(url) && new URL(url).origin === origin;
}

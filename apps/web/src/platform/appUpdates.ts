import type { AppUpdates } from "@stage/app/platform";

const CHECK_MS = 60_000;

/**
 * The build an app page runs: its hashed script and stylesheet files, which change with the app's code. Null when the
 * page names none (a proxy's sign-in page, the Vite dev server), so it can't be compared.
 */
export function buildOf(html: string): string | null {
  const files = Array.from(html.matchAll(/<(?:script|link)\b[^>]*?\s(?:src|href)="(\/assets\/[^"]+)"/g), (match) => match[1]);
  return files.length === 0 ? null : files.toSorted().join(" ");
}

export interface AppUpdatesDeps {
  /** This page's HTML. Read once, at startup: lazy pages add their own files to it later. */
  page: () => string;
  /** The app page the server has now; null when it did not send one. */
  fetchPage: () => Promise<string | null>;
  /** Runs `check` whenever a newer build may be there. Returns a stop. */
  watch: (check: () => void) => () => void;
}

async function fetchPage(): Promise<string | null> {
  // Revalidates: the server answers 304 while the page is the same.
  const response = await fetch("/", { credentials: "same-origin", cache: "no-cache" });
  return response.ok ? response.text() : null;
}

/** On return to the app, every minute while it is visible, and when a page's file is gone (a newer server has none). */
function watch(check: () => void): () => void {
  const whenVisible = () => {
    if (document.visibilityState === "visible") check();
  };
  const timer = window.setInterval(whenVisible, CHECK_MS);
  document.addEventListener("visibilitychange", whenVisible);
  window.addEventListener("pageshow", whenVisible);
  window.addEventListener("vite:preloadError", check);
  return () => {
    window.clearInterval(timer);
    document.removeEventListener("visibilitychange", whenVisible);
    window.removeEventListener("pageshow", whenVisible);
    window.removeEventListener("vite:preloadError", check);
  };
}

/**
 * Finds a newer build by comparing this page with the one the server has now. The service worker can't tell: it caches
 * nothing and rarely changes with the app.
 */
export function browserAppUpdates(deps: Partial<AppUpdatesDeps> = {}): AppUpdates {
  const { page, fetchPage: load, watch: start }: AppUpdatesDeps = { page: () => document.documentElement.outerHTML, fetchPage, watch, ...deps };
  const running = buildOf(page());
  const listeners = new Set<() => void>();
  let served = running;
  let dismissed: string | null = null;
  let checking = false;
  let stop: (() => void) | null = null;
  const ready = () => served !== running && served !== dismissed;

  function update(change: () => void) {
    const before = ready();
    change();
    if (ready() !== before) for (const listener of listeners) listener();
  }

  async function check() {
    if (checking) return;
    checking = true;
    try {
      const html = await load();
      const build = html === null ? null : buildOf(html);
      if (build !== null) update(() => void (served = build));
    } catch {
      // Offline or restarting: the next check retries.
    } finally {
      checking = false;
    }
  }

  return {
    ready,
    dismiss: () => update(() => void (dismissed = served)),
    subscribe(listener) {
      listeners.add(listener);
      if (running !== null) stop ??= start(() => void check());
      return () => {
        listeners.delete(listener);
        if (listeners.size > 0) return;
        stop?.();
        stop = null;
      };
    },
  };
}

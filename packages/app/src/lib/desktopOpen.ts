// Opening this browser's Stage links in the desktop app (DESIGN.md "Open in desktop app"). No setting: a browser
// remembers whether the app really opened, which only the app can say (docs/api/desktop.md).
import type { PreferenceStorage } from "../platform/index.ts";
import { parseStageRef } from "./refs.ts";

export const DESKTOP_OPEN_KEY = "stage-desktop-open";

/** `on`: the app opened from this browser, so links go there. `off`: it did not, or the person kept links here. */
export type DesktopOpenStored = "on" | "off";

export function parseDesktopOpen(raw: string | null): DesktopOpenStored | null {
  return raw === "on" || raw === "off" ? raw : null;
}

/** Whether a link opened in this browser goes to the app by itself; an unknown browser tries once, while the app is in use. */
export function opensByItself(stored: DesktopOpenStored | null, recent: boolean): boolean {
  return stored === "on" || (stored === null && recent);
}

/** Whether an app path is a record's page, the only pages that go to the app. */
export function isRecordPath(path: string): boolean {
  const ref = parseStageRef(`http://stage${path}`);
  return ref !== null && ref.kind !== "session";
}

/** The path without the one-time code of the browser that handed the link over, and that code. */
export function splitOpenCode(path: string): { path: string; code: string | null } {
  const match = /[?&]open=([A-Z2-7]+)$/.exec(path);
  return match === null ? { path, code: null } : { path: path.slice(0, match.index), code: match[1] ?? null };
}

/** `first`: opened, and links follow from now on. `missed`: asked for, and the app did not answer. */
export type DesktopOpenCard = "first" | "opened" | "missed" | "kept";

export interface DesktopOpenState {
  stored: DesktopOpenStored | null;
  card: DesktopOpenCard | null;
  /** A click waits for the app. */
  busy: boolean;
}

/** The app is late after this long; an answer still counts until the code expires. */
const MISSED_MS = 15_000;
const EXPIRES_MS = 120_000;
const KEPT_MS = 8_000;

export interface DesktopOpenDeps {
  storage: PreferenceStorage;
  /** Makes the app's link to a path, with its one-time code. */
  create: (path: string) => Promise<{ code: string; link: string }>;
  /** Whether the app answered; null once the code is gone. */
  opened: (code: string) => Promise<boolean | null>;
  openApp: (link: string) => void;
  wait: (ms: number) => Promise<void>;
}

export type DesktopOpener = ReturnType<typeof desktopOpener>;

export function desktopOpener({ storage, create, opened, openApp, wait }: DesktopOpenDeps) {
  let state: DesktopOpenState = { stored: parseDesktopOpen(storage.get(DESKTOP_OPEN_KEY)), card: null, busy: false };
  /** The latest open; an older one, or one the person turned down, says nothing. */
  let run = 0;
  let page: string | null = null;
  const listeners = new Set<() => void>();
  const set = (next: Partial<DesktopOpenState>) => {
    state = { ...state, ...next };
    for (const listener of listeners) listener();
  };
  const save = (stored: DesktopOpenStored) => {
    storage.set(DESKTOP_OPEN_KEY, stored);
    return stored;
  };
  return {
    state: () => state,
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    /** Hands `path` to the app and learns from its answer. `auto`: nobody clicked, so a miss stays silent. */
    async open(path: string, auto: boolean): Promise<void> {
      const mine = ++run;
      const missed = () => set({ stored: save("off"), busy: false, card: auto ? null : "missed" });
      set({ busy: !auto, card: null });
      let code: string;
      try {
        const made = await create(path);
        if (mine !== run) return;
        code = made.code;
        openApp(made.link);
      } catch {
        // The server did not answer: nothing learned about the app.
        if (mine === run) set({ busy: false, card: auto ? null : "missed" });
        return;
      }
      for (let waited = 0; waited < EXPIRES_MS; ) {
        const step = waited < MISSED_MS ? 1000 : 5000;
        await wait(step);
        waited += step;
        const answer = await opened(code).catch(() => false);
        if (mine !== run) return;
        if (answer === true) {
          const card = state.stored === "on" ? "opened" : "first";
          set({ stored: save("on"), busy: false, card });
          return;
        }
        if (answer === null) {
          if (waited < MISSED_MS) missed();
          return;
        }
        if (waited === MISSED_MS) missed();
      }
    },
    /** Links stay in this browser until the button opens the app again. */
    keep() {
      const mine = ++run;
      set({ stored: save("off"), busy: false, card: "kept" });
      void wait(KEPT_MS).then(() => {
        if (mine === run && state.card === "kept") set({ card: null });
      });
    },
    /** The page shown now: a card goes with the page it appeared on. */
    visit(path: string) {
      if (page !== null && page !== path && state.card !== null) set({ card: null });
      page = path;
    },
  };
}

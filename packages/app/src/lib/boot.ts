// What the startup screen stands in for before anything about the server or the account is known. Pure, so the
// pre-React script (packages/app/boot/start.ts) and BootScreen decide alike.
import { LOGIN_PATH, grantKind } from "./accessPaths.ts";
import { isTabPage } from "./scope.ts";

/** Device preference: how the last start settled. Holds layout facts only, never who signed in or to what. */
export const BOOT_KEY = "stage-boot";

/** `app`: the app frame; `login`: the sign-in form; `plain`: the brand alone (a first visit, a single-use link). */
export type BootKind = "app" | "login" | "plain";

export interface BootRecord {
  kind: BootKind;
  /** The sidebar has a team switcher. */
  team: boolean;
  /** A project filter is on. */
  scoped: boolean;
}

export function parseBoot(value: string | null): BootRecord {
  const [kind, ...flags] = (value ?? "").split(" ");
  return {
    kind: kind === "app" || kind === "login" ? kind : "plain",
    team: flags.includes("team"),
    scoped: flags.includes("scoped"),
  };
}

export function formatBoot({ kind, team = false, scoped = false }: { kind: BootKind; team?: boolean; scoped?: boolean }): string {
  return [kind, team ? "team" : "", scoped ? "scoped" : ""].filter((part) => part !== "").join(" ");
}

/** The route decides first: a single-use link and the sign-in page never show the app frame. */
export function bootKind(record: BootRecord, pathname: string): BootKind {
  if (grantKind(pathname) !== null) return "plain";
  if (pathname.toLowerCase().replace(/\/+$/, "") === LOGIN_PATH) return "login";
  return record.kind;
}

/** Pages whose skeleton is prerendered into index.html, each with a path that shows it. */
export const BOOT_PAGES = {
  dashboard: "/",
  tasks: "/tasks",
  task: "/tasks/1",
  trees: "/trees",
  schedules: "/schedules",
  projects: "/projects",
} as const;

export type BootPage = keyof typeof BOOT_PAGES;

/** The prerendered page for a path inside the app; null for the rest, which wait for the app to load. */
export function bootPage(pathname: string): BootPage | null {
  const path = pathname.replace(/\/+$/, "") || "/";
  if (/^\/tasks\/\d+$/.test(path)) return "task";
  switch (path) {
    case "/": return "dashboard";
    case "/tasks": return "tasks";
    case "/trees": return "trees";
    case "/schedules": return "schedules";
    case "/projects": return "projects";
    default: return null;
  }
}

/** The phone chrome a path shows: a tab page's own strip title, or `other` for a stacked page's. Tab pages share `strip:tabs`. */
export type BootStrip = `strip:${string}`;

export function bootStrip(pathname: string): BootStrip {
  return isTabPage(pathname) ? `strip:${bootNav(pathname) ?? "/"}` : "strip:other";
}

/** What the sidebar keeps under More, in order. */
export const MORE_PATHS = ["/machines", "/agent-setup", "/snippets", "/notes", "/stats"] as const;

/** Device preference: "open" while the sidebar's More is unfolded. */
export const MORE_KEY = "stage-more";
export const MORE_OPEN = "open";

/** The navigation entry a path belongs to; null for a page without one. */
export function bootNav(pathname: string): string | null {
  if (pathname === "/" || pathname === "") return "/";
  return ["/tasks", "/trees", "/schedules", ...MORE_PATHS].find((to) => pathname === to || pathname.startsWith(`${to}/`)) ?? null;
}

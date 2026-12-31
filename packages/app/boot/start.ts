// Runs in index.html before the app's code: fills #root with the startup skeleton this device is about to need. React
// replaces it with the same frame (src/components/boot/BootScreen.tsx). The hosts store these preferences in
// localStorage under their own names (DEVICE_PREFERENCES).
import { BOOT_KEY, MORE_KEY, MORE_OPEN, MORE_PATHS, bootKind, bootNav, bootPage, bootStrip, parseBoot } from "../src/lib/boot.ts";
import { SIDEBAR_WIDTH_KEY, clampSidebarWidth, parseSidebarWidth, sidebarMaxWidth } from "../src/lib/sidebarWidth.ts";
import { splitTeamPath } from "../src/lib/teamScope.ts";

/** Set by plugin.ts. The desktop window shows no history arrows of its own. */
declare const DESKTOP: boolean;

/** As the browser host's browserHistoryControls: a tab has its own arrows, an installed app window does not. */
const ownArrows = () => !DESKTOP && (matchMedia("(display-mode: browser)").matches || matchMedia("(display-mode: minimal-ui)").matches);

function read(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function copy(name: string): DocumentFragment | null {
  const template = document.getElementById(`boot-${name}`);
  return template instanceof HTMLTemplateElement ? document.importNode(template.content, true) : null;
}

/** The frame is prerendered at the Dashboard: give its current entry's look to the one for `to`, if it has one. */
function setCurrent(frame: DocumentFragment, to: string | null) {
  if (to === "/") return;
  for (const nav of frame.querySelectorAll('nav[aria-label="Main"]')) {
    const from = nav.querySelector('a[aria-current="page"]');
    const other = nav.querySelector("a:not([aria-current])");
    if (from === null || other === null) continue;
    const [current, idle] = [from.className, other.className];
    from.className = idle;
    from.removeAttribute("aria-current");
    const next = to === null ? null : nav.querySelector(`a[href="${to}"]`);
    if (next === null) continue;
    next.className = current;
    next.setAttribute("aria-current", "page");
  }
}

function start(root: HTMLElement) {
  const path = splitTeamPath(location.pathname).rest;
  const record = parseBoot(read(BOOT_KEY));
  const kind = bootKind(record, path);
  const frame = copy(kind);
  if (frame === null) return;
  if (kind === "app") {
    const strip = bootStrip(path);
    const stacked = strip === "strip:other";
    const page = bootPage(path);
    const content = page === null ? null : copy(`page-${page}`);
    const main = frame.querySelector("main");
    if (main !== null) {
      if (content !== null) main.append(content);
      main.dataset.sheet = stacked ? "stack" : "tab";
    }
    const keep = new Set<string>([record.scoped ? "scoped" : "all", record.team ? "team" : "", ownArrows() ? "" : "arrows", strip, stacked ? "" : "strip:tabs"]);
    const more = read(MORE_KEY) === MORE_OPEN;
    for (const to of MORE_PATHS) if (more || bootNav(path) === to) keep.add(`more:${to}`);
    for (const part of frame.querySelectorAll("[data-boot]")) {
      if (!keep.has(part.getAttribute("data-boot") ?? "")) part.remove();
    }
    setCurrent(frame, bootNav(path));
    const shell = frame.querySelector('[style*="--sidebar-width"]');
    if (shell instanceof HTMLElement) {
      const width = clampSidebarWidth(parseSidebarWidth(read(SIDEBAR_WIDTH_KEY)), sidebarMaxWidth(document.documentElement.clientWidth));
      shell.style.setProperty("--sidebar-width", `${width}px`);
    }
  }
  root.append(frame);
}

const root = document.getElementById("root");
if (root !== null) start(root);

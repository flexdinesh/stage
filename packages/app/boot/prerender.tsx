// index.html's startup skeletons: BootScreen's own frames as markup, rendered at build time, so they are the real
// layout and pages. Anything that depends on the device is left to start.ts.
import { renderToStaticMarkup } from "react-dom/server";
import { BrandFrame } from "../src/components/access/BrandFrames.tsx";
import { BootApp, BootLogin } from "../src/components/boot/BootScreen.tsx";
import { BOOT_PAGES, type BootPage } from "../src/lib/boot.ts";
import { bootPlatform } from "../src/platform/bootPlatform.ts";
import type { Platform } from "../src/platform/index.ts";
import { PlatformProvider } from "../src/platform/context.tsx";

export interface BootMarkup {
  /** The app frame around an empty `<main>`. */
  app: string;
  pages: Record<BootPage, string>;
  login: string;
  plain: string;
}

const platform: Platform = bootPlatform({
  storage: { get: () => null, set() {} },
  links: { executionDestination: () => null, stageLink: (path) => path, openExternal() {}, openApp() {} },
});

/** Splits the app at its one `<main>`: the frame is the same around every page. */
function split(html: string): { frame: string; page: string } {
  const open = html.indexOf("<main");
  const start = html.indexOf(">", open) + 1;
  const end = html.lastIndexOf("</main>");
  if (open === -1 || end < start) throw new Error("startup skeleton: the layout has no <main>");
  return { frame: html.slice(0, start) + html.slice(end), page: html.slice(start, end) };
}

const app = (path: string) => split(renderToStaticMarkup(
  <PlatformProvider platform={platform}><BootApp path={path} team note={null} prerender /></PlatformProvider>,
));

export function prerender({ desktop }: { desktop: boolean }): BootMarkup {
  const { dashboard, tasks, task, trees, schedules, projects } = BOOT_PAGES;
  return {
    app: app(dashboard).frame,
    pages: {
      dashboard: app(dashboard).page,
      tasks: app(tasks).page,
      task: app(task).page,
      trees: app(trees).page,
      schedules: app(schedules).page,
      projects: app(projects).page,
    },
    login: renderToStaticMarkup(<div inert aria-busy="true"><BootLogin desktop={desktop} /></div>),
    plain: renderToStaticMarkup(<BrandFrame />),
  };
}

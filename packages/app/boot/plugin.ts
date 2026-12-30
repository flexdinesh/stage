// Vite plugin for the hosts' builds: puts the startup skeletons (prerender.tsx) and the script that shows one (start.ts)
// into the page at its marker. Development serves the page without them.
import { fileURLToPath } from "node:url";
import { build, runnerImport, type Plugin } from "vite";
import type { BootMarkup, prerender } from "./prerender.tsx";

const MARKER = "<!--stage-boot-->";
const SCRIPT = "boot.js";
const file = (name: string) => fileURLToPath(new URL(name, import.meta.url));

async function markup(desktop: boolean): Promise<BootMarkup> {
  const { module } = await runnerImport<{ prerender: typeof prerender }>(file("./prerender.tsx"), {
    configFile: false,
    root: file(".."),
    logLevel: "error",
  });
  return module.prerender({ desktop });
}

async function startScript(desktop: boolean): Promise<string> {
  const result = await build({
    configFile: false,
    logLevel: "error",
    define: { DESKTOP: JSON.stringify(desktop) },
    build: {
      write: false,
      modulePreload: false,
      rolldownOptions: { input: file("./start.ts"), output: { format: "iife" } },
    },
  });
  for (const { output } of Array.isArray(result) ? result : "output" in result ? [result] : []) return output[0].code.trim();
  throw new Error("startup skeleton: start.ts built nothing");
}

const template = (name: string, html: string) => `<template id="boot-${name}">${html}</template>`;

/** The fonts the skeleton's text uses, fetched with the page instead of after the style sheet. */
const FONTS = /\/(?:geist|jetbrains-mono)-latin-wght-normal[^/]*\.woff2$/;

/** `desktop`: draw the desktop app's frames, and load the script as a file (its CSP allows no inline script). */
export function bootSkeleton({ desktop = false }: { desktop?: boolean } = {}): Plugin {
  let html = "";
  let script = "";
  return {
    name: "stage-boot",
    apply: "build",
    async buildStart() {
      const [frames, code] = await Promise.all([markup(desktop), startScript(desktop)]);
      script = code;
      html = [
        template("app", frames.app),
        ...Object.entries(frames.pages).map(([page, content]) => template(`page-${page}`, content)),
        template("login", frames.login),
        template("plain", frames.plain),
        desktop ? `<script src="/${SCRIPT}"></script>` : `<script>${script.replaceAll("</", "<\\/")}</script>`,
      ].join("\n    ");
    },
    generateBundle() {
      if (desktop) this.emitFile({ type: "asset", fileName: SCRIPT, source: script });
    },
    transformIndexHtml: {
      order: "post",
      handler(page, { bundle, filename }) {
        if (!page.includes(MARKER)) throw new Error(`startup skeleton: ${filename} has no ${MARKER}`);
        const fonts = desktop ? [] : Object.keys(bundle ?? {}).filter((name) => FONTS.test(name));
        return {
          html: page.replace(MARKER, () => html),
          tags: fonts.map((name) => ({
            tag: "link",
            attrs: { rel: "preload", as: "font", type: "font/woff2", crossorigin: true, href: `/${name}` },
            injectTo: "head" as const,
          })),
        };
      },
    },
  };
}

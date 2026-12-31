import { createContext, useContext } from "react";
import type { BootStrip } from "../../lib/boot.ts";

/** Set while the app renders as the startup skeleton (BootScreen): nothing answers and nothing may act. */
export interface Boot {
  /** Hold the team switcher's place in the sidebar. */
  team: boolean;
  /** What a slow start waits for; null until it is slow. */
  note: string | null;
  /**
   * Rendering index.html's markup, before this device's preferences are known: parts that depend on them render every
   * variant, marked `data-boot`, and the start script (packages/app/boot/start.ts) keeps the ones that apply.
   */
  prerender: boolean;
}

export const BootContext = createContext<Boot | null>(null);
export const useBoot = () => useContext(BootContext);

/**
 * Marks one variant of a part for the start script: kept when the device's boot record has it ("all": not scoped), or,
 * for the sidebar's history arrows, when the window has none of its own; `strip:…` when the path shows that phone strip,
 * and `more:…` when the sidebar shows that row under More.
 */
export const bootVariant = (boot: Boot | null, variant: "team" | "scoped" | "all" | "arrows" | `more:${string}` | BootStrip): { "data-boot"?: string } =>
  boot?.prerender === true ? { "data-boot": variant } : {};

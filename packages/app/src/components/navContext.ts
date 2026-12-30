import { createContext, type ReactNode } from "react";

/**
 * One step of a page's location (project / tree / task); `to` makes it a link. `icon` is the step's kind glyph (the
 * tree's network, the task glyph) at 12px, kept on one line with the label's first word.
 */
export interface TrailSegment {
  label: string;
  to?: string;
  icon?: ReactNode;
}

/** Names the current history entry for the history list; null outside the app shell. */
export const NavLabelContext = createContext<((label: string) => void) | null>(null);

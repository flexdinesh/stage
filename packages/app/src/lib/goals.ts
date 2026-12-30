// Goals (ADR 0037): what a person wants done, ticked by hand. Nothing here finishes a goal; the page offers it.
import type { Goal } from "../api/types.ts";

type Ticks = Pick<Goal, "doneAt"> & { items: readonly Pick<Goal["items"][number], "doneAt">[] };

/** "1 of 4", or null for a goal without items. */
export function goalProgress(g: Ticks): string | null {
  return g.items.length === 0 ? null : `${g.items.filter((i) => i.doneAt !== null).length} of ${g.items.length}`;
}

/** Every item is ticked and the goal is not: offer to finish it. */
export const readyToFinish = (g: Ticks): boolean => g.doneAt === null && g.items.length > 0 && g.items.every((i) => i.doneAt !== null);

/** Item titles from a text box, one per line. */
export const itemLines = (text: string): string[] => text.split("\n").map((l) => l.trim()).filter((l) => l !== "");

/** `/goals?new=1` opens the New goal drawer. */
export const NEW_GOAL_PARAM = "new";
export const NEW_GOAL_PATH = `/goals?${NEW_GOAL_PARAM}=1`;

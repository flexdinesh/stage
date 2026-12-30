import type { ReactNode } from "react";
import { groupByDay } from "../lib/format.ts";
import { EmptyState, ListDivider } from "./ui.tsx";

/**
 * Ended work by the local day it ended (the Completed views): a day band over each day's rows, in the given order
 * (newest first). Days carry no count: the last one may go on in the next page. The first band shares the panel
 * header's rule.
 */
export function DayGroups<T>({
  items,
  at,
  emptyText,
  children,
}: {
  items: readonly T[];
  /** When the item ended. */
  at: (item: T) => string | null;
  emptyText: string;
  /** One day's rows. */
  children: (rows: T[]) => ReactNode;
}) {
  if (items.length === 0) return <EmptyState inset>{emptyText}</EmptyState>;
  return groupByDay(items.map((item) => ({ item, at: at(item) ?? "" }))).map((day) => (
    <section key={day.label} aria-label={day.label} className="first:-mt-px">
      <ListDivider>{day.label}</ListDivider>
      {children(day.items.map((d) => d.item))}
    </section>
  ));
}

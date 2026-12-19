// Loading is one wait to a person, however many components take part: the startup screen, the layout, a page's chunk,
// then its data. The clock keeps the wait's start across those hand-offs, so a skeleton that replaces another one is
// visible at once instead of hiding again for its first moments.

/** A skeleton stays hidden this long, so a fast load shows only the finished view. */
export const REVEAL_MS = 200;
/** A new skeleton this soon after the last one left continues the same wait. */
const GRACE_MS = 100;

export interface SkeletonClock {
  /** When the wait that a skeleton appearing at `now` belongs to began. */
  since(now: number): number;
  /** A skeleton mounted. */
  join(now: number): void;
  /** A skeleton unmounted. */
  leave(now: number): void;
}

/** The first wait of a page view began at 0: index.html already shows the startup skeleton. */
export function skeletonClock(): SkeletonClock {
  let start = 0;
  let live = 0;
  let endedAt = Number.POSITIVE_INFINITY;
  const since = (now: number) => (live > 0 || now - endedAt <= GRACE_MS ? start : now);
  return {
    since,
    join(now) {
      start = since(now);
      live++;
    },
    leave(now) {
      live--;
      if (live === 0) endedAt = now;
    },
  };
}

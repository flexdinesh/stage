/** Gap between a control and its list. */
const GAP = 4;
/** Room kept between the list and the edge of the visible area. */
const EDGE = 8;
const MIN_WIDTH = 280;
export const LIST_MAX_HEIGHT = 344;
/** With this much room (or the whole list) under the control, a list has no reason to open anywhere else. */
const COMFORTABLE = 260;
/** Three rows: a list never gets shorter than this, whatever the browser says about the room. */
export const LIST_MIN_HEIGHT = 148;

export type ListSide = "down" | "up";

/** The control and the visible area, in layout-viewport px (as `getBoundingClientRect` and fixed boxes use). */
export interface ListSpace {
  anchorLeft: number;
  anchorRight: number;
  anchorTop: number;
  anchorBottom: number;
  viewTop: number;
  viewBottom: number;
  /** The box fixed elements are placed in. */
  layoutWidth: number;
  layoutHeight: number;
}

export interface ListBox {
  left: number;
  width: number;
  top?: number;
  bottom?: number;
  maxHeight: number;
}

/**
 * The top and bottom of what can be seen. Only an on-screen keyboard or a pinch zoom makes that less than the layout
 * viewport, and only a focused text field has a keyboard. Without either, the visual viewport is ignored: iPadOS can
 * keep reporting a keyboard's height after it closed.
 */
export function visibleArea(v: { layoutHeight: number; visual: { top: number; height: number; scale: number } | null; textFocused: boolean }): { top: number; bottom: number } {
  if (v.visual === null || (!v.textFocused && v.visual.scale <= 1.01)) return { top: 0, bottom: v.layoutHeight };
  return { top: v.visual.top, bottom: v.visual.top + v.visual.height };
}

const below = (s: ListSpace) => s.viewBottom - s.anchorBottom - GAP - EDGE;
const above = (s: ListSpace) => s.anchorTop - GAP - EDGE - s.viewTop;

/**
 * How far to scroll the form up so a list `want` tall fits under its control: only the missing room, at most `left`.
 * Zero when it fits, and when even all of `left` would leave more room above (then it opens there), unless its side is
 * already `fixed` below.
 */
export function scrollForRoom(s: ListSpace, want: number, left: number, fixed: boolean): number {
  const missing = Math.min(want, COMFORTABLE) - below(s);
  if (missing <= 0 || left <= 0) return 0;
  if (missing > left && !fixed && below(s) + left < above(s)) return 0;
  return Math.min(missing, left);
}

/** Under the control when the list fits there comfortably, else the roomier side. Chosen once per opening. */
export function chooseSide(s: ListSpace, want: number): ListSide {
  return below(s) >= Math.min(want, COMFORTABLE) || below(s) >= above(s) ? "down" : "up";
}

/** The fixed box of a list on `side`: as wide as its control (at least 280px), kept inside the window. */
export function placeList(s: ListSpace, side: ListSide, minHeight: number): ListBox {
  const width = Math.min(Math.max(s.anchorRight - s.anchorLeft, MIN_WIDTH), s.layoutWidth - 2 * EDGE);
  // Left-aligned with the control; right-aligned when wider than the room to its right.
  const right = Math.min(s.anchorRight, s.layoutWidth - EDGE);
  const left = s.anchorLeft + width <= s.layoutWidth - EDGE ? s.anchorLeft : Math.max(EDGE, right - width);
  const height = (room: number) => Math.max(minHeight, Math.min(LIST_MAX_HEIGHT, room));
  if (side === "down") return { left, width, top: s.anchorBottom + GAP, maxHeight: height(below(s)) };
  // Over a keyboard that covers the control, the list stands on the keyboard.
  const end = Math.min(s.anchorTop - GAP, s.viewBottom - EDGE);
  return { left, width, bottom: s.layoutHeight - end, maxHeight: height(end - EDGE - s.viewTop) };
}

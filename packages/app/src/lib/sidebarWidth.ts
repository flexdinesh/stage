export const SIDEBAR_WIDTH_KEY = "stage-sidebar-width";
export const SIDEBAR_DEFAULT_WIDTH = 248;
export const SIDEBAR_MIN_WIDTH = 208;
export const SIDEBAR_WIDTH_STEP = 16;

const SIDEBAR_MAX_WIDTH = 440;
const CONTENT_MIN_WIDTH = 776;

/** Preserve the main column's space at the laptop breakpoint as the navigation grows. */
export function sidebarMaxWidth(shellWidth: number): number {
  return Math.min(SIDEBAR_MAX_WIDTH, Math.max(SIDEBAR_DEFAULT_WIDTH, shellWidth - CONTENT_MIN_WIDTH));
}

export function clampSidebarWidth(width: number, maxWidth: number): number {
  return Math.min(maxWidth, Math.max(SIDEBAR_MIN_WIDTH, Math.round(width)));
}

export function parseSidebarWidth(value: string | null): number {
  if (value === null || !/^\d+$/.test(value)) return SIDEBAR_DEFAULT_WIDTH;
  const width = Number(value);
  return width >= SIDEBAR_MIN_WIDTH && width <= SIDEBAR_MAX_WIDTH ? width : SIDEBAR_DEFAULT_WIDTH;
}

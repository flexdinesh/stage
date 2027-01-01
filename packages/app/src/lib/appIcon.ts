// The server's app icon as Settings previews it: the same geometry the server draws (server/internal/appicon), from
// the palette and the resolved choice the API returns, so a pick shows before the server answers.
import type { AppIcon, AppIconSettings, AppIconStyle, AppIconSwatch } from "../api/types.ts";

/** What an icon draws: never the `default` style (that resolves to one of the others). */
export interface DrawnIcon {
  style: Exclude<AppIconStyle, "default">;
  /** The tile's swatch (Ink under the `badge` style). */
  tile: AppIconSwatch;
  /** A development server's icon: the DEV band across the bottom, no badge. */
  dev: boolean;
  /** Badge fill and text; null without a badge. */
  badge: { fill: string; text: string; initials: string } | null;
}

export const STYLE_OPTIONS: readonly { value: AppIconStyle; label: string; short: string }[] = [
  { value: "default", label: "Default", short: "Default" },
  { value: "tile", label: "Tile", short: "Tile" },
  { value: "badge", label: "Badge", short: "Badge" },
  { value: "tile_badge", label: "Tile + badge", short: "Both" },
];

export const MAX_INITIALS = 3;

/** The app's own name; a server's optional suffix follows it ("Stage · work"). */
export const APP_NAME = "Stage";
/** The same on a development server. */
export const DEV_APP_NAME = "Stage Dev";
/** The server caps the suffix at this many characters. */
export const MAX_NAME_SUFFIX = 32;

/** The suffix as the server stores it: trimmed, runs of whitespace as one space. */
export function normalizeSuffix(input: string): string {
  return input.split(/\s+/).filter((w) => w !== "").join(" ");
}

/** The app name for a suffix: "Stage", or "Stage · work"; `base` is the server's own name. */
export function appName(suffix: string, base: string = APP_NAME): string {
  const s = normalizeSuffix(suffix);
  return s === "" ? base : `${base} · ${s}`;
}

/** Initials as typed: uppercase A-Z and 0-9 only, at most three. */
export function cleanInitials(input: string): string {
  return input
    .toUpperCase()
    .replace(/[^A-Z0-9]/g, "")
    .slice(0, MAX_INITIALS);
}

export const hasBadge = (style: AppIconStyle): boolean => style === "badge" || style === "tile_badge";

const asDrawnStyle = (style: AppIconStyle): DrawnIcon["style"] => (style === "default" ? "tile" : style);

function swatchOf(palette: readonly AppIconSwatch[], id: string): AppIconSwatch | undefined {
  return palette.find((s) => s.id === id) ?? palette[0];
}

/**
 * Resolves `choice` the way the server does: a development server draws its own icon; the default draws
 * `icon.defaultDrawn`; "" initials derive from the label.
 */
export function drawIcon(icon: Pick<AppIcon, "palette" | "defaultDrawn" | "autoInitials" | "devSwatch">, choice: AppIconSettings): DrawnIcon | null {
  if (icon.devSwatch) return { style: "tile", tile: icon.devSwatch, dev: true, badge: null };
  const drawn =
    choice.style === "default"
      ? icon.defaultDrawn
      : { style: choice.style, color: choice.color, initials: hasBadge(choice.style) ? choice.initials || icon.autoInitials : "" };
  const style = asDrawnStyle(drawn.style);
  const ink = icon.palette[0];
  const swatch = swatchOf(icon.palette, drawn.color);
  if (ink === undefined || swatch === undefined) return null;
  const tile = style === "badge" ? ink : swatch;
  let badge: DrawnIcon["badge"] = null;
  if (style === "tile_badge") badge = { fill: swatch.fg, text: swatch.tile, initials: drawn.initials };
  if (style === "badge") {
    const paper = swatchOf(icon.palette, "paper");
    const on = swatch.id === ink.id && paper !== undefined ? paper : swatch;
    badge = { fill: on.tile, text: on.fg, initials: drawn.initials };
  }
  return { style, tile, dev: false, badge };
}

/** Badge text size in icon units: the server fits the widest initials to 74% of the 240-unit plate, at most 78. */
export function badgeFontSize(initials: string): number {
  // Geist Black capitals and digits average about 0.68em wide.
  return Math.min(78, (240 * 0.74) / (Math.max(initials.length, 1) * 0.68));
}

/** The picks a style change implies: a badge cannot sit on Ink-on-Ink, and leaving the default shows a color. */
export function withStyle(current: AppIconSettings, style: AppIconStyle, palette: readonly AppIconSwatch[]): AppIconSettings {
  const ink = palette[0]?.id;
  const firstColor = palette[3]?.id ?? palette[1]?.id;
  const needsColor = style !== "default" && current.color === ink && (style === "badge" || current.style === "default");
  return { ...current, style, color: needsColor && firstColor !== undefined ? firstColor : current.color };
}

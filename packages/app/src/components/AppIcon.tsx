// Settings > General > App identity: this server's app name and icon in the dock, tab strip and desktop app (DESIGN.md
// "Brand mark"). Picks apply at once; the preview draws them before the server answers, with the server's own geometry.
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { keys, useAppIcon, useSetAppIcon, useSetAppName } from "../api/queries.ts";
import type { AppIcon, AppIconSettings, AppIconStyle } from "../api/types.ts";
import {
  APP_NAME,
  appName,
  badgeFontSize,
  cleanInitials,
  drawIcon,
  hasBadge,
  isLightTile,
  MAX_INITIALS,
  MAX_NAME_SUFFIX,
  normalizeSuffix,
  STYLE_OPTIONS,
  withStyle,
  type DrawnIcon,
} from "../lib/appIcon.ts";
import { usePlatform } from "../platform/context.tsx";
import { useSharedAccount } from "./access/SessionContext.ts";
import { Button, ErrorText, Field, FieldGroup, Hint, Input, Panel, QueryState, Segmented, SwatchPicker, linkClass } from "./ui.tsx";

const NEED = "#e3c341";
/** Initials typed apply after this pause (or on blur). */
const INITIALS_DELAY_MS = 450;

/** The app icon at `size` px: the tile, the three steps and the optional initials plate (512-unit geometry). */
export function AppIconArt({ drawn, size }: { drawn: DrawnIcon; size: number }) {
  const { tile, badge } = drawn;
  // A badge is a plate under the steps; the steps lift to keep the glyph centered.
  const lift = badge === null ? 0 : 56;
  return (
    <svg width={size} height={size} viewBox="0 0 512 512" aria-hidden className="block shrink-0">
      <rect width="512" height="512" fill={tile.tile} />
      <rect x="96" y={308 - lift} width="320" height="56" fill={tile.fg} />
      <rect x="146" y={228 - lift} width="220" height="56" fill={tile.fg} opacity={0.72} />
      <rect x="196" y={148 - lift} width="120" height="56" fill={tile.step} opacity={tile.stepOpacity} />
      {badge === null ? null : (
        <>
          <rect x="136" y="332" width="240" height="88" fill={badge.fill} />
          <text
            x="256"
            y="376"
            textAnchor="middle"
            dominantBaseline="central"
            fill={badge.text}
            fontWeight={800}
            fontSize={badgeFontSize(badge.initials)}
            style={{ fontFamily: "var(--font-sans)" }}
          >
            {badge.initials}
          </text>
        </>
      )}
    </svg>
  );
}

/** The 16-unit tab icon; `need` turns the top step yellow (a light tile gives way to Ink so it reads). */
export function FaviconArt({ drawn, ink, need, size }: { drawn: DrawnIcon; ink: DrawnIcon["tile"]; need: boolean; size: number }) {
  const tile = need && isLightTile(drawn.tile) ? ink : drawn.tile;
  const badgeFill = drawn.badge === null ? null : need && isLightTile(drawn.tile) ? "#ffffff" : drawn.badge.fill;
  // A badge lifts the steps 2 units for a plate row under them.
  const lift = badgeFill === null ? 0 : 2;
  return (
    <svg width={size} height={size} viewBox="0 0 16 16" aria-hidden className="block shrink-0">
      <rect width="16" height="16" fill={tile.tile} />
      <rect x="2" y={11 - lift} width="12" height="2" fill={tile.fg} />
      <rect x="4" y={7 - lift} width="8" height="2" fill={tile.fg} opacity={0.72} />
      <rect x="6" y={3 - lift} width="4" height="2" fill={need ? NEED : tile.fg} opacity={need ? 1 : 0.44} />
      {badgeFill === null ? null : <rect x="4" y="13" width="8" height="2" fill={badgeFill} />}
    </svg>
  );
}

function Preview({ icon, choice }: { icon: AppIcon; choice: AppIconSettings }) {
  const drawn = drawIcon(icon, choice);
  const ink = icon.palette[0];
  if (drawn === null || ink === undefined) return null;
  const figure = "flex flex-col items-center gap-1.5";
  const caption = "font-mono text-meta-sm text-muted";
  return (
    <div className="flex items-end gap-5 rounded-control border border-line bg-panel p-4" role="img" aria-label={previewLabel(drawn)}>
      <figure className={figure}>
        <AppIconArt drawn={drawn} size={96} />
        <figcaption className={caption}>app</figcaption>
      </figure>
      <figure className={figure}>
        <AppIconArt drawn={drawn} size={48} />
        <figcaption className={caption}>dock</figcaption>
      </figure>
      <figure className={figure}>
        <FaviconArt drawn={drawn} ink={ink} need={false} size={16} />
        <figcaption className={caption}>tab</figcaption>
      </figure>
      <figure className={figure}>
        <FaviconArt drawn={drawn} ink={ink} need size={16} />
        <figcaption className={caption}>needs input</figcaption>
      </figure>
    </div>
  );
}

function previewLabel(d: DrawnIcon): string {
  const badge = d.badge === null ? "" : ` with a ${d.badge.initials} badge`;
  return `${d.tile.name} tile${badge}`;
}

function styleHint(style: AppIconStyle, icon: AppIcon): string {
  switch (style) {
    case "default":
      return icon.defaultDrawn.style === "tile_badge" ? "This development server's Lemon tile with a DEV badge." : "The ink tile.";
    case "tile":
      return "Colors the tile.";
    case "badge":
      return "Keeps the ink tile and adds a colored badge with initials.";
    case "tile_badge":
      return "Colors the tile and adds a badge with initials.";
  }
}

/**
 * The app name: a fixed "Stage ·" then the optional suffix, which the installed app, the desktop window and tabs read.
 * Typing saves after a pause (or on blur or Enter); a later save wins over an earlier one still on its way. While blank,
 * a button offers the machine label when it fits (no placeholder: a grayed label would read as the name).
 */
function AppNameField({ icon, editable }: { icon: AppIcon; editable: boolean }) {
  const set = useSetAppName();
  const [draft, setDraft] = useState<string | null>(null);
  const seq = useRef(0);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);

  const value = draft ?? icon.nameSuffix;
  const save = (next: string) => {
    clearTimeout(timer.current);
    timer.current = undefined;
    seq.current += 1;
    const mine = seq.current;
    set.mutate(normalizeSuffix(next), {
      // A failed save keeps what was typed beside its error.
      onSuccess: () => {
        if (seq.current === mine) setDraft(null);
      },
    });
  };
  const type = (next: string) => {
    clearTimeout(timer.current);
    setDraft(next);
    timer.current = setTimeout(() => save(next), INITIALS_DELAY_MS);
  };
  const suggestion = icon.label.trim();
  const offer = editable && normalizeSuffix(value) === "" && suggestion !== "" && [...suggestion].length <= MAX_NAME_SUFFIX;
  const named = normalizeSuffix(value) !== "";

  return (
    <div className="flex flex-col gap-1.5">
      <Field
        label="App name"
        hint={
          named ? (
            <>
              The installed app, desktop window and tabs read <span className="whitespace-nowrap font-mono text-fg">{appName(value)}</span>.
            </>
          ) : (
            <>
              Blank reads <span className="font-mono text-fg">{APP_NAME}</span>. Add a word to tell this server's installed
              app and desktop window apart from another's.
            </>
          )
        }
      >
        {(id) => (
          <div className="flex flex-wrap items-center gap-2">
            <div className="flex w-full max-w-80">
              <span
                aria-hidden
                className="flex h-control shrink-0 items-center rounded-l-control border border-r-0 border-line-strong bg-panel px-2.5 font-mono text-input text-muted"
              >
                {APP_NAME} ·
              </span>
              <Input
                id={id}
                className="min-w-0 rounded-l-none font-mono"
                value={value}
                maxLength={MAX_NAME_SUFFIX}
                autoComplete="off"
                spellCheck={false}
                disabled={!editable}
                onChange={(e) => type(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && draft !== null) save(draft);
                }}
                onBlur={() => {
                  if (timer.current !== undefined && draft !== null) save(draft);
                }}
              />
            </div>
            {offer ? (
              <Button
                small
                className="min-w-0 max-w-full"
                onClick={() => {
                  setDraft(suggestion);
                  save(suggestion);
                }}
              >
                <span className="truncate">Use {suggestion}</span>
              </Button>
            ) : null}
          </div>
        )}
      </Field>
      <ErrorText error={set.error} />
    </div>
  );
}

function InstalledIconHelp({ version }: { version: string }) {
  const url = usePlatform().appIdentity?.iconDownloadUrl?.(version);
  if (url === undefined) return null;
  return (
    <details>
      <summary className="cursor-pointer text-small text-muted hover:text-fg">Still seeing the old app icon?</summary>
      <div className="mt-2 grid gap-2">
        <Hint>
          <strong>Safari on Mac.</strong>{" "}
          <a href={url} download="Stage.png" className={linkClass("rest")}>Download the saved icon</a>.
          Open the app from the Dock. In the menu bar, choose the app’s name → Settings → General.
          Click the icon and select the downloaded PNG.
        </Hint>
        <Hint>
          <strong>iPhone and iPad.</strong> Open Stage in Safari, reload the page, then choose Share → Add to Home Screen.
          Check the new app before removing the old one.
        </Hint>
        <Hint><strong>Chrome.</strong> Open the installed app’s menu and choose Review app update if available.</Hint>
      </div>
    </details>
  );
}

/** The App identity panel. Every pick saves at once; a later pick wins over an earlier one still on its way. */
export function AppIconCard() {
  const q = useAppIcon();
  const set = useSetAppIcon();
  const qc = useQueryClient();
  const shared = useSharedAccount() !== null;
  const [draft, setDraft] = useState<AppIconSettings | null>(null);
  const seq = useRef(0);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);

  const icon = q.data;
  const choice: AppIconSettings | null = draft ?? (icon === undefined ? null : { style: icon.style, color: icon.color, initials: icon.initials });

  const apply = (next: AppIconSettings) => {
    clearTimeout(timer.current);
    timer.current = undefined;
    seq.current += 1;
    const mine = seq.current;
    setDraft(next);
    set.mutate(next, {
      onSettled: () => {
        if (seq.current !== mine) return;
        setDraft(null);
        void qc.invalidateQueries({ queryKey: keys.appIcon });
      },
    });
  };
  const typeInitials = (next: AppIconSettings) => {
    clearTimeout(timer.current);
    setDraft(next);
    timer.current = setTimeout(() => apply(next), INITIALS_DELAY_MS);
  };

  const editable = icon?.canEdit === true;
  return (
    <Panel title="App identity" meta="this server · every device">
      <QueryState isPending={q.isPending} error={q.error} hasData={icon !== undefined}>
        {icon === undefined || choice === null ? null : (
          <div className="flex flex-col gap-4">
            <AppNameField icon={icon} editable={editable} />
            <div className="flex flex-wrap items-start gap-x-6 gap-y-4">
              <Preview icon={icon} choice={choice} />
              <div className="flex min-w-0 flex-1 basis-64 flex-col gap-3.5">
                <FieldGroup label="Style" start disabled={!editable} hint={styleHint(choice.style, icon)}>
                  <Segmented
                    label="Icon style"
                    options={STYLE_OPTIONS}
                    value={choice.style}
                    onChange={(style) => apply(withStyle(choice, style, icon.palette))}
                  />
                </FieldGroup>
                {choice.style === "default" ? null : (
                  <FieldGroup label={choice.style === "badge" ? "Badge color" : "Tile color"} disabled={!editable}>
                    <SwatchPicker
                      label={choice.style === "badge" ? "Badge color" : "Tile color"}
                      value={choice.color}
                      disabled={!editable}
                      onChange={(color) => apply({ ...choice, color })}
                      options={icon.palette.map((s, i) => ({
                        value: s.id,
                        name: s.name,
                        fill: s.tile,
                        fg: s.fg,
                        // A badge on the ink tile needs a color of its own.
                        disabled: choice.style === "badge" && i === 0,
                      }))}
                    />
                  </FieldGroup>
                )}
                {hasBadge(choice.style) ? (
                  <Field label="Initials" hint={`Blank uses ${icon.autoInitials} from ${icon.label || "the machine name"}.`}>
                    {(id) => (
                      <div className="w-24">
                        <Input
                          id={id}
                          className="font-mono uppercase"
                          value={choice.initials}
                          placeholder={icon.autoInitials}
                          maxLength={MAX_INITIALS}
                          autoComplete="off"
                          spellCheck={false}
                          disabled={!editable}
                          onChange={(e) => typeInitials({ ...choice, initials: cleanInitials(e.target.value) })}
                          onBlur={() => {
                            if (timer.current !== undefined && draft !== null) apply(draft);
                          }}
                        />
                      </div>
                    )}
                  </Field>
                ) : null}
              </div>
            </div>
            <Hint>
              Changes apply to this server on every device. Installed web apps may keep their old name and icon.
              {shared ? " On a shared server the app name, icon and machine name are public." : ""}
            </Hint>
            <InstalledIconHelp version={icon.version} />
            {editable ? null : <Hint>Only admins can change the app name and icon.</Hint>}
            <ErrorText error={set.error} />
          </div>
        )}
      </QueryState>
    </Panel>
  );
}

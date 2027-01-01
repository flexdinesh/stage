// Settings > General > App identity: this server's app name and icon in the dock, tab strip and desktop app (DESIGN.md
// "Brand mark"). Picks apply at once; the preview draws them before the server answers, with the server's own geometry.
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState } from "react";
import { keys, useAppIcon, useSetAppIcon, useSetAppName } from "../api/queries.ts";
import type { AppIcon, AppIconSettings, AppIconStyle } from "../api/types.ts";
import {
  APP_NAME,
  appName,
  badgeFontSize,
  cleanInitials,
  DEV_APP_NAME,
  drawIcon,
  hasBadge,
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

/** The bars, bottom up: [y, height] of each. A plate or the DEV band under them lifts them. */
function bars({ dev, badge }: DrawnIcon): readonly (readonly [number, number])[] {
  if (dev) return [[248, 48], [180, 48], [112, 48]];
  const lift = badge === null ? 0 : 56;
  return [[308 - lift, 56], [228 - lift, 56], [148 - lift, 56]];
}

/** The app icon at `size` px as a launcher shows it: a rounded tile, the three steps, the optional plate or DEV band. */
export function AppIconArt({ drawn, size }: { drawn: DrawnIcon; size: number }) {
  const { tile, badge, dev } = drawn;
  const clip = useId();
  const [bottom, middle, top] = bars(drawn);
  return (
    <svg width={size} height={size} viewBox="24 24 464 464" aria-hidden className="block shrink-0">
      <clipPath id={clip}>
        <rect x="24" y="24" width="464" height="464" rx="104" />
      </clipPath>
      <g clipPath={`url(#${clip})`}>
        <g transform="translate(24 24) scale(0.90625)">
          <rect width="512" height="512" fill={tile.tile} />
          {bottom === undefined ? null : <rect x="96" y={bottom[0]} width="320" height={bottom[1]} fill={tile.fg} />}
          {middle === undefined ? null : <rect x="146" y={middle[0]} width="220" height={middle[1]} fill={tile.fg} opacity={0.72} />}
          {top === undefined ? null : <rect x="196" y={top[0]} width="120" height={top[1]} fill={tile.step} opacity={tile.stepOpacity} />}
          {dev ? (
            <>
              <rect y="340" width="512" height="172" fill={tile.fg} />
              <PlateText y={399} fill={tile.tile} size={90} text="DEV" />
            </>
          ) : null}
          {badge === null ? null : (
            <>
              <rect x="136" y="332" width="240" height="88" fill={badge.fill} />
              <PlateText y={376} fill={badge.text} size={badgeFontSize(badge.initials)} text={badge.initials} />
            </>
          )}
        </g>
      </g>
      <rect x="26.5" y="26.5" width="459" height="459" rx="101.5" fill="none" stroke="#ffffff" strokeOpacity={0.16} strokeWidth={5} />
    </svg>
  );
}

function PlateText({ y, fill, size, text }: { y: number; fill: string; size: number; text: string }) {
  return (
    <text
      x="256"
      y={y}
      textAnchor="middle"
      dominantBaseline="central"
      fill={fill}
      fontWeight={800}
      fontSize={size}
      style={{ fontFamily: "var(--font-sans)" }}
    >
      {text}
    </text>
  );
}

/** The 16-unit tab icon; `need` adds the yellow corner dot, ringed in ink. */
export function FaviconArt({ drawn, ink, need, size }: { drawn: DrawnIcon; ink: DrawnIcon["tile"]; need: boolean; size: number }) {
  const { tile, badge } = drawn;
  const clip = useId();
  // A badge closes the steps up to one-unit gaps for a plate row under them.
  const [bottom, middle, top] = badge === null ? [11, 7, 3] : [8, 5, 2];
  return (
    <svg width={size} height={size} viewBox="0 0 16 16" aria-hidden className="block shrink-0">
      <clipPath id={clip}>
        <rect width="16" height="16" rx="3.5" />
      </clipPath>
      <g clipPath={`url(#${clip})`}>
        <rect width="16" height="16" fill={tile.tile} />
        <rect x="2" y={bottom} width="12" height="2" fill={tile.fg} />
        <rect x="4" y={middle} width="8" height="2" fill={tile.fg} opacity={0.72} />
        <rect x="6" y={top} width="4" height="2" fill={tile.step} opacity={tile.stepOpacity} />
        {badge === null ? null : <rect x="4" y="12" width="8" height="2" fill={badge.fill} />}
        {need ? (
          <>
            <circle cx="13" cy="3" r="3.9" fill={ink.tile} />
            <circle cx="13" cy="3" r="2.9" fill={NEED} />
          </>
        ) : null}
      </g>
      {tile.id === ink.id ? (
        <rect x="0.25" y="0.25" width="15.5" height="15.5" rx="3.25" fill="none" stroke="#ffffff" strokeOpacity={0.22} strokeWidth={0.5} />
      ) : null}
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
  if (d.dev) return `${d.tile.name} tile with a DEV band`;
  const badge = d.badge === null ? "" : ` with a ${d.badge.initials} badge`;
  return `${d.tile.name} tile${badge}`;
}

function styleHint(style: AppIconStyle): string {
  switch (style) {
    case "default":
      return "The ink tile.";
    case "tile":
      return "Colors the tile.";
    case "badge":
      return "Keeps the ink tile and adds a colored badge with initials.";
    case "tile_badge":
      return "Colors the tile and adds a badge with initials.";
  }
}

/**
 * The app name: a fixed "Stage ·" ("Stage Dev ·" on a development server) then the optional suffix, which the installed app, the desktop window and tabs read.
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
  const base = icon.devSwatch ? DEV_APP_NAME : APP_NAME;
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
              The installed app, desktop window and tabs read <span className="whitespace-nowrap font-mono text-fg">{appName(value, base)}</span>.
            </>
          ) : (
            <>
              Blank reads <span className="font-mono text-fg">{base}</span>. Add a word to tell this server's installed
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
                {base} ·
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
              {icon.devSwatch ? (
                <div className="min-w-0 flex-1 basis-64">
                  <Hint>A development server always shows the orange DEV icon, so it never looks like a stable one.</Hint>
                </div>
              ) : (
                <div className="flex min-w-0 flex-1 basis-64 flex-col gap-3.5">
                  <FieldGroup label="Style" start disabled={!editable} hint={styleHint(choice.style)}>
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
              )}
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

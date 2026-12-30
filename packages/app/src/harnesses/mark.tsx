// Shared drawing for harness brand marks. Each harness draws its mark twice, as its brand guidelines give it for light
// and dark backgrounds; the theme shows one (index.css `theme-light-only` / `theme-dark-only`). Marks are decorative:
// components/HarnessMark.tsx names the harness for hover and screen readers.
import type { ReactNode } from "react";
import type { MarkProps } from "./types.ts";

function Drawing({ size, viewBox, className, children }: MarkProps & { viewBox: string; className: string; children: ReactNode }) {
  return (
    <svg width={size} height={size} viewBox={viewBox} aria-hidden focusable="false" className={className}>
      {children}
    </svg>
  );
}

/** A mark with a drawing per theme, both in the same square viewBox. */
export function ThemedMark({ size, viewBox, light, dark }: MarkProps & { viewBox: string; light: ReactNode; dark: ReactNode }) {
  return (
    <>
      <Drawing size={size} viewBox={viewBox} className="theme-light-only shrink-0">{light}</Drawing>
      <Drawing size={size} viewBox={viewBox} className="theme-dark-only shrink-0">{dark}</Drawing>
    </>
  );
}

/** A harness without its own mark: a square terminal prompt in ink, on Stage's 16-unit grid. */
export function GenericMark({ size }: MarkProps) {
  const glyph = (
    <g fill="none" stroke="currentColor" strokeWidth={1.33} strokeLinecap="square" strokeLinejoin="miter">
      <rect x={1.5} y={1.5} width={13} height={13} />
      <path d="M4.5 6l2 2-2 2M8 10.5h3.5" />
    </g>
  );
  return <ThemedMark size={size} viewBox="0 0 16 16" light={glyph} dark={glyph} />;
}

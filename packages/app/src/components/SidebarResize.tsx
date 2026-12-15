import { useLayoutEffect, useRef, useState, type PointerEvent, type RefObject } from "react";
import {
  clampSidebarWidth, parseSidebarWidth, sidebarMaxWidth,
  SIDEBAR_DEFAULT_WIDTH, SIDEBAR_MIN_WIDTH, SIDEBAR_WIDTH_KEY, SIDEBAR_WIDTH_STEP,
} from "../lib/sidebarWidth.ts";
import { usePlatform } from "../platform/context.tsx";

export function useSidebarWidth(shellRef: RefObject<HTMLDivElement | null>) {
  const { storage } = usePlatform();
  const [preferredWidth, setPreferredWidth] = useState(() => parseSidebarWidth(storage.get(SIDEBAR_WIDTH_KEY)));
  const [previewWidth, setPreviewWidth] = useState<number | null>(null);
  const [maxWidth, setMaxWidth] = useState(SIDEBAR_DEFAULT_WIDTH);

  useLayoutEffect(() => {
    const shell = shellRef.current;
    if (shell === null) return;
    const measure = () => setMaxWidth(sidebarMaxWidth(shell.clientWidth));
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(shell);
    return () => observer.disconnect();
  }, [shellRef]);

  const width = clampSidebarWidth(previewWidth ?? preferredWidth, maxWidth);
  function setWidth(next: number) {
    const chosen = clampSidebarWidth(next, maxWidth);
    setPreferredWidth(chosen);
    storage.set(SIDEBAR_WIDTH_KEY, chosen === SIDEBAR_DEFAULT_WIDTH ? null : String(chosen));
  }

  return { width, preferredWidth, maxWidth, resizing: previewWidth !== null, setPreviewWidth, setWidth };
}

export function SidebarResize({
  sidebarId, width, maxWidth, onPreview, onResize,
}: {
  sidebarId: string;
  width: number;
  maxWidth: number;
  onPreview: (width: number | null) => void;
  onResize: (width: number) => void;
}) {
  const drag = useRef<{ pointerId: number; x: number; width: number } | null>(null);

  function endDrag(target: HTMLDivElement, pointerId: number) {
    if (drag.current?.pointerId !== pointerId) return;
    drag.current = null;
    onPreview(null);
    if (target.hasPointerCapture(pointerId)) target.releasePointerCapture(pointerId);
  }

  function dragWidth(event: PointerEvent<HTMLDivElement>): number | null {
    const start = drag.current;
    if (start === null || start.pointerId !== event.pointerId || event.currentTarget.clientWidth === 0) return null;
    const delta = event.clientX - start.x;
    return Math.abs(delta) < 3 ? start.width : start.width + delta;
  }

  return (
    <div
      role="separator"
      aria-label="Navigation width"
      aria-controls={sidebarId}
      aria-orientation="vertical"
      aria-valuemin={SIDEBAR_MIN_WIDTH}
      aria-valuemax={maxWidth}
      aria-valuenow={width}
      aria-valuetext={width + " pixels"}
      tabIndex={0}
      title="Drag to resize. Double-click to reset."
      className="absolute top-[var(--edge-band)] -right-1.5 bottom-0 z-10 w-3 cursor-col-resize touch-none select-none after:absolute after:inset-y-0 after:left-1/2 after:w-0.5 after:-translate-x-1/2 hover:after:bg-accent focus-visible:outline-hidden focus-visible:after:bg-accent active:after:bg-accent"
      onPointerDown={(event) => {
        if (!event.isPrimary || event.button !== 0 || drag.current !== null) return;
        event.preventDefault();
        event.currentTarget.focus({ preventScroll: true });
        event.currentTarget.setPointerCapture(event.pointerId);
        drag.current = { pointerId: event.pointerId, x: event.clientX, width };
      }}
      onPointerMove={(event) => {
        const next = dragWidth(event);
        if (next !== null) onPreview(next);
      }}
      onPointerUp={(event) => {
        const next = dragWidth(event);
        const start = drag.current;
        if (next !== null && start !== null && next !== start.width && clampSidebarWidth(next, maxWidth) !== start.width) {
          onResize(next);
        }
        endDrag(event.currentTarget, event.pointerId);
      }}
      onPointerCancel={(event) => endDrag(event.currentTarget, event.pointerId)}
      onLostPointerCapture={(event) => endDrag(event.currentTarget, event.pointerId)}
      onDoubleClick={() => onResize(SIDEBAR_DEFAULT_WIDTH)}
      onKeyDown={(event) => {
        if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
        const active = drag.current;
        if (active !== null) {
          if (event.key === "Escape") {
            event.preventDefault();
            endDrag(event.currentTarget, active.pointerId);
          }
          return;
        }
        let next: number;
        switch (event.key) {
          case "ArrowLeft": next = width - SIDEBAR_WIDTH_STEP; break;
          case "ArrowRight": next = width + SIDEBAR_WIDTH_STEP; break;
          case "Home": next = SIDEBAR_MIN_WIDTH; break;
          case "End": next = maxWidth; break;
          default: return;
        }
        event.preventDefault();
        if (clampSidebarWidth(next, maxWidth) !== width) onResize(next);
      }}
    />
  );
}

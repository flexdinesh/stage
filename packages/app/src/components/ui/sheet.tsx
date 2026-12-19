import { useEffect, useRef, type RefObject } from "react";
import { SheetDrag } from "../../lib/sheet-drag.ts";
import { cx } from "./cx.ts";

/** Below 1024px: a sheet off the bottom edge, up to 640px wide, as tall as its content up to the top inset. */
export const bottomSheetClass =
  "max-lg:inset-x-1 max-lg:bottom-0 max-lg:mx-auto max-lg:max-h-[calc(100dvh-var(--inset-top)-0.5rem)] max-lg:max-w-[640px] max-lg:overflow-clip max-lg:rounded-t-sheet max-lg:border max-lg:border-b-0 max-lg:border-line-strong";

/** The bar at a bottom sheet's top edge. With the header around it, it marks where a drag always moves the sheet. */
export function SheetGrip({ className }: { className?: string }) {
  return <span aria-hidden className={cx("pointer-events-none absolute top-2 left-1/2 h-1 w-9 -translate-x-1/2 rounded-mark bg-line-strong lg:hidden", className)} />;
}

/** A drag from here moves the sheet even where its content scrolls or takes text. */
export const sheetHandle = { "data-sheet-handle": "" } as const;

const FIELDS = 'textarea, select, input:not([type="radio"]):not([type="checkbox"]), [contenteditable]:not([contenteditable="false"])';

/** Whether a touch on `target` may drag the sheet: from its handle, or from content that takes no text and is scrolled to its top. */
function draggable(sheet: HTMLElement, target: EventTarget | null): boolean {
  const handle = sheet.querySelector("[data-sheet-handle]");
  // Only a bottom sheet shows its grip.
  if (handle === null || handle.querySelector("span")?.getClientRects().length === 0) return false;
  if (!(target instanceof Element)) return false;
  if (handle.contains(target)) return true;
  if (sheet.querySelector(FIELDS) !== null) return false;
  for (let el: Element | null = target; el !== null && el !== sheet; el = el.parentElement) if (el.scrollTop > 0) return false;
  return true;
}

/** Drags a bottom sheet down with the finger; letting go past the threshold, or with a flick, closes it. */
export function useSheetDrag(sheet: RefObject<HTMLElement | null>, onClose: () => void) {
  const onCloseRef = useRef(onClose);
  useEffect(() => {
    onCloseRef.current = onClose;
  });
  useEffect(() => {
    const el = sheet.current;
    if (el === null) return;
    const drag = new SheetDrag();

    const place = (translate: string, following: boolean) => {
      el.toggleAttribute("data-dragging", following);
      el.style.translate = translate;
    };
    const cancel = () => {
      drag.cancel();
      place("", false);
    };
    function start(e: TouchEvent) {
      const touch = e.touches.item(0);
      if (e.touches.length !== 1 || touch === null) cancel();
      else if (el !== null && draggable(el, e.target)) drag.start(touch, e.timeStamp);
    }
    function move(e: TouchEvent) {
      const touch = e.touches.item(0);
      if (e.touches.length !== 1 || touch === null) return cancel();
      if (!drag.move(touch, e.timeStamp)) return;
      if (!e.cancelable) return cancel();
      e.preventDefault();
      place(drag.offset === 0 ? "" : `0 ${drag.offset}px`, true);
    }
    function end() {
      if (!drag.release()) return place("", false);
      place("0 100%", false);
      const slide = el?.getAnimations() ?? [];
      void Promise.allSettled(slide.map((a) => a.finished)).then(() => {
        onCloseRef.current();
        // A sheet that may not close now (its action is running) comes back.
        requestAnimationFrame(() => place("", false));
      });
    }
    el.addEventListener("touchstart", start, { passive: true });
    el.addEventListener("touchmove", move, { passive: false });
    el.addEventListener("touchend", end, { passive: true });
    el.addEventListener("touchcancel", cancel, { passive: true });
    return () => {
      el.removeEventListener("touchstart", start);
      el.removeEventListener("touchmove", move);
      el.removeEventListener("touchend", end);
      el.removeEventListener("touchcancel", cancel);
    };
  }, [sheet]);
}

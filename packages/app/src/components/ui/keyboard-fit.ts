import { useEffect, type RefObject } from "react";
import { visibleArea } from "../../lib/list-placement.ts";
import { scrollParent } from "../../lib/scroll-parent.ts";

const isField = (el: Element | null): el is HTMLElement =>
  el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement || (el instanceof HTMLElement && el.isContentEditable);

/**
 * Fits a fixed layer to what the on-screen keyboard leaves visible, so a sheet's header and footer stay in view while
 * typing. iOS keeps the layout viewport and pans it to show the caret; the sheet's body scrolls by that pan instead,
 * so the text stays where it was.
 */
export function useKeyboardFit(layer: RefObject<HTMLElement | null>, enabled: boolean) {
  useEffect(() => {
    const el = layer.current;
    const visual = window.visualViewport;
    if (!enabled || el === null || visual === null) return;
    let frame = 0;
    let top = 0;
    let scroller: Element | null = null;

    const fit = () => {
      const { clientHeight: layoutHeight } = document.documentElement;
      const focused = document.activeElement;
      const field = isField(focused) && el.contains(focused) ? focused : null;
      // A pinch zoom is not a keyboard: the layer stays put.
      const view = visual.scale > 1.01 ? { top: 0, bottom: layoutHeight }
        : visibleArea({ layoutHeight, visual: { top: visual.offsetTop, height: visual.height, scale: visual.scale }, textFocused: field !== null });
      const covered = layoutHeight - view.bottom;
      const fitted = view.top > 0.5 || covered > 0.5;
      el.style.top = fitted ? `${view.top}px` : "";
      el.style.bottom = fitted ? `${Math.max(0, covered)}px` : "";
      // The keyboard covers the home indicator.
      if (covered > 0.5) el.style.setProperty("--inset-bottom", "0px");
      else el.style.removeProperty("--inset-bottom");
      if (field !== null) scroller = scrollParent(field);
      const moved = (fitted ? view.top : 0) - top;
      top += moved;
      if (moved !== 0 && scroller !== null && el.contains(scroller)) scroller.scrollBy({ top: moved });
    };
    // Focus moving between two fields leaves none focused in between: settle first.
    const schedule = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(fit);
    };
    visual.addEventListener("resize", schedule);
    visual.addEventListener("scroll", schedule);
    el.addEventListener("focusin", schedule);
    el.addEventListener("focusout", schedule);
    return () => {
      cancelAnimationFrame(frame);
      visual.removeEventListener("resize", schedule);
      visual.removeEventListener("scroll", schedule);
      el.removeEventListener("focusin", schedule);
      el.removeEventListener("focusout", schedule);
    };
  }, [layer, enabled]);
}

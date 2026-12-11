import { useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from "react";
import { clampGraphZoom, graphFitScale, graphZoomScroll } from "../../lib/trees.ts";

export type GraphZoom = number | "fit";
type Point = { x: number; y: number };
type Pinch = { center: Point; span: number };
type PendingZoom = { scale: number; left: number; top: number };

function graphPinch(box: HTMLElement, touches: TouchList): Pinch | null {
  if (touches.length !== 2) return null;
  const first = touches.item(0);
  const second = touches.item(1);
  if (first === null || second === null ||
    !(first.target instanceof Node && box.contains(first.target)) ||
    !(second.target instanceof Node && box.contains(second.target))) return null;
  return {
    center: { x: (first.clientX + second.clientX) / 2, y: (first.clientY + second.clientY) / 2 },
    span: Math.hypot(first.clientX - second.clientX, first.clientY - second.clientY),
  };
}

export function useGraphZoom(width: number, height: number, zoom: GraphZoom, onZoom: (next: GraphZoom) => void) {
  const viewport = useRef<HTMLDivElement>(null);
  const budget = useRef<HTMLDivElement>(null);
  const pending = useRef<PendingZoom | null>(null);
  const [bounds, setBounds] = useState({ width: 0, height: 0 });
  const fitScale = graphFitScale(width, height, bounds.width, bounds.height);
  const scale = zoom === "fit" ? fitScale : clampGraphZoom(zoom, fitScale);

  useLayoutEffect(() => {
    const box = budget.current;
    if (box === null) return;
    const measure = () => {
      const availableWidth = box.clientWidth;
      const availableHeight = box.clientHeight;
      if (availableWidth > 0 && availableHeight > 0) {
        setBounds((old) => old.width === availableWidth && old.height === availableHeight
          ? old
          : { width: availableWidth, height: availableHeight });
      }
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(box);
    return () => observer.disconnect();
  }, []);

  useLayoutEffect(() => {
    const box = viewport.current;
    const next = pending.current;
    pending.current = null;
    if (box === null) return;
    if (zoom === "fit") box.scrollTo(0, 0);
    else if (next?.scale === scale) box.scrollTo(next.left, next.top);
  }, [scale, zoom]);

  useLayoutEffect(() => {
    if (zoom !== "fit") return;
    // Reveal the overview after its fitted height has been applied.
    const frame = requestAnimationFrame(() => viewport.current?.scrollIntoView({ block: "nearest" }));
    return () => cancelAnimationFrame(frame);
  }, [zoom]);

  function zoomBy(factor: number, anchor?: Point) {
    const box = viewport.current;
    if (box === null) return;
    // React may batch multiple gesture events before rendering the new scroll extent.
    const previous = pending.current ?? { scale, left: box.scrollLeft, top: box.scrollTop };
    const next = clampGraphZoom(previous.scale * factor, fitScale);
    if (next === previous.scale) return;

    const viewWidth = box.clientWidth;
    const viewHeight = box.clientHeight;
    pending.current = next === scale && zoom === scale ? null : {
      scale: next,
      left: graphZoomScroll(previous.left, anchor?.x ?? viewWidth / 2, previous.scale, next, width, viewWidth, true),
      top: graphZoomScroll(previous.top, anchor?.y ?? viewHeight / 2, previous.scale, next, height, viewHeight),
    };
    onZoom(next);
  }

  const gestureZoom = useEffectEvent(zoomBy);
  useEffect(() => {
    const box = viewport.current;
    if (box === null) return;
    const controller = new AbortController();
    const options = { passive: false, signal: controller.signal };
    let pinch: Pinch | null = null;
    let webKitScale: number | null = null;

    const localPoint = (point: Point) => {
      const rect = box.getBoundingClientRect();
      return { x: point.x - rect.left, y: point.y - rect.top };
    };

    box.addEventListener("wheel", (event) => {
      if (!event.ctrlKey || event.deltaY === 0 || !event.cancelable) return;
      event.preventDefault();
      const unit = event.deltaMode === WheelEvent.DOM_DELTA_LINE ? 16 :
        event.deltaMode === WheelEvent.DOM_DELTA_PAGE ? box.clientHeight : 1;
      gestureZoom(Math.exp(-event.deltaY * unit * 0.006), localPoint({ x: event.clientX, y: event.clientY }));
    }, options);

    box.addEventListener("touchstart", (event) => {
      pinch = graphPinch(box, event.touches);
      if (pinch !== null) event.preventDefault();
    }, options);
    box.addEventListener("touchmove", (event) => {
      if (pinch === null || !event.cancelable) return;
      const next = graphPinch(box, event.touches);
      if (next === null) return;
      event.preventDefault();
      if (pinch.span > 0 && next.span > 0) gestureZoom(next.span / pinch.span, localPoint(next.center));
      pinch = next;
    }, options);
    const endPinch = () => { pinch = null; };
    box.addEventListener("touchend", endPinch, options);
    box.addEventListener("touchcancel", endPinch, options);

    // Safari can deliver trackpad pinch as a WebKit gesture. Touch events already own touchscreen pinches.
    box.addEventListener("gesturestart", (event) => {
      event.preventDefault();
      if (pinch === null) webKitScale = 1;
    }, options);
    box.addEventListener("gesturechange", (event) => {
      event.preventDefault();
      if (pinch !== null || webKitScale === null || !("scale" in event) ||
        typeof event.scale !== "number" || !Number.isFinite(event.scale) || event.scale <= 0) return;
      const anchor = "clientX" in event && "clientY" in event && typeof event.clientX === "number" && typeof event.clientY === "number"
        ? localPoint({ x: event.clientX, y: event.clientY })
        : undefined;
      gestureZoom(event.scale / webKitScale, anchor);
      webKitScale = event.scale;
    }, options);
    box.addEventListener("gestureend", () => { webKitScale = null; }, options);

    return () => controller.abort();
  }, []);

  function toggleFit() {
    pending.current = null;
    onZoom(zoom === "fit" ? 1 : "fit");
  }

  return { viewport, budget, scale, fitScale, zoomBy, toggleFit };
}

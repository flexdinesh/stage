import type { AnimationEvent } from "react";

/**
 * Align a live marker's cells to the document timeline, so every marker ticks together, including when a breakpoint or
 * motion preference reveals one. The cells are its children, so getAnimations needs subtree. CSS still works without the
 * animation API.
 */
export function syncLive({ animationName, currentTarget }: AnimationEvent<HTMLSpanElement>) {
  if (animationName !== "live-quarters") return;
  for (const animation of currentTarget.getAnimations?.({ subtree: true }) ?? []) {
    if ("animationName" in animation && animation.animationName === animationName) animation.startTime = 0;
  }
}

import type { AnimationEvent } from "react";

/**
 * Align each pulse to the document timeline, including when a breakpoint or motion preference reveals a marker.
 * The chip's square is a pseudo-element, so getAnimations needs subtree. CSS still works without the animation API.
 */
export function syncLive({ animationName, currentTarget }: AnimationEvent<HTMLSpanElement>) {
  if (animationName !== "live-breathe") return;
  for (const animation of currentTarget.getAnimations?.({ subtree: true }) ?? []) {
    if ("animationName" in animation && animation.animationName === animationName) animation.startTime = 0;
  }
}

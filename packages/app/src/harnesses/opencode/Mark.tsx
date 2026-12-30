// OpenCode's mark from its brand kit (opencode-logo-light.svg / opencode-logo-dark.svg): the frame and its lower block,
// centered in a square viewBox.
import { ThemedMark } from "../mark.tsx";
import type { MarkProps } from "../types.ts";

function block(frame: string, inner: string) {
  return (
    <>
      <path d="M180 240H60V120H180V240Z" fill={inner} />
      <path d="M180 60H60V240H180V60ZM240 300H0V0H240V300Z" fill={frame} fillRule="evenodd" />
    </>
  );
}

export function OpenCodeMark({ size }: MarkProps) {
  return <ThemedMark size={size} viewBox="-30 0 300 300" light={block("#1F1F1F", "#D2D2D2")} dark={block("#EEEEEE", "#4B4B4B")} />;
}

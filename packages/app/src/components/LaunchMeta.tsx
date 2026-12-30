// The launch options a task chose, in its harness's labels (lib/capabilities.ts launchParts), as one mono meta line;
// nothing when it chose none. The Session tab's "Launch details" panel, before a session is recorded.
import type { LaunchPart } from "../lib/capabilities.ts";
import { MetaLine } from "./ui.tsx";

// Each item wraps as a unit: it moves to the next line before it breaks, and breaks inside only when wider than the line.
const ITEM = "inline-block max-w-full break-words";

export function LaunchMeta({ parts }: { parts: LaunchPart[] }) {
  if (parts.length === 0) return null;
  return (
    <MetaLine>
      {parts.map((p) => (
        <span key={p.label} className={ITEM}>
          {p.label} <span className="text-fg">{p.value}</span>
        </span>
      ))}
    </MetaLine>
  );
}

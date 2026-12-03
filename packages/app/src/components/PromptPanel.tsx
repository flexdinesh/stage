// The prompt that started a task: first panel of the overview,
// clamped so Last word stays in view (DESIGN.md "Prompt").
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { RefText } from "./StageLinks.tsx";
import { Button, Muted, Panel, cx, CopyButton } from "./ui.tsx";

/**
 * Prompt panel: the prompt text. A blank prompt is allowed (Stage sends the title when it starts the task), so it
 * reads "No prompt." and offers no Copy.
 * Children (images, handoff, launch notes) sit below the text, unclamped.
 */
export function PromptPanel({ text, children }: { text: string; children?: ReactNode }) {
  const empty = text.trim() === "";
  return (
    <Panel title="Prompt" actions={empty ? undefined : <CopyButton text={text} label="Copy" />}>
      <div className="flex flex-col gap-3">
        {empty ? <Muted>No prompt. Stage sends the title when it starts.</Muted> : <ClampedText text={text} />}
        {children}
      </div>
    </Panel>
  );
}

/** Mono text clamped to about 6 lines with a fade and Show all. */
function ClampedText({ text }: { text: string }) {
  const [expanded, setExpanded] = useState(false);
  const [overflows, setOverflows] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLPreElement>(null);

  useLayoutEffect(() => {
    const outer = box.current;
    const inner = content.current;
    if (outer === null || inner === null) return;
    const measure = () => setOverflows(inner.offsetHeight > outer.clientHeight + 1);
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(outer);
    ro.observe(inner);
    return () => ro.disconnect();
  }, []);

  const clamped = !expanded && overflows;
  const canToggle = expanded || overflows;
  return (
    <div>
      <div ref={box} className={cx("min-w-0", !expanded && "max-h-[9.75em] overflow-hidden", clamped && "prompt-clamp")}>
        <pre ref={content} className="font-mono text-small leading-relaxed break-words whitespace-pre-wrap">
          <RefText text={text} />
        </pre>
      </div>
      {canToggle ? (
        <div className="mt-1.5 flex flex-wrap items-center gap-2">
          <Button
            variant="ghost"
            small
            aria-expanded={expanded}
            onClick={() => setExpanded((v) => !v)}
            className="-ml-2"
          >
            {expanded ? "Show less" : "Show all"}
          </Button>
        </div>
      ) : null}
    </div>
  );
}

import { useLayoutEffect, useMemo, useRef, useState } from "react";
import { useConnectionCapabilities, useHarnesses } from "../../api/queries.ts";
import type { Task, TreeDetail } from "../../api/types.ts";
import { modelEffortSummary } from "../../lib/capabilities.ts";
import { age, dateTime } from "../../lib/format.ts";
import { NO_HARNESS } from "../../lib/harnesses.ts";
import { statusTagTitle } from "../../lib/tasks.ts";
import { bandState, edgeState, graphFitScale, graphLayout, inState, type BandState, type EdgeState } from "../../lib/trees.ts";
import { HarnessMark } from "../HarnessMark.tsx";
import { Chip, IdTag, Meta, TextButton, TextLink, cx, needEdgeClass } from "../ui.tsx";
import { useNodeState } from "./TreeNode.tsx";

const SIZE = { nodeW: 248, nodeH: 80, gapX: 16, gapY: 32 };
/** Step label column on the left of every band. */
const GUTTER = 88;
/** Space around the graph inside the bands (half a level gap, so the first and last bands frame their row evenly). */
const PAD = SIZE.gapY / 2;

const BAND_TEXT: Record<BandState, string> = { now: "now", done: "done", waits: "waits" };

const EDGE_CLASS: Record<EdgeState, string> = {
  met: "stroke-fg",
  waiting: "stroke-muted opacity-60",
  failed: "stroke-bad",
};

/**
 * The tree as a top-down layered graph: one band per level (STEP n, read top to bottom as the execution order; a band
 * with live or ready work reads "now" and is tinted), boxes per member, arrows from each need to its dependents. A met
 * need's arrow is solid Ink, a waiting one dashed, a failed one dashed red. A box selects the task on lg+ (side panel)
 * and opens it below lg, like the list's title.
 */
export function TreeGraph({
  tree,
  fit,
  selected,
  onSelect,
}: {
  tree: TreeDetail;
  fit: boolean;
  selected: number | null;
  onSelect: (id: number) => void;
}) {
  const layout = useMemo(() => graphLayout(tree.tasks, SIZE), [tree.tasks]);
  const byId = useMemo(() => new Map(tree.tasks.map((t) => [t.id, t])), [tree.tasks]);
  const bands = useMemo(
    () => layout.levels.map((ids) => ids.flatMap((id) => byId.get(id) ?? [])),
    [layout.levels, byId],
  );
  const width = GUTTER + layout.width + PAD * 2;
  const height = layout.height + PAD * 2;
  const band = SIZE.nodeH + SIZE.gapY;
  const viewport = useRef<HTMLDivElement>(null);
  const fitBounds = useRef<HTMLDivElement>(null);
  const [bounds, setBounds] = useState({ width: 0, height: 0 });

  useLayoutEffect(() => {
    const box = fitBounds.current;
    if (!fit || box === null) return;
    const measure = () => {
      const availableWidth = box.clientWidth;
      const availableHeight = box.clientHeight;
      if (availableWidth > 0 && availableHeight > 0) setBounds({ width: availableWidth, height: availableHeight });
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(box);
    // Reveal the overview after its fitted height has been applied.
    const frame = requestAnimationFrame(() => viewport.current?.scrollIntoView({ block: "nearest" }));
    return () => {
      observer.disconnect();
      cancelAnimationFrame(frame);
    };
  }, [fit]);

  const scale = fit ? graphFitScale(width, height, bounds.width, bounds.height) : 1;
  const scaled = scale < 1;

  return (
    <div
      ref={viewport}
      className={cx("relative", fit ? "overflow-clip scroll-mb-[calc(4rem+env(safe-area-inset-bottom))] lg:scroll-mb-4" : "overflow-x-auto")}
      style={scaled ? { height: height * scale } : undefined}
    >
      {/* Measure the fit budget independently of the scaled content. */}
      {fit ? <div ref={fitBounds} aria-hidden className="invisible absolute inset-x-0 top-0 h-[70dvh]" /> : null}
      <div
        className="relative origin-top"
        style={scaled
          ? { height, width, left: "50%", transform: `translateX(-50%) scale(${scale})` }
          : { height, minWidth: width }}
      >
        {bands.map((members, l) => {
          const state = bandState(members);
          return (
            <div
              key={l}
              aria-hidden
              className={cx("absolute inset-x-0 flex flex-col justify-center gap-0.5 pl-3", l > 0 && "border-t border-line", state === "now" && "bg-run/5")}
              style={{ top: l * band, height: band }}
            >
              <span className="label-caps text-fg">Step {l + 1}</span>
              <span className={cx("font-mono text-meta-sm", state === "now" ? "text-run" : "text-muted")}>{BAND_TEXT[state]}</span>
              {members.length > 1 ? <Meta small className="tabular">{members.length} parallel</Meta> : null}
            </div>
          );
        })}
        <div className="absolute inset-y-0 right-0" style={{ left: GUTTER }}>
          <div className="relative mx-auto h-full" style={{ width: layout.width + PAD * 2 }}>
            <svg
              aria-hidden
              className="absolute overflow-visible"
              style={{ left: PAD, top: PAD }}
              width={layout.width}
              height={layout.height}
              fill="none"
            >
              {layout.edges.map((e) => {
                const need = byId.get(e.from);
                const state = need === undefined ? "waiting" : edgeState(need);
                const dash = state === "met" ? undefined : "4 3";
                return (
                  <g key={`${e.from}-${e.to}`} className={EDGE_CLASS[state]} strokeWidth={state === "met" ? 1.5 : 1.25}>
                    <path d={e.path} strokeDasharray={dash} />
                    <path d={e.arrow} />
                  </g>
                );
              })}
            </svg>
            <ol aria-label="Tree tasks as a graph, by step" className="absolute" style={{ left: PAD, top: PAD }}>
              {layout.nodes.map((n) => {
                const task = byId.get(n.id);
                if (task === undefined) return null;
                return (
                  <GraphNode key={n.id} task={task} step={n.level + 1} x={n.x} y={n.y} selected={selected === n.id} onSelect={onSelect} />
                );
              })}
            </ol>
          </div>
        </div>
      </div>
    </div>
  );
}

/**
 * One member box: specific state and elapsed time, then `#id` and title, then project and execution settings.
 */
function GraphNode({
  task,
  step,
  x,
  y,
  selected,
  onSelect,
}: {
  task: Task;
  step: number;
  x: number;
  y: number;
  selected: boolean;
  onSelect: (id: number) => void;
}) {
  const state = useNodeState(task);
  const when = inState(task, undefined, { blocked: state.blocked });
  const status = state.chip === "backlog" ? (state.tag === "ready" ? "ready" : "queued") : state.tag ?? state.label;
  const statusHelp = state.tag === null ? undefined : statusTagTitle(state.tag);
  const config = task.executionConfig;
  const { kindName } = useHarnesses();
  const caps = useConnectionCapabilities(
    task.connectionId,
    task.harness !== null && (Boolean(config?.model) || Boolean(config?.options?.some((o) => o.id === "effort" || o.id === "variant"))),
    task.workspaceId ? { workspaceId: task.workspaceId } : undefined,
  );
  const run = modelEffortSummary(config, caps.data);
  const metadata = `Project: ${task.projectTitle} · ${task.harness === null ? NO_HARNESS : `Harness: ${kindName(task.harness)} · ${run.detail}`}`;
  const elapsed = age(when.at);
  const label = `Step ${step}: #${task.id} ${task.title} · ${status} · ${elapsed} · ${metadata}`;
  const controlClass = "group h-full w-full flex-col justify-center gap-1 px-2 text-left hover:no-underline!";
  const separator = <span aria-hidden className="shrink-0 text-muted">·</span>;
  const content = (
    <>
      <span className="flex min-w-0 items-center gap-2">
        <Chip tone={state.tone} dot className={state.chip === "backlog" ? "border-dashed" : undefined} {...(statusHelp === undefined ? {} : { title: statusHelp })}>
          {status}
        </Chip>
        <span
          className={cx("ml-auto truncate font-mono text-meta-sm tabular", task.state === "needs_input" ? "text-need-fg" : "text-muted")}
          title={dateTime(when.at)}
        >
          {elapsed}
        </span>
      </span>
      <span className="flex min-w-0 items-baseline gap-1.5">
        <IdTag id={task.id} />
        <span className={cx("truncate text-ui font-medium underline-offset-2 group-hover:underline", task.status === "closed" && "text-muted")} title={task.title}>
          {task.title}
        </span>
      </span>
      <span className="flex min-w-0 items-center gap-1 font-mono text-meta-sm" title={metadata}>
        <span className="min-w-[3ch] truncate">{task.projectTitle}</span>
        <span aria-hidden className="shrink-0 text-muted">/</span>
        {task.harness === null ? <span className="truncate text-muted">{NO_HARNESS}</span> : (
          <>
            <HarnessMark kind={task.harness} />
            {separator}
            {run.model === null && run.effort === null ? <span className="text-muted">Defaults</span> : (
              <>
                <span className={cx("max-w-[40%] shrink-0 truncate", run.model === null && "text-muted")}>{run.model ?? "Default"}</span>
                {separator}
                <span className={cx("max-w-[25%] shrink-0 truncate", run.effort === null && "text-muted")}>{run.effort ?? "Default"}</span>
              </>
            )}
          </>
        )}
      </span>
    </>
  );
  return (
    <li
      data-node={task.id}
      className={cx(
        "absolute border bg-surface",
        task.state === "running" || task.state === "launching" ? "border-run" : "border-line-strong",
        task.status === "backlog" && "border-dashed",
        task.state === "needs_input" && needEdgeClass(true),
        selected && "outline outline-1 -outline-offset-2 outline-fg",
      )}
      style={{ left: x, top: y, width: SIZE.nodeW, height: SIZE.nodeH }}
    >
      <TextButton aria-pressed={selected} aria-label={label} onClick={() => onSelect(task.id)} className={cx(controlClass, "hidden lg:flex")}>
        {content}
      </TextButton>
      <TextLink to={`/tasks/${task.id}`} aria-label={label} className={cx(controlClass, "flex lg:hidden")}>
        {content}
      </TextLink>
    </li>
  );
}

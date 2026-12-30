import { useMemo, type ReactNode } from "react";
import { useConnectionCapabilities, useHarnesses } from "../../api/queries.ts";
import type { Task, TreeDetail } from "../../api/types.ts";
import { modelEffortSummary } from "../../lib/capabilities.ts";
import { age, dateTime } from "../../lib/format.ts";
import { NO_HARNESS } from "../../lib/harnesses.ts";
import { statusTagTitle } from "../../lib/tasks.ts";
import { bandState, edgeState, GRAPH_MAX_ZOOM, graphLayout, graphMinZoom, inState, type BandState, type EdgeState } from "../../lib/trees.ts";
import { HarnessMark } from "../HarnessMark.tsx";
import { ProjectLabel } from "../ProjectLabel.tsx";
import { IconFitGraph, IconMinus, IconPlus } from "../icons.tsx";
import { KindTitleLine, underKindClass } from "../KindMark.tsx";
import { Button, Chip, IconButton, IdTag, Meta, TextButton, TextLink, cx, rowHoverClass } from "../ui.tsx";
import { useNodeState } from "./TreeNode.tsx";
import { useGraphZoom, type GraphZoom } from "./useGraphZoom.ts";

const SIZE = { nodeW: 248, nodeH: 80, gapX: 16, gapY: 32 };
/** Step label column on the left of every band. */
const GUTTER = 88;
/** Space around the graph inside the bands (half a level gap, so the first and last bands frame their row evenly). */
const PAD = SIZE.gapY / 2;
const ZOOM_STEP = 1.25;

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
  zoom,
  selected,
  onSelect,
  onZoom,
  renderPanel,
}: {
  tree: TreeDetail;
  zoom: GraphZoom;
  selected: number | null;
  onSelect: (id: number) => void;
  onZoom: (zoom: GraphZoom) => void;
  renderPanel: (graph: ReactNode, controls: ReactNode) => ReactNode;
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
  const { viewport, budget, scale, fitScale, zoomBy, toggleFit } = useGraphZoom(width, height, zoom, onZoom);
  const fit = zoom === "fit";

  const controls = (
    <div role="group" aria-label="Graph zoom" className="flex shrink-0 items-center gap-1.5">
      <Button
        small
        variant={fit ? "primary" : "secondary"}
        aria-label="Fit graph"
        aria-pressed={fit}
        title={fit ? "Show at actual size" : "Fit the entire graph"}
        onClick={toggleFit}
      >
        <IconFitGraph size={14} />
        <span>Fit<span className="max-md:hidden"> graph</span></span>
      </Button>
      <div className="flex items-center">
        <IconButton small variant="secondary" icon={IconMinus} label="Zoom out" disabled={scale <= graphMinZoom(fitScale)} onClick={() => zoomBy(1 / ZOOM_STEP)} />
        <span className="grid h-control-sm min-w-[5ch] place-items-center border-y border-line-strong bg-surface px-1 font-mono text-meta-sm text-fg tabular">
          {Math.round(scale * 100)}%
        </span>
        <IconButton small variant="secondary" icon={IconPlus} label="Zoom in" disabled={scale >= GRAPH_MAX_ZOOM} onClick={() => zoomBy(ZOOM_STEP)} />
      </div>
    </div>
  );

  const content = (
    <div className="relative origin-top-left" style={{ height, width, transform: scale === 1 ? undefined : `scale(${scale})` }}>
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
  );

  const graph = (
    <div className="relative">
      {/* Measure the fit budget independently of the scrollbars and scaled content. */}
      <div aria-hidden className="invisible absolute inset-0 overflow-clip">
        <div ref={budget} className="h-[70dvh]" />
      </div>
      <div
        ref={viewport}
        role="region"
        aria-label="Dependency graph"
        tabIndex={0}
        className="max-h-[70dvh] overflow-auto scroll-mb-[calc(4rem+env(safe-area-inset-bottom))] [touch-action:pan-x_pan-y] lg:scroll-mb-4"
      >
        <div className="mx-auto overflow-clip" style={{ width: width * scale, height: height * scale }}>
          {content}
        </div>
      </div>
    </div>
  );
  return renderPanel(graph, controls);
}

/**
 * One member box: specific state and elapsed time, then `#id` and title, then project and execution settings under the title.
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
  const status = state.chip === "backlog" ? (state.tag === "ready" ? "ready" : "queued") : task.pause == null ? state.tag ?? state.label : state.label;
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
  // The control fills the node, so the node washes on hover and rings on focus (rowHoverClass); no overlay, so the
  // chip, time and run line keep their tooltips.
  const controlClass = "h-full w-full flex-col justify-center gap-1 px-2 text-left hover:no-underline! focus-visible:outline-none";
  const separator = <span aria-hidden className="shrink-0 text-muted">·</span>;
  const content = (
    <>
      <span className="flex min-w-0 items-center gap-2">
        <Chip tone={state.tone} dot live={state.live} halted={state.halted} className={state.chip === "backlog" ? "border-dashed border-line-strong" : undefined} {...(statusHelp === undefined ? {} : { title: statusHelp })}>
          {status}
        </Chip>
        <span
          className={cx("ml-auto truncate font-mono text-meta-sm tabular", task.state === "needs_input" ? "text-need-fg" : "text-muted")}
          title={dateTime(when.at)}
        >
          {elapsed}
        </span>
      </span>
      <KindTitleLine kind="task" need={task.state === "needs_input"} className="flex items-baseline gap-1.5">
        <IdTag id={task.id} />
        <span className={cx("truncate text-ui font-medium", task.status === "closed" && "text-muted")} title={task.title}>
          {task.title}
        </span>
      </KindTitleLine>
      <span className={cx(underKindClass, "flex min-w-0 items-center gap-1 font-mono text-meta-sm")} title={metadata}>
        <ProjectLabel projects={[{ id: task.projectId, title: task.projectTitle }]} link={false} title={false} className="min-w-[3ch]" />
        {separator}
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
        "absolute rounded-control border bg-surface",
        rowHoverClass,
        task.state === "running" || task.state === "launching" ? "border-run" : task.state === "needs_input" ? "border-need" : "border-line-strong",
        task.status === "backlog" && "border-dashed",
        selected && "outline outline-1 -outline-offset-2 outline-fg",
      )}
      style={{ left: x, top: y, width: SIZE.nodeW, height: SIZE.nodeH }}
    >
      <TextButton aria-pressed={selected} aria-label={label} onClick={() => onSelect(task.id)} data-row-target="" className={cx(controlClass, "hidden lg:flex")}>
        {content}
      </TextButton>
      <TextLink to={`/tasks/${task.id}`} aria-label={label} data-row-target="" className={cx(controlClass, "flex lg:hidden")}>
        {content}
      </TextLink>
    </li>
  );
}

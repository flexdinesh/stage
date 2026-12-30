import { useMemo } from "react";
import type { TreeDetail } from "../../api/types.ts";
import { layoutLevels, memberProjectCount } from "../../lib/trees.ts";
import { TreeNode, nestedRowClass } from "./TreeNode.tsx";
import { Skeleton, SkeletonBar, cx, rowClass } from "../ui.tsx";

/**
 * Wide-list columns: level, state, task, needs (up to 8rem, then truncated), in state, action (rows join the list's
 * subgrid). They switch on the list's own width (`@container/tree`), not the viewport: the side panel narrows the list
 * without changing the viewport. Only the task column gives up width.
 */
const COLUMNS = "@3xl/tree:grid @3xl/tree:grid-cols-[44px_auto_minmax(0,1fr)_fit-content(8rem)_auto_auto]";

const HEAD = ["L", "State", "Task", "Needs", "In state", ""];

/**
 * The tree as a graph list: one ruled row per member in level order (roots first, each level ordered by its needs),
 * a stronger rule between levels. `nested`: it folds out under its tree's row, so narrow rows step in under that title.
 */
export function TreeView({
  tree,
  nested = false,
  selected,
  onSelect,
  onReview,
}: {
  tree: TreeDetail;
  nested?: boolean;
  selected: number | null;
  onSelect: (id: number) => void;
  /** A row's Review opened its Complete drawer (the tree view selects that row behind it). */
  onReview?: (id: number) => void;
}) {
  const levels = useMemo(() => layoutLevels(tree.tasks), [tree.tasks]);
  const byId = useMemo(() => new Map(tree.tasks.map((t) => [t.id, t])), [tree.tasks]);
  const showProject = memberProjectCount(tree.tasks) > 1;

  return (
    <div className="@container/tree">
      <ul className={COLUMNS} aria-label="Tree tasks in level order">
        <li aria-hidden className="col-span-6 grid-cols-subgrid border-b border-line @max-3xl/tree:hidden @3xl/tree:grid">
          {HEAD.map((h, i) => (
            <span key={i} className={`label-caps py-1.5 text-muted ${i === 0 ? "pl-3" : "px-2"} ${i === 4 ? "text-right" : ""}`}>
              {h}
            </span>
          ))}
        </li>
        {levels.flatMap((band, l) =>
          band.map((id, i) => {
            const task = byId.get(id);
            if (task === undefined) return null;
            return (
              <TreeNode
                key={id}
                task={task}
                byId={byId}
                level={l}
                firstOfLevel={i === 0}
                endsLevel={i === band.length - 1 && l < levels.length - 1}
                selected={selected === id}
                onSelect={onSelect}
                onReview={onReview}
                showProject={showProject}
                nested={nested}
              />
            );
          }),
        )}
      </ul>
    </div>
  );
}

/** Skeleton title bar widths, one per placeholder row. */
const SKELETON_WIDTHS = ["w-1/3", "w-1/4", "w-2/5", "w-1/3", "w-1/4"];

/** Loading placeholder: pulsing rows. */
export function TreeViewSkeleton({ nested = false }: { nested?: boolean }) {
  return (
    <Skeleton label="Loading tree" className="@container/tree">
      {SKELETON_WIDTHS.map((w, i) => (
        <div key={i} className={cx(rowClass, "flex h-[60px] items-center gap-3 @3xl/tree:h-[52px]", nested && nestedRowClass)}>
          <SkeletonBar className="h-3 w-6" />
          <SkeletonBar className="h-4 w-20" />
          <SkeletonBar className={cx("h-3.5", w)} />
        </div>
      ))}
    </Skeleton>
  );
}

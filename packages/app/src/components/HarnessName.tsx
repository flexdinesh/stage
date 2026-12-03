import { useHarnesses } from "../api/queries.ts";
import type { Task } from "../api/types.ts";
import { NO_HARNESS, isRetired } from "../lib/harnesses.ts";
import { HarnessMark } from "./HarnessMark.tsx";
import { Chip, cx } from "./ui.tsx";

/** `replaced`: the task's connection was replaced by another instance of its harness (read-only history). */
export function ReplacedChip({ task, className }: { task: Pick<Task, "harness" | "connectionActive" | "connectionLabel">; className?: string }) {
  const { kindName } = useHarnesses();
  if (!isRetired(task)) return null;
  const label = task.connectionLabel === "" ? kindName(task.harness) : `${kindName(task.harness)} '${task.connectionLabel}'`;
  return (
    <Chip tone="idle" title={`Ran on ${label}, which was replaced. Read-only.`} className={className}>
      replaced
    </Chip>
  );
}

/** The task's harness mark and name, with the `replaced` chip when its connection was replaced; muted "No harness yet" with none. */
export function HarnessName({ task, className }: { task: Pick<Task, "harness" | "connectionActive" | "connectionLabel">; className?: string }) {
  const { kindName } = useHarnesses();
  if (task.harness === null) return <span className={cx("text-muted", className)}>{NO_HARNESS}</span>;
  return (
    <span className={cx("inline-flex items-center gap-1.5", className)}>
      <span className="inline-flex items-center gap-[5px]">
        <HarnessMark kind={task.harness} label={false} />
        {kindName(task.harness)}
      </span>
      <ReplacedChip task={task} />
    </span>
  );
}

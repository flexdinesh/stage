// A session's way back to its harness. Open in <harness> when the host has a destination; else the resume command for a
// harness whose sessions resume in its own client (Claude Code, Codex). Logic: lib/harnesses.ts sessionAction.
// Task detail's Session toolbar keeps the command as a Copy resume command button (SessionActionButton). Rows, toasts and
// the inbox show it only while the user must answer there, as one mono line with a copy icon (ResumeCommand).
// A session on a remote machine names that machine, where the command must run (lib/machines.ts resumeLabel).
import { useHarnesses, useMachines } from "../api/queries.ts";
import type { SessionAction } from "../lib/harnesses.ts";
import { resumeLabel, resumeMachine } from "../lib/machines.ts";
import { IconCheck, IconCopy, IconOpen } from "./icons.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { AppButton, AppIconButton, CopyButton, IconButton, copyStatusText, cx, useCopy, type Variant } from "./ui.tsx";

/** The machine a session's resume command must run on, when it is a remote one. */
function useResumeMachine(connectionId: number | null) {
  const harnesses = useHarnesses();
  const { machines } = useMachines();
  const id = harnesses.connection(connectionId)?.machineId ?? 0;
  return { machine: resumeMachine(machines, id), color: machines.find((m) => m.id === id)?.color };
}

const resumeTitle = (machine: string | undefined, command: string) =>
  machine === undefined ? command : `Run it in a terminal on ${machine}: ${command}`;

export function SessionActionButton({
  action,
  name,
  variant = "secondary",
  small = false,
  iconOnly = false,
  className,
  connectionId,
}: {
  action: SessionAction | null;
  /** The harness's display name ("Open in T3"). */
  name: string;
  variant?: Variant;
  small?: boolean;
  /** Open as a lean icon button (a list row's secondary Open); its name and tooltip still say Open in {name}. */
  iconOnly?: boolean;
  className?: string;
  /** The session's connection: its machine, when remote, is named on Copy resume command. */
  connectionId: number | null;
}) {
  const { machine } = useResumeMachine(connectionId);
  if (action === null) return null;
  if (action.kind === "open") {
    if (iconOnly) {
      return <AppIconButton href={action.href} label={`Open in ${name}`} icon={IconOpen} variant={variant} small={small} {...(className === undefined ? {} : { className })} />;
    }
    return (
      <AppButton href={action.href} variant={variant} small={small} {...(className === undefined ? {} : { className })}>
        Open in {name}
      </AppButton>
    );
  }
  return <CopyButton text={action.command} label={resumeLabel(machine)} title={resumeTitle(machine, action.command)} small={small} variant={variant} className={className} />;
}

/**
 * A waiting session's resume command on a row or toast: the command in mono (truncated, whole in its tooltip), the
 * remote machine it must run on, and a ghost copy icon. One control, no fill: the row's state carries the urgency.
 */
export function ResumeCommand({ command, connectionId, className }: { command: string; connectionId: number | null; className?: string }) {
  const { machine, color } = useResumeMachine(connectionId);
  const [status, copy] = useCopy();
  const label = copyStatusText(status, resumeLabel(machine));
  return (
    <div className={cx("flex min-w-0 items-center gap-2 font-mono text-meta text-muted", className)}>
      {machine === undefined ? null : <span className="shrink-0">on <MachineName name={machine} color={color} /></span>}
      <code title={resumeTitle(machine, command)} className="min-w-0 truncate text-fg">
        {command}
      </code>
      <IconButton
        small
        variant="ghost"
        label={label}
        icon={status === "copied" ? IconCheck : IconCopy}
        onClick={() => copy(command)}
        data-failed={status === "failed" || undefined}
        className="-my-1 shrink-0 data-failed:text-bad"
      />
      <span className="sr-only" aria-live="polite">
        {status === "idle" ? "" : label}
      </span>
    </div>
  );
}

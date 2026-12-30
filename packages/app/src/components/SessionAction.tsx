// A session's way back to its harness. Open in <harness> on the harness's own machine (lib/hostState.ts
// useSessionDestination); else the resume command for a harness whose sessions resume in its own client (Claude Code,
// Codex). Logic: lib/harnesses.ts sessionAction. A waiting session with neither says where to answer (AnswerElsewhere).
// Task detail's Session toolbar keeps the command as a Copy resume command button (SessionActionButton). Rows, toasts and
// the inbox show it only while the user must answer there, as one mono line with a copy icon (ResumeCommand).
// A session on a remote machine names that machine, where the command must run (lib/machines.ts resumeLabel).
import { useHarnesses, useMachines } from "../api/queries.ts";
import type { SessionAction } from "../lib/harnesses.ts";
import { resumeLabel, resumeMachine } from "../lib/machines.ts";
import { HarnessLabel } from "./HarnessMark.tsx";
import { IconCheck, IconCopy, IconOpen } from "./icons.tsx";
import { MachineName } from "./MachineLabel.tsx";
import { AppButton, AppIconButton, CopyButton, IconButton, copyStatusText, cx, useCopy, type Variant } from "./ui.tsx";

/** The machine a session's resume command must run on, when it is a remote one. */
function useResumeMachine(connectionId: number | null) {
  const harnesses = useHarnesses();
  const { machines } = useMachines();
  const id = harnesses.connection(connectionId)?.machineId ?? 0;
  return { machine: resumeMachine(machines, id), look: machines.find((m) => m.id === id) };
}

const resumeTitle = (machine: string | undefined, command: string) =>
  machine === undefined ? command : `Run it in a terminal on ${machine}: ${command}`;

export function SessionActionButton({
  action,
  name,
  variant = "secondary",
  small = false,
  iconOnly = false,
  brief = false,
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
  /** Open reads just "Open" (a work row's action slot); its name and tooltip say Open in {name}. */
  brief?: boolean;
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
      <AppButton href={action.href} variant={variant} small={small} {...(className === undefined ? {} : { className })} {...(brief ? { label: `Open in ${name}` } : {})}>
        {brief ? "Open" : `Open in ${name}`}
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
  const { machine, look } = useResumeMachine(connectionId);
  const [status, copy] = useCopy();
  const label = copyStatusText(status, resumeLabel(machine));
  return (
    <div className={cx("flex min-w-0 items-center gap-2 font-mono text-meta text-muted", className)}>
      {machine === undefined ? null : <span className="shrink-0">on <MachineName name={machine} look={look} /></span>}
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

/** Where a waiting session is answered: its harness, and its machine when there are several. Null for an unknown or replaced connection. */
export function useAnswerPlace(connectionId: number | null) {
  const connection = useHarnesses().connection(connectionId);
  const { machines } = useMachines();
  if (connection === undefined || !connection.active) return null;
  return { harness: connection.harness, machine: machines.length > 1 ? machines.find((m) => m.id === connection.machineId) : undefined };
}

/**
 * Where to answer a session that waits on the user when Stage can't answer it and this device can't open it: "Answer in
 * T3 on devbox". Words, not a control: the next step is on another device. The machine is named when there are
 * several. Nothing for an unknown or replaced connection. `ink` sets it all in Ink Text (on a tinted surface).
 */
export function AnswerElsewhere({ connectionId, ink = false, machineClassName, className }: {
  connectionId: number | null;
  ink?: boolean;
  /** Where the surface drops the machine (a narrow tree row, whose run line names it). */
  machineClassName?: string;
  className?: string;
}) {
  const place = useAnswerPlace(connectionId);
  if (place === null) return null;
  const { harness, machine } = place;
  return (
    <span className={cx("text-small", ink ? "text-fg" : "text-muted", className)}>
      Answer in <HarnessLabel kind={harness} className="align-bottom text-fg" />
      {machine === undefined ? null : <span className={machineClassName}> on <MachineName name={machine.label} look={machine} className="align-bottom text-fg" /></span>}
    </span>
  );
}

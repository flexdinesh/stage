import {
  ArchiveIcon,
  ArrowRightIcon,
  AppWindowIcon,
  ArrowUpRightIcon,
  BellIcon,
  BotIcon,
  CalendarClockIcon,
  ChartNoAxesColumnIcon,
  CheckIcon,
  ChevronDownIcon,
  ChevronsUpDownIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  ChevronUpIcon,
  ClockIcon,
  CopyIcon,
  CornerLeftUpIcon,
  EllipsisIcon,
  FileCodeIcon,
  FileTextIcon,
  FolderIcon,
  FunnelIcon,
  GitMergeIcon,
  GitPullRequestClosedIcon,
  GitPullRequestDraftIcon,
  GitPullRequestIcon,
  ImageIcon,
  InboxIcon,
  LinkIcon,
  MenuIcon,
  ListChecksIcon,
  MinusIcon,
  MessageSquareIcon,
  MonitorIcon,
  MoonIcon,
  NetworkIcon,
  PauseIcon,
  PencilIcon,
  PinIcon,
  PlayIcon,
  PlugIcon,
  PlusIcon,
  RefreshCwIcon,
  RepeatIcon,
  RotateCcwIcon,
  SearchIcon,
  ScanIcon,
  ServerCogIcon,
  ServerIcon,
  SettingsIcon,
  SlidersHorizontalIcon,
  TerminalIcon,
  Trash2Icon,
  SunIcon,
  Undo2Icon,
  UsersIcon,
  WrenchIcon,
  TriangleAlertIcon,
  XIcon,
  type LucideIcon,
} from "lucide-react";
import type { ReactNode } from "react";
import type { MachineIconName } from "../api/types.ts";

type IconProps = { size?: number; label?: string };

/**
 * Lucide, sharpened: square caps, miter joins and a constant 1.33px stroke at every size,
 * so the line weight matches the sharp grid. `filled` fills closed shapes in the stroke color.
 * Unlabelled icons are decorative.
 */
function sharp(Glyph: LucideIcon, defaultSize = 16, filled = false) {
  return function Icon({ size = defaultSize, label }: IconProps) {
    return (
      <Glyph
        size={size}
        fill={filled ? "currentColor" : "none"}
        strokeWidth={1.33}
        absoluteStrokeWidth
        strokeLinecap="square"
        strokeLinejoin="miter"
        role={label === undefined ? undefined : "img"}
        aria-hidden={label === undefined ? true : undefined}
        aria-label={label}
        className="shrink-0"
      />
    );
  };
}

/** Dashboard: an inbox tray, the work waiting on you. */
export const IconDashboard = sharp(InboxIcon);
/** A harness's plan (an agent's to-do list) in session activity; never a Stage task, which is `IconTaskKind`. */
export const IconPlan = sharp(ListChecksIcon);
export const IconMessage = sharp(MessageSquareIcon);
export const IconCommand = sharp(TerminalIcon);
export const IconTool = sharp(WrenchIcon);
/** Schedules view: a calendar with a clock. */
export const IconSchedules = sharp(CalendarClockIcon);
/** Notes view. */
export const IconNotes = sharp(FileTextIcon);
export const IconStats = sharp(ChartNoAxesColumnIcon);
export const IconMachines = sharp(ServerIcon);
export const IconAgentSetup = sharp(BotIcon);
export const IconSnippets = sharp(FileCodeIcon);
export const IconSettings = sharp(SlidersHorizontalIcon);
/** The phone More tab. */
export const IconMenu = sharp(MenuIcon);
/** Settings menu trigger (the sidebar's bottom row): a cog. */
export const IconCog = sharp(SettingsIcon);
export const IconAdmin = sharp(UsersIcon);
/** Teams v1 instance administration (teams, accounts), distinct from a team's people. */
export const IconInstance = sharp(ServerCogIcon);
export const IconMore = sharp(EllipsisIcon);
/** Rename: edit a title in place. */
export const IconArchive = sharp(ArchiveIcon);
export const IconTrash = sharp(Trash2Icon);
export const IconPencil = sharp(PencilIcon);
export const IconSearch = sharp(SearchIcon);
export const IconFilter = sharp(FunnelIcon, 14);
export const IconUndo = sharp(Undo2Icon);
export const IconPlus = sharp(PlusIcon);
export const IconMinus = sharp(MinusIcon);
export const IconCheck = sharp(CheckIcon);
export const IconClose = sharp(XIcon);
export const IconBack = sharp(ChevronLeftIcon);
export const IconForward = sharp(ChevronRightIcon);
/** Level step in the task detail tree bar. */
export const IconStep = sharp(ChevronRightIcon, 12);
export const IconArrowRight = sharp(ArrowRightIcon);
export const IconChevronDown = sharp(ChevronDownIcon);
export const IconChevronUp = sharp(ChevronUpIcon);
/** Opens a switcher between peers (the team switcher). */
export const IconSwitch = sharp(ChevronsUpDownIcon, 14);
/** A duotone shape on a 13x12 grid, one unit a pixel: a 1px edge (`evenodd` cuts the inside out), then the inside. */
const pixels = (edge: string, fill: string): ReactNode => (
  <>
    <path className="machine-fill" d={fill} />
    <path fill="currentColor" fillRule="evenodd" d={edge} />
  </>
);

/**
 * Every machine icon. The operating system logos take the same duotone, scaled from a 24 unit box so the edge stays
 * about a pixel: macOS and Ubuntu are simple-icons paths (CC0); Arch and Debian are redrawn heavier than the official
 * marks, whose thin parts vanish at 12px; Windows is four panes on the pixel grid.
 */
const MACHINE_SHAPES: Record<MachineIconName | "unknown", ReactNode> = {
  laptop: pixels("M2 1h9v7H2zM3 2v5h7V2zM0 9h13v2H0z", "M3 2h7v5H3z"),
  desktop: pixels("M0 2h13v7H0zM1 3v5h11V3zM9 5v1h2V5zM2 10h9v1H2z", "M1 3h11v5H1z"),
  server: pixels("M0 1h13v4H0zM1 2v2h11V2zM9 2.5v1h2v-1zM0 7h13v4H0zM1 8v2h11V8zM9 8.5v1h2v-1z", "M1 2h11v2H1zM1 8h11v2H1z"),
  unknown: pixels("M0 1h13v8H0zM1 2v6h11V2zM6 9h1v1H6zM3 10h7v1H3z", "M1 2h11v6H1z"),
  windows: pixels(
    "M1 0h5v5H1zM2 1v3h3V1zM7 0h5v5H7zM8 1v3h3V1zM1 6h5v5H1zM2 7v3h3V7zM7 6h5v5H7zM8 7v3h3V7z",
    "M2 1h3v3H2zM8 1h3v3H8zM2 7h3v3H2zM8 7h3v3H8z",
  ),
  macos: (
    <path
      className="machine-fill" transform="translate(1.05 .55) scale(.455)" stroke="currentColor" strokeWidth={2.2} strokeLinejoin="round"
      d="M12.152 6.896c-.948 0-2.415-1.078-3.96-1.04-2.04.027-3.91 1.183-4.961 3.014-2.117 3.675-.546 9.103 1.519 12.09 1.013 1.454 2.208 3.09 3.792 3.039 1.52-.065 2.09-.987 3.935-.987 1.831 0 2.35.987 3.96.948 1.637-.026 2.676-1.48 3.676-2.948 1.156-1.688 1.636-3.325 1.662-3.415-.039-.013-3.182-1.221-3.22-4.857-.026-3.04 2.48-4.494 2.597-4.559-1.429-2.09-3.623-2.324-4.39-2.376-2-.156-3.675 1.09-4.61 1.09zM15.53 3.83c.843-1.012 1.4-2.427 1.245-3.83-1.207.052-2.662.805-3.532 1.818-.78.896-1.454 2.338-1.273 3.714 1.338.104 2.715-.688 3.559-1.701"
    />
  ),
  arch: (
    <path
      className="machine-fill" transform="translate(.5) scale(.5)" stroke="currentColor" strokeWidth={2}
      d="M11.39 1.6C8.6 9 5 15.4 1.2 22C4 20.4 6.6 19.4 9 19C8.7 15.6 10 13.3 11.7 13.3C13.4 13.3 14.6 15.6 14.2 19C16.8 19.5 19.4 20.5 22 22C18 14.8 14 7.6 11.39 1.6z"
    />
  ),
  debian: (
    <g transform="translate(.9 .1) scale(.49)">
      <path className="machine-fill" d="M3.1 10.6C3.4 5.1 7.6 1.3 12.7 1.3C17.6 1.3 20.9 4.7 20.6 9C20.3 13.4 17.1 16 13.6 15.8C10.6 16 7.6 15.6 4.1 14.6C3.3 13.2 3 12 3.1 10.6z" />
      <path
        fill="none" stroke="currentColor" strokeWidth={2.1}
        d="M12.8 23.2C6.6 20.6 2.9 15.8 3.1 10.6C3.4 5.1 7.6 1.3 12.7 1.3C17.6 1.3 20.9 4.7 20.6 9C20.3 13.4 17.1 16 13.6 15.8C10.5 15.6 8.5 13.1 8.8 10.5C9.1 8 11.2 6.5 14 6.9"
      />
    </g>
  ),
  ubuntu: (
    <g transform="translate(.5) scale(.5)">
      <circle className="machine-fill" cx={12.6} cy={11.9} r={9} />
      <path
        fill="currentColor"
        d="M17.61.455a3.41 3.41 0 0 0-3.41 3.41 3.41 3.41 0 0 0 3.41 3.41 3.41 3.41 0 0 0 3.41-3.41 3.41 3.41 0 0 0-3.41-3.41zM12.92.8C8.923.777 5.137 2.941 3.148 6.451a4.5 4.5 0 0 1 .26-.007 4.92 4.92 0 0 1 2.585.737A8.316 8.316 0 0 1 12.688 3.6 4.944 4.944 0 0 1 13.723.834 11.008 11.008 0 0 0 12.92.8zm9.226 4.994a4.915 4.915 0 0 1-1.918 2.246 8.36 8.36 0 0 1-.273 8.303 4.89 4.89 0 0 1 1.632 2.54 11.156 11.156 0 0 0 .559-13.089zM3.41 7.932A3.41 3.41 0 0 0 0 11.342a3.41 3.41 0 0 0 3.41 3.409 3.41 3.41 0 0 0 3.41-3.41 3.41 3.41 0 0 0-3.41-3.41zm2.027 7.866a4.908 4.908 0 0 1-2.915.358 11.1 11.1 0 0 0 7.991 6.698 11.234 11.234 0 0 0 2.422.249 4.879 4.879 0 0 1-.999-2.85 8.484 8.484 0 0 1-.836-.136 8.304 8.304 0 0 1-5.663-4.32zm11.405.928a3.41 3.41 0 0 0-3.41 3.41 3.41 3.41 0 0 0 3.41 3.41 3.41 3.41 0 0 0 3.41-3.41 3.41 3.41 0 0 0-3.41-3.41z"
      />
    </g>
  ),
};

/**
 * A machine (where a project's workspaces or a task run), drawn as its operating system's logo or its form factor: a
 * laptop, a mini PC (any desktop), a stacked server, or a monitor until it reports one. A crisp edge in currentColor
 * around a pale inside (`machine-fill`, index.css), so the color can be light and the shape still reads at 12px; drawn
 * here to keep square corners. Decorative, and only ever shown through `MachineIcon` (MachineLabel.tsx), which adds the
 * color and lines it up with the name.
 */
export function IconMachine({ icon }: { icon: MachineIconName | null }) {
  return (
    <svg viewBox="0 0 13 12" width={13} height={12} aria-hidden className="shrink-0">
      {MACHINE_SHAPES[icon ?? "unknown"]}
    </svg>
  );
}

/**
 * Auto: Stage picks the machine. A computer with a face, duotone on the machine icon's grid, always in the light grey
 * `machine-auto`: no machine preset is grey, so Auto never reads as one of the machines.
 */
export function IconAutoMachine() {
  return (
    <svg viewBox="0 0 13 12" width={13} height={12} aria-hidden className="machine-auto shrink-0">
      {pixels("M0 0h13v9H0zM1 1v7h11V1zM4 2h1v2H4zM8 2h1v2H8zM4 5h1v1h3V5h1v1H8v1H5V6H4zM5 9h3v1H5zM3 10h7v1H3z", "M1 1h11v7H1z")}
    </svg>
  );
}

/**
 * A Stage project, leading every project name (ProjectLabel) as the machine glyph leads a machine's: a square-cornered
 * folder, drawn here because Lucide's folder rounds its corners. 1.33px stroke like the sharpened set.
 */
export function IconProject({ size = 12, label }: IconProps) {
  return (
    <svg
      viewBox="0 0 12 12"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth={1.33}
      strokeLinecap="square"
      strokeLinejoin="miter"
      role={label === undefined ? undefined : "img"}
      aria-hidden={label === undefined ? true : undefined}
      aria-label={label}
      className="shrink-0"
    >
      <path d="M1.5 2.5h3.5l1 1.5h4.5v5.5h-9z" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}

/** Folder browser: a folder row, and Up to the parent folder. */
export const IconFolder = sharp(FolderIcon, 14);
export const IconFolderUp = sharp(CornerLeftUpIcon);
/** Theme: monitor (system), sun (light), moon (dark). */
export const IconThemeSystem = sharp(MonitorIcon);
export const IconSun = sharp(SunIcon);
export const IconMoon = sharp(MoonIcon);
export const IconChainLink = sharp(LinkIcon, 12);
/** Open a session in its harness: one glyph for every harness (list rows; the run line names the harness). */
export const IconOpen = sharp(ArrowUpRightIcon);
/** The Stage desktop app. */
export const IconAppWindow = sharp(AppWindowIcon, 14);
/** Copy to the clipboard (Copy for agent). */
export const IconPullRequest = sharp(GitPullRequestIcon, 14);
export const IconPullRequestDraft = sharp(GitPullRequestDraftIcon, 14);
export const IconPullRequestMerged = sharp(GitMergeIcon, 14);
export const IconPullRequestClosed = sharp(GitPullRequestClosedIcon, 14);
export const IconCopy = sharp(CopyIcon, 14);
/** A document to read (Full brief). */
export const IconFile = sharp(FileTextIcon, 14);
export const IconImage = sharp(ImageIcon);
export const IconBell = sharp(BellIcon);
/** Status button: a problem (need or bad tone), still checking, nothing connected. */
export const IconTriangleAlert = sharp(TriangleAlertIcon);
export const IconRefresh = sharp(RefreshCwIcon);
export const IconReset = sharp(RotateCcwIcon);
export const IconPlug = sharp(PlugIcon);
/** Clock: a session activity event. */
export const IconClock = sharp(ClockIcon, 12);
/** Pause and resume a schedule. */
export const IconPause = sharp(PauseIcon);
export const IconPin = sharp(PinIcon);
export const IconPlay = sharp(PlayIcon);
/** Recurring schedule. */
export const IconRepeat = sharp(RepeatIcon, 12);
/** Task tree: a need over its dependents. */
export const IconTree = sharp(NetworkIcon);
/**
 * The task glyph at each size it is drawn: outer square inset and width, core inset and width, in pixels. The core
 * lands on whole pixels and the outline's centre on half pixels, so neither smears at 1x.
 */
const TASK_GLYPH = {
  11: { inset: 1.5, outer: 8, coreInset: 4, core: 3 },
  12: { inset: 1.5, outer: 9, coreInset: 4, core: 4 },
  16: { inset: 2.5, outer: 11, coreInset: 6, core: 4 },
  24: { inset: 3.5, outer: 17, coreInset: 9, core: 6 },
} as const;
export type TaskGlyphSize = keyof typeof TASK_GLYPH;

/**
 * A single task, everywhere a task is named: a square outline around a solid core, one unit of work (the tree's
 * counterpart is the network). Bare in navigation and trails; inside its kind-mark slot in rows. Drawn per size on a
 * pixel grid (`TASK_GLYPH`) with the sharpened 1.33px stroke, so only those sizes exist.
 */
export function IconTaskKind({ size = 16, label }: { size?: TaskGlyphSize; label?: string }) {
  const g = TASK_GLYPH[size];
  return (
    <svg
      viewBox={`0 0 ${size} ${size}`}
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth={1.33}
      strokeLinecap="square"
      strokeLinejoin="miter"
      role={label === undefined ? undefined : "img"}
      aria-hidden={label === undefined ? true : undefined}
      aria-label={label}
      className="shrink-0"
    >
      <rect x={g.inset} y={g.inset} width={g.outer} height={g.outer} />
      <rect x={g.coreInset} y={g.coreInset} width={g.core} height={g.core} fill="currentColor" stroke="none" />
    </svg>
  );
}
export const IconFitGraph = sharp(ScanIcon);

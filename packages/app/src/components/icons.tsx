import {
  ArrowRightIcon,
  ArrowUpRightIcon,
  BellIcon,
  CalendarClockIcon,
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
  ImageIcon,
  InboxIcon,
  LinkIcon,
  ListChecksIcon,
  MinusIcon,
  MessageSquareIcon,
  MonitorIcon,
  MoonIcon,
  NetworkIcon,
  PencilIcon,
  PlugIcon,
  PlusIcon,
  RefreshCwIcon,
  RepeatIcon,
  SearchIcon,
  ScanIcon,
  ServerCogIcon,
  SettingsIcon,
  SlidersHorizontalIcon,
  TerminalIcon,
  SunIcon,
  UsersIcon,
  WrenchIcon,
  TriangleAlertIcon,
  XIcon,
  type LucideIcon,
} from "lucide-react";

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
export const IconSnippets = sharp(FileCodeIcon);
export const IconSettings = sharp(SlidersHorizontalIcon);
/** Settings menu trigger (sidebar bottom row, phone More tab): a cog. */
export const IconCog = sharp(SettingsIcon);
export const IconAdmin = sharp(UsersIcon);
/** Teams v1 instance administration (teams, accounts), distinct from a team's people. */
export const IconInstance = sharp(ServerCogIcon);
export const IconMore = sharp(EllipsisIcon);
/** Rename: edit a title in place. */
export const IconPencil = sharp(PencilIcon);
export const IconSearch = sharp(SearchIcon);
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
/**
 * A machine (where a project's workspaces or a task run): a square-cornered screen on a stand, drawn here because
 * Lucide's monitor rounds its corners. 1.33px stroke like the sharpened set.
 */
export function IconMachine({ size = 11, label }: IconProps) {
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
      <rect x="1.5" y="2" width="9" height="6.2" vectorEffect="non-scaling-stroke" />
      <path d="M4 10.4h4M6 8.2v2.2" vectorEffect="non-scaling-stroke" />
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
/** Copy to the clipboard (Copy for agent). */
export const IconCopy = sharp(CopyIcon, 14);
/** A document to read (Full brief). */
export const IconFile = sharp(FileTextIcon, 14);
export const IconImage = sharp(ImageIcon);
export const IconBell = sharp(BellIcon);
/** Status button: a problem (need or bad tone), still checking, nothing connected. */
export const IconTriangleAlert = sharp(TriangleAlertIcon);
export const IconRefresh = sharp(RefreshCwIcon);
export const IconPlug = sharp(PlugIcon);
/** Clock: a session activity event. */
export const IconClock = sharp(ClockIcon, 12);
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

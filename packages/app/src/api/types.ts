// REST contract types. Mirrors docs/api.md and docs/api/*.md exactly; change both together.
// Timestamps are ISO 8601 strings. App ids are numbers; T3 ids are strings.

// ---- Enums ----

export const TASK_STATES = [
  "backlog",
  "launching",
  "running",
  "needs_input",
  "done",
  "failed",
  "interrupted",
  "cancelled",
] as const;
export type TaskState = (typeof TASK_STATES)[number];

/**
 * Who runs a tree or task (ADR 0023): stage (Stage launches a member once its needs are completed; roots wait for a
 * start) or agent (Stage launches nothing on its own; a member whose needs are completed reads ready to claim).
 */
export const RUN_BY = ["stage", "agent"] as const;
export type RunBy = (typeof RUN_BY)[number];

/**
 * Whether an agent's done report (or an inferred completion) completes the task (optional), or leaves it done for a
 * person to complete (required). A person's own completion counts either way.
 */
export const REVIEWS = ["optional", "required"] as const;
export type Review = (typeof REVIEWS)[number];

/**
 * Teams v1 work visibility (docs/api/shared-work.md#visibility, #896): team (every member reads and edits it) or private (its owner
 * and the owner's agents only). Set at creation only; a tree and its members share one.
 */
export const VISIBILITIES = ["team", "private"] as const;
export type Visibility = (typeof VISIBILITIES)[number];

/**
 * Whether the caller may start a task at its destination (docs/api/shared-work.md#starts, #898). A hint: the start rechecks.
 * Legacy servers omit it.
 */
export interface StartEligibility {
  allowed: boolean;
  reason?: "destination_required" | "destination_unavailable" | (string & {});
}

/** Why Stage stopped starting work on its own (docs/api/shared-work.md#automation, #899). */
export type AutomationPauseReason = "confirmation_required" | "access_lost" | "authorization_required";

/**
 * A schedule's or candidate task's automatic starts under its stored authorizer (Teams v1, run by Stage). `revision` is
 * the current instructions' revision, the `expectedRevision` a resume confirms; `canResume` is the caller's Start.
 */
export interface AutomationView {
  state: "active" | "paused";
  reason?: AutomationPauseReason | (string & {});
  revision: number;
  approvedRevision?: number;
  authorizerId?: number;
  canResume: boolean;
}

/** A backlog tree member: blocked (a need is incomplete) or ready (every need completed in a tree run by agent, or no needs). */
export type Readiness = "blocked" | "ready";

/**
 * A task's one status, derived by the server (ADR 0031): closed (closedAt set), else completed (current acceptance),
 * else paused (its pause is in effect, ADR 0042), else to_review (state done), else running (launching, running),
 * failed (failed, interrupted, cancelled),
 * needs_input, or backlog. Readiness and the execution state's detail read as tags beside it.
 */
export const TASK_STATUSES = ["backlog", "running", "needs_input", "to_review", "failed", "paused", "completed", "closed"] as const;
export type TaskStatus = (typeof TASK_STATUSES)[number];

/** Who completed or closed a task or finished a tree: a person, an agent, or Stage (an inferred completion, a migration). */
export type FinishedBy = "user" | "agent" | "system";

/** A completed task's current session observed running (active) or waiting (needs_input) after completion: not a task state. */
export type SessionActivity = "active" | "needs_input";

// ---- Shared ----

export interface SessionRef {
  connectionId: number;
  externalSessionId: string;
}

export interface SecretStatus {
  ref: string;
  state: "pending_input" | "ready" | "pending_approval" | "running" | "denied" | "expired" | "succeeded" | "failed" | "unknown";
  expires: string;
}

/** Owner-only metadata for one live task attempt. Never put this in a query cache. */
export interface SavedEntry {
  id: string;
  name: string;
  version: number;
}

export interface VaultList {
  taskId: number;
  attempt: number;
  projectId: number;
  accountId: number;
  teamId: number;
  machineId: number;
  /** Last spent receiver permit by entry ID. Kept separate from the approval pin. */
  lastUsedAt: Record<string, string>;
  revision: string;
  target: string;
  entries: SavedEntry[];
}

export type VaultChange = { revision: string } & (
  | { action: "create"; name: string; value: string }
  | { action: "replace"; entry: SavedEntry; value: string }
  | { action: "delete"; entry: SavedEntry }
);

/** Direct command only. save is the revision of the current VaultList. */
export type VaultApproval =
  | { save: string; value: string; saved?: never }
  | { saved: SavedEntry; save?: never; value?: never };

export interface HostReview extends SecretStatus {
  reviewId: string;
  state: "pending_input" | "pending_approval";
  taskId: number;
  attempt: number;
  projectId: number;
  teamId: number;
  accountId: number;
  machineId: number;
  worker?: boolean;
  vaultEnabled?: boolean;
  session: SessionRef;
  target: string;
  key: string;
  purpose: string;
  command: { executable: string; args: string[]; dir: string } | null;
  revision: string;
  decision: string;
}

export interface ApiErrorBody {
  error: string;
  /** Machine-readable reason on some 409s (e.g. already_answered, request_stale). */
  code?: string;
  preview?: GroupEdit;
}

/** T3 ProviderOptionSelection, e.g. { id: "effort", value: "low" }. */
export interface ModelOption {
  id: string;
  value: string | boolean;
}

// ---- Health ----

/** GET /api/health: a live Stage server (status/db) and, separately, each connected harness's last known state. */
export interface Health {
  status: "ok" | "error";
  db: "ok" | "error";
  service: "stage";
  identity: string;
  version: string;
  commit: string;
  /** /api contract version; clients refuse a server on another one. */
  apiVersion: number;
  instanceId: string;
  /** The Stage CLI on the server machine's PATH (`stage`, `stage-dev`, or the install's `--cli-name`); absent from an older server. */
  cli?: string;
  /** Present on a server running in shared mode. */
  sharedAccess?: boolean;
  startedAt: string | null;
  harnesses: { kind: Harness; connectionId: number; configured: boolean; connected: boolean; lastError: string | null }[];
}

/**
 * The optional parts of setting up agents, and the skill command for machines where Stage doesn't install its skill
 * (GET /agent-setup). Commands name the server machine's CLI; `stage setup` prints the same text.
 */
export interface AgentSetup {
  cli: string;
  /** Installs the Stage skill globally (`npx skills add flexdinesh/stage -g`). */
  skillCommand: string;
  /** Refreshes an installed skill. */
  skillUpdateCommand: string;
  /** The block to add to a global agent instructions file. */
  snippet: string;
  /** Where the snippet goes (`~/.claude/CLAUDE.md`, `~/.codex/AGENTS.md`). */
  instructionFiles: string[];
  /** Registers stdio MCP with Claude Code and Codex. */
  mcpCommand: string;
  /** Registers stdio MCP with OpenCode. */
  opencodeMcpCommand: string;
}

export interface SyncResult {
  unavailableConnections?: number[];
  projects: number;
  sessions: number;
  finishedAt: string;
}

// ---- Users ----

/** GET /api/me: the acting user, with an email in shared access. */
export interface User {
  id: number;
  displayName: string;
  createdAt: string;
  email?: string | null;
}

export interface AccessStatus {
  mode: "personal" | "setup_pending" | "claimed";
  installationId: string;
  canonicalUrl?: string;
}

export type AccountRole = "admin" | "member";
export interface Account extends User {
  email: string | null;
  role: AccountRole;
  status: "active" | "disabled";
  /** Teams v1 servers only (internal until cutover): instance authority, which grants no team access. */
  instanceAdmin?: boolean;
}

export type TeamRole = "admin" | "member";
/** One of the signed-in account's active team memberships (Teams v1, `GET /api/teams`). */
export interface TeamMembership {
  id: number;
  name: string;
  role: TeamRole;
}

export type GrantKind = "setup" | "invite" | "reset";
export interface GrantInfo {
  email: string | null;
  expiresAt: string;
  /** Teams v1 servers: the team an invitation joins, or the default team a setup claimant administers. */
  teamName?: string;
  /** Teams v1 servers: the team role the link grants. */
  role?: TeamRole;
}

/** A team's active member (Teams v1, `GET /api/teams/{teamId}/members`, team admins only). */
export interface TeamMember {
  userId: number;
  displayName: string;
  email: string;
  role: TeamRole;
  accountStatus: "active" | "disabled";
}

/** A membership after a role change (`PATCH /api/teams/{teamId}/members/{userId}`). */
export interface TeamMembershipChange {
  teamId: number;
  userId: number;
  role: TeamRole;
  status: string;
}

/** One installation team as instance administration sees it: names and activation only (`GET /api/admin/teams`). */
export interface TeamSummary {
  id: number;
  name: string;
  createdAt: string;
  /** False until the team has had a membership; only then can its first Team Admin be invited. */
  activated: boolean;
}

/** A team invitation's history row; a replaced invitation reads as revoked. */
export interface TeamInvitation {
  id: number;
  email: string;
  role: TeamRole;
  status: "pending" | "used" | "revoked" | "expired";
  createdAt: string;
  expiresAt: string;
}

/** A newly issued team invitation link; `url` appears only here. */
export interface IssuedTeamInvite {
  id: number;
  teamId: number;
  email: string;
  role: TeamRole;
  url: string;
  expiresAt: string;
}

export interface IssuedLink {
  id: number;
  url: string;
  expiresAt: string;
}

export interface AgentCredential {
  token: string;
  expiresAt: string;
  installationId: string;
  /** Teams v1: the account and team the credential acts for (absent on personal and pre-Teams servers). */
  userId?: number;
  teamId?: number;
}

export interface Invitation {
  id: number;
  email: string | null;
  issuerUserId: number | null;
  status: "pending" | "used" | "revoked" | "expired";
  createdAt: string;
  expiresAt: string;
  consumedAt: string | null;
  revokedAt: string | null;
}

// ---- Projects ----

export interface Project {
  id: number;
  title: string;
  bindings: ProjectBinding[];
  aliases: ProjectAlias[];
  archivedAt: string | null;
  createdAt: string;
  /** User id of its creator. */
  createdBy: number;
  /** Machine whose agent gateway forwarded the create; null when not through a gateway. */
  sourceMachineId: number | null;
  updatedAt: string;
  /** Latest session or task update; null when none. */
  lastActivityAt: string | null;
  /** "discovered" when harness discovery imported it. */
  origin: "discovered" | null;
  importedAt: string | null;
  /** Normalized origin remotes (host/owner/name) of its bound workspaces. Search metadata only. */
  repos: string[];
}

/** Projects one connection's discovery created in the last 7 days. */
export interface ImportSummary {
  connectionId: number;
  harness: Harness;
  count: number;
  at: string;
}

export interface ProjectList {
  projects: Project[];
  imports: ImportSummary[];
}

export interface GroupWorkspace {
  connectionId: number;
  workspaceId: string;
  machineId: number;
  title: string;
  path: string;
  catalogState: "listed" | "retired" | "missing" | "archived";
  /** Why the harness won't start a session in this listed workspace ("" when nothing known stops it). */
  blockedReason: string;
}

export interface ProjectIconData {
  imageKey?: string;
  initials?: string;
  color?: string;
  connectionId?: number;
}

export interface ProjectGroup extends Pick<Project, "id" | "title" | "archivedAt" | "aliases" | "lastActivityAt"> {
  icon?: ProjectIconData | null;
  automaticIcon?: ProjectIconData | null;
  state: "current" | "empty" | "retired";
  members: GroupWorkspace[];
  relatedProjectIds: number[];
  /** Its members' machines with task activity, the latest active first; absent from an older server. */
  recentMachineIds?: number[];
}

export interface GroupEditInput {
  connectionId: number;
  workspaceId: string;
  targetProjectId: number | null;
}

export interface GroupEdit {
  applied: boolean;
  workspace: GroupWorkspace;
  source: Pick<Project, "id" | "title">;
  target: Pick<Project, "id" | "title"> | null;
  newTitle?: string;
  blocked: { code: string; reason: string } | null;
  previewToken: string;
}

/** An exact workspace offered for selection on one connection. */
export interface Destination {
  connectionId: number;
  workspaceId: string;
  groupProjectId?: number;
  title: string;
  connectionLabel: string;
  machineLabel: string;
  discriminator?: string;
  available: boolean;
  reason?: string;
}

export interface DestinationCatalog {
  projects: Pick<Project, "id" | "title" | "archivedAt" | "aliases">[];
  connections?: Pick<HarnessConnection, "id" | "machineId" | "harness" | "label" | "active" | "configured">[];
  destinations: Destination[];
}

export interface ProjectAlias {
  id: number;
  title: string;
  mergedAt: string;
}

export interface CreateProjectRequest {
  title: string;
}

export interface ProjectBinding {
  id: number;
  projectId: number;
  connectionId: number;
  machineId: number;
  harness: Harness;
  externalProjectId: string;
  title: string;
  workspace: string;
  revision: number;
  status: "available" | "missing" | "changed";
  observedWorkspace: string | null;
  /** False when the binding's connection was replaced: history only, never repaired. */
  connectionActive: boolean;
  /** The connection's T3 environment label or OpenCode address. */
  connectionLabel: string;
  primary: boolean;
  rule: "manual" | "new" | "remote" | "local" | "moved";
  remote: string;
  subpath: string;
  fileHost: number | null;
  evidenceAt: string | null;
  facts: HarnessFact[];
}

export interface WorkspaceRef {
  externalId: string;
  workspace: string;
}

export type WorkspaceReviewReason = "suggested" | "ambiguous" | "declined" | "moved";

export interface WorkspaceResolution {
  outcome: "bound" | "join" | "new" | "review";
  reason: WorkspaceReviewReason | "";
  rule: "existing" | "declined" | "moved" | "external" | "remote" | "local" | "none";
  candidates: number[];
}

export interface Workspace extends WorkspaceRef {
  connectionId: number;
  workspaceId?: string;
  title: string;
  available: boolean;
  importable: boolean;
  harnessArchived: boolean;
  /** Why the harness won't start a session here, in its own words ("" when nothing known stops it). */
  blockedReason: string;
  activeAt: string | null;
  /** When the newest task pinned here was created in Stage, scheduled runs excluded; null when none. */
  lastTaskAt: string | null;
  projectId: number | null;
  groupProjectId?: number | null;
  bindingId: number | null;
  primary: boolean;
  fileHost: number | null;
  canonicalPath: string;
  remote: string;
  subpath: string;
  identityKey: string;
  evidenceAt: string | null;
  evidenceSource: string;
  declined: boolean;
  resolution: WorkspaceResolution;
}

export interface WorkspaceInventory {
  workspaces: Workspace[];
  inventory?: {
    /** offline: its machine is offline; rows are the last complete refresh (available unless that refresh failed). */
    state: "pending" | "refreshing" | "ready" | "stale" | "offline" | "unavailable" | "retired";
    refreshedAt: string | null;
    lastError: string | null;
  };
}

export interface ProjectEvent extends WorkAttribution {
  id: number;
  type: "workspace_moved" | "project_merged" | "project_split" | "workspace_added";
  text: string;
  createdAt: string;
  createdBy: number;
}

// ---- Tasks ----

/** An uploaded image (bytes at GET /api/attachments/:id). */
export interface Attachment {
  id: number;
  name: string;
  mimeType: string;
  sizeBytes: number;
}

/** Accepted image types and limits (server enforces the same). */
export const IMAGE_TYPES = ["image/png", "image/jpeg", "image/gif", "image/webp"] as const;
export const MAX_IMAGES = 8;
export const MAX_IMAGE_BYTES = 10 * 1024 * 1024;

export interface LaunchRecovery {attempt:number; revision:number; phase:string; reason:string; retryAt:string|null; retryCount:number; session:LaunchSession|null}
/** A session the harness returned for an unconfirmed launch before Stage recorded it. */
export interface LaunchSession extends SessionRef { title: string; state: string; links?: ExecutionLinks }
/** Session destinations; `command` resumes it in the harness's own client (copy, never run). */
export interface ExecutionLinks { web?: string; native?: string; command?: string }
/** A harness kind: the server's registry (GET /harnesses) says which exist. */
export type Harness = string;
/** A closure signal the harness reports and the copy that names it (an inferred completion's provenance). */
export interface HarnessClosure { signal: string; provenance: Provenance; setting: string; completed: string; via: string }
/** GET /api/harnesses: one harness kind, its policies and copy, and whether this machine can run it. */
/** A connection setup setting or action input; settings are one object keyed by id (null resets). */
export interface SetupField {
  id: string;
  label: string;
  /** `path`: a filesystem path on the harness's machine (rendered monospace; the harness checks it). */
  kind: "text" | "url" | "secret" | "bool" | "choice" | "path";
  help?: string;
  required?: boolean;
  choices?: { id: string; label: string }[];
}
export type ActionTarget = "connection" | "session" | "project";
export type ActionCaller = "user" | "agent";
export interface HarnessAction {
  id: string;
  label: string;
  target: ActionTarget;
  input?: SetupField[];
  confirm?: string;
  destructive: boolean;
  primary?: boolean;
  callers: ActionCaller[];
  availability: { available: boolean; reason?: string };
}
export type SetupAction = HarnessAction;
export interface HarnessFact {
  id: string;
  label: string;
  value: string;
  tone?: "neutral" | "ok" | "warn" | "bad";
  link?: string;
  copyable?: boolean;
}
export type ConnectionPhase = "disconnected" | "needs_setup" | "connecting" | "connected" | "degraded" | "unavailable";
export interface ActionResult {
  message: string;
  facts?: HarnessFact[];
  link?: string;
  replaced?: number;
  journalError?: string;
}
/** A harness's connection setup schema; hosts render it unless they register a panel for the kind. */
export interface HarnessSetup { fields: SetupField[]; actions: SetupAction[]; disconnect: boolean }
export interface HarnessDescriptor {
  kind: Harness;
  name: string;
  /** Requires a machine profile that permits local harness processes. */
  localProcesses: boolean;
  sessions: "machine" | "cloud";
  stateReasons: string[];
  closures: HarnessClosure[];
  linkSchemes: string[];
  /** Session web links can require a browser address in connection settings. */
  webAddress?: boolean;
  /** The harness can wait on requests Stage can't list: a needs-input session with none listed waits on one of those, not on a reply. The copy says where to answer them. */
  unlistedRequests?: string;
  setup: HarnessSetup;
  /** How the harness names an agent's session: MCP _meta keys it sends per call, and the variable its agents read their session id from. */
  attribution: {
    metaKeys: string[];
    env?: string;
    precedence?: {
      owns?: { env: string; value?: string }[];
      yields?: { env: string; value?: string }[];
    };
    /** It records the client that started each session, so a wrapping harness may run them; env holds that origin in its agents. */
    origin?: { env?: string };
  };
  /** How a launch learns its session identity: reserved before any effect, or correlated by a marker after. */
  launch: "reserved" | "correlated";
  /** It runs other harnesses' sessions and leaves these origins in them; Stage refuses those sessions elsewhere. */
  wraps?: { origins: string[] };
  available: boolean;
  /** Why it cannot run here (e.g. Stage runs in a container); "" when available. */
  reason?: string;
  /** This server has connection setup for it (/harnesses/{kind}/status and friends). */
  connectable: boolean;
  /** Automatic setup for an unconfigured network harness. Manual pairing remains available. */
  localSetup?: { available: boolean; reason?: string };
  discoveryHint?: string;
}
/** Full sync progress and the last completed sync, when the harness reports them. */
export interface HarnessSyncStatus {
  lastError?: string | null;
  lastFullSyncAt?: string | null;
  startedAt?: string | null;
  running: boolean;
  projects: number;
  sessions: number;
}
/** GET /api/harnesses/{kind}/status; D is the harness's own details (its panel's state). */
export interface HarnessStatus<D = unknown> {
  kind: Harness;
  name: string;
  connectionId: number;
  configured: boolean;
  connected: boolean;
  lastError?: string;
  /** A harness-defined word: connected, unpaired, unavailable... */
  state: string;
  reason?: string;
  phase: ConnectionPhase;
  facts?: HarnessFact[];
  fix?: { text: string; command?: string };
  fields: { id: string; value: string; set: boolean; source: "saved" | "default" }[];
  actions: { id: string; available: boolean; reason?: string; code?: string }[];
  details?: D;
  sync?: HarnessSyncStatus;
  /** The connection a setting change or action just retired. */
  replaced?: ReplacedConnection | null;
  message?: string;
  link?: string;
}
/** How this machine runs Stage: desktop (managed service), server (foreground) or container. */
export interface MachineProfile { kind: "desktop" | "server" | "container"; localProcesses: boolean }
/** GET /api/harnesses (the local machine) and GET /api/machines/{id}/harnesses. */
export interface HarnessesReply { machine: Machine & { profile: MachineProfile }; harnesses: HarnessDescriptor[] }
export type MachineColor =
  | "berry" | "coral" | "copper" | "amber" | "lime" | "fern"
  | "mint" | "lagoon" | "sky" | "denim" | "violet" | "orchid";
/** A machine's hardware form (docs/adr/0032-machine-identity.md "Form factor"). */
export type MachineFormFactor = "laptop" | "desktop" | "server";
/** What a machine's icon draws: an operating system's logo or a hardware form (the same ADR, "Icon"). */
export type MachineIconName = "macos" | "arch" | "debian" | "ubuntu" | "windows" | MachineFormFactor;

/** GET /api/machines: a host that runs harnesses. Machine 1 is local (this server); others run `stage worker`. */
export interface Machine {
  id: number;
  /** Effective preset. Older servers omit it. An absent override means Auto. */
  color?: MachineColor;
  colorOverride?: MachineColor;
  /** The owner's choice, else its OS, else its form factor; null when unknown. Older servers omit it. An absent override means Auto. */
  icon?: MachineIconName | null;
  iconOverride?: MachineIconName;
  /** The icon's source on older servers, which send no `icon`. */
  formFactor?: MachineFormFactor | null;
  label: string;
  kind: "local" | "remote";
  /** Local: always. Remote: its worker is ready to serve requests. */
  online: boolean;
  status: "online" | "offline" | "negotiating" | "needs_update";
  /** Explains ongoing negotiation or which side needs a Stage update. */
  statusReason?: string;
  /** Last worker contact; null for the local machine. */
  lastSeenAt: string | null;
  /** The build it runs; null when unknown. */
  version: string | null;
  /** The OS it reports (docs/adr/0032-machine-identity.md); null when unknown (an older worker). */
  os: MachineOS | null;
  /** The Linux distribution it reports, as its os-release ID; null when unknown or not Linux. Older servers omit it. */
  distro?: string | null;
  /** The Stage CLI on its PATH: the server's own (local), its worker's last report (remote), else inferred from its version. */
  cli: string;
  /** `cli` is a guess from its version: its worker never reported one. */
  cliInferred: boolean;
  createdBy: number;
  createdAt: string;
  /** Its active harness connections. */
  connections: { id: number; harness: Harness; label: string }[];
  /** The build it runs: the server's own for local; what a connected worker reports; null while offline or unreported. */
  build: MachineBuild | null;
  /** A remote machine's worker update state (docs/adr/0015-worker-updates.md); null for the local machine. */
  update: MachineUpdate | null;
  /**
   * The Stage skill of its agents (docs/adr/0047-agent-skill.md); null while offline and when its Stage doesn't manage
   * one (a container, a build of your own). Older servers omit it.
   */
  skill?: MachineSkill | null;
  /**
   * The caller's effective access (Teams v1 shared servers only; absent on personal and legacy servers). `use` false:
   * reached only through connection grants, served minimally (lib/sharing.ts fills the fields it omits).
   */
  access?: MachineAccess;
  /** How loaded it is (docs/adr/0038-machine-load.md); only `level` through connection grants. Older servers omit it. */
  load?: MachineLoad;
  /** Runs that hold back Auto starts there (docs/adr/0040-auto-machine.md); null: no limit. Older servers omit it. */
  runLimit?: number | null;
  /** Why it is busy, at its run limit or by its load ("5 of 5 runs"); null: it is not. Older servers omit it. */
  busy?: string | null;
  /** Whether commands can be requested there (docs/adr/0048-elevated-commands.md). Older servers omit it. */
  elevated?: ElevatedPolicy;
}
export type ElevatedPolicy = "ask" | "off";
/** A command a person approves and answers (docs/reference/exec.md). */
export interface ElevatedCommand {
  id: string;
  /** The task whose agent asked; null: a person ran it from the machine's page. */
  taskId: number | null;
  /** In a machine's list: of a run its owner does not see, so its task, reason, question and output are left out. */
  private?: boolean;
  /** In a machine's list on a shared server: whose it is. */
  by?: { userId: number; displayName: string };
  /** Where it runs, which may be another machine than its task's. */
  machineId: number;
  /** That machine's name. Older servers omit it. */
  machineLabel?: string;
  /** As shown for review: each argument quoted, `sudo …` for root. */
  command: string;
  root: boolean;
  /** The account Stage runs as there, whose password sudo takes. */
  user: string;
  dir: string;
  reason: string;
  /** pending waits for the approval; asking and screen for a reply. */
  state: "pending" | "running" | "asking" | "screen" | "succeeded" | "failed" | "denied" | "expired" | "stopped" | "lost";
  /** The last password was wrong; nothing ran. */
  rejected: boolean;
  /** Its machine is not connected, so the state is the last known. */
  offline: boolean;
  /** Stage stopped it at the time limit. */
  overtime: boolean;
  prompt: ElevatedPrompt | null;
  output: string;
  exitCode: number | null;
  createdAt: string;
  expiresAt: string;
  startedAt: string | null;
  endedAt: string | null;
}
export interface ElevatedPrompt {
  /** The command's own last line. */
  text: string;
  /** The reply is a secret: echo is off, or the line asks for one. */
  hidden: boolean;
  /** The line offers yes or no. */
  confirm: boolean;
}
export interface ElevatedCommands {
  /** Newest first. */
  commands: ElevatedCommand[];
  /** This page's connection keeps a password private, so it may answer. */
  answerable: boolean;
}
export interface MachineCommands extends ElevatedCommands {
  support: { available: boolean; root: boolean; reason?: string; user: string; home: string };
}
/** A package a person can install on a machine, as it stands there now (docs/api/machines.md, docs/adr/0051-machine-packages.md). */
export interface MachinePackage {
  id: string;
  name: string;
  maker: string;
  /** The harness it brings; "": none. */
  kind: Harness;
  /** One line to read before installing. */
  note: string;
  /** It names the next step: missing install, stopped start, signed_out sign in, ready none. unknown: found, but the check failed. */
  state: "missing" | "stopped" | "signed_out" | "ready" | "unknown";
  /** Why the state is unknown. */
  problem: string;
  path: string;
  version: string;
  /** Null: it has no such step. start and signIn have an empty command while it is missing. */
  steps: { install: PackageStep; update: PackageStep | null; start: PackageStep | null; signIn: PackageSignIn | null };
}
/** A shell line that the machine gave. Show it as text only. */
export interface PackageStep {
  command: string;
}
export interface PackageSignIn extends PackageStep {
  /** device: enter the code it prints on `host`; paste: bring a code back from there. */
  how: "device" | "paste";
  host: string;
  /** A regular expression for the printed code; "" for paste. */
  code: string;
}
/** A person's instructions for all their agents (docs/api/instructions.md, docs/adr/0052-shared-instructions.md). */
export interface SharedInstructions {
  text: string;
  /** 0: never saved. */
  revision: number;
  updatedAt: string | null;
  /** Theirs that use the text. */
  machines: MachineInstructions[];
}
export interface MachineInstructions {
  machineId: number;
  label: string;
  on: boolean;
  /** Added after the shared text on this machine. */
  extra: string;
  /** pending: connected, has not answered yet. offline: it catches up, and `files` is what it last answered. */
  status: "updated" | "pending" | "failed" | "offline" | "worker_outdated";
  /** Why it failed, when no file says it. */
  reason?: string;
  /** On: one per agent found there. Off: those that stayed. */
  files: InstructionsFile[];
}
export interface InstructionsFile {
  /** The agent that reads it. */
  agent: Harness;
  /** This and the paths below start at `~`. */
  path: string;
  /** own, edited, removed: the person's doing, left alone. empty: there is no text yet. left: off, but the file had changed. */
  status: "current" | "own" | "edited" | "removed" | "empty" | "failed" | "left";
  /** The original, while the shared text is in its place. */
  backup?: string;
  /** Where an own or edited file moves to make way. */
  aside?: string;
  /** The agent reads this file instead. */
  hiddenBy?: string;
  problem?: { summary: string; message: string; command?: string };
}
/** An instructions file as it is on a machine now; `text` is "" when it is too large to share. */
export interface ExistingInstructions {
  agent: Harness;
  path: string;
  text: string;
  tooLarge: boolean;
}
export interface MachineSkill {
  /** The worst of `places`. none: no agents there; removed: by the user; worker_outdated: its worker is too old. */
  status: "current" | "edited" | "failed" | "removed" | "none" | "worker_outdated";
  places: MachineSkillPlace[];
}
/** A folder agents read skills from. */
export interface MachineSkillPlace {
  /** The skill's folder, from `~`. */
  dir: string;
  /** The agents found there that read it; empty: only ones Stage doesn't know. */
  agents: Harness[];
  status: "current" | "edited" | "failed" | "removed";
  /** Why it couldn't be written. `command` fixes it, when one does. */
  problem?: { summary: string; message: string; command?: string };
}
export type MachineSkillAction = "install" | "remove";
/** ok: has room; busy: full but keeping up; overloaded: work is stalling. */
export type LoadLevel = "ok" | "busy" | "overloaded" | "unknown";
export type LoadResource = "cpu" | "memory" | "disk";
export interface MachineLoad {
  level: LoadLevel;
  /** Why the level is unknown. */
  unknownReason?: "offline" | "collecting" | "unsupported";
  /** What is above ok, worst first. */
  reasons?: { resource: LoadResource; level: LoadLevel; message: string; since: string }[];
  sampledAt?: string;
  cpu?: { usedPercent: number; cores: number };
  /** `limited`: a container's limit, not the host's memory. */
  memory?: { totalBytes: number; availableBytes: number; limited?: boolean };
  disk?: { totalBytes: number; freeBytes: number };
  /** Active runs on it; omitted unless the caller owns it (or personal mode). */
  activeRuns?: number;
}
/** Load from `at` until the next bucket (GET /api/machines/{id}/load/history); a percent is null without readings. */
export interface LoadBucket {
  at: string;
  cpuPercent: number | null;
  cpuPeak: number | null;
  memoryPercent: number | null;
  memoryPeak: number | null;
  /** The most tasks that ran there at once, of those the caller sees. */
  runs: number;
}
/** Why the caller can use a machine or connection (docs/api.md "Machine and connection sharing"). */
export type GrantSource = "owner" | "machine_team" | "machine_member" | "connection_team" | "connection_member";
/** A registration's owning team member. */
export interface ResourceOwner { userId: number; displayName: string }
/** A resource's own grants, for its owner only: a whole-team grant and the number of member grants. */
export interface ResourceSharing { team: boolean; members: number }
export interface MachineAccess {
  /** Every current and future connection (owner or machine grant). */
  use: boolean;
  /** Add, configure and list its connections (owner or machine grant). */
  addConnections: boolean;
  /** Grant and revoke access: the owner in person. */
  share: boolean;
  sources: GrantSource[];
  owner?: ResourceOwner;
  shared?: ResourceSharing;
}
export interface ConnectionAccess {
  use: boolean;
  /** Change its settings and setup (owner or machine grant). False: served minimally. */
  configure: boolean;
  sources: GrantSource[];
  owner?: ResourceOwner;
  shared?: ResourceSharing;
}
/** A machine seen only through grants on some of its connections (GET /api/machines, Teams v1). */
export type MinimalMachine = Pick<Machine, "id" | "color" | "icon" | "formFactor" | "label" | "kind" | "online" | "status" | "connections" | "load"> & { access: MachineAccess };
/** A connection the caller may use but not configure (GET /api/connections, Teams v1). */
export type MinimalConnection = Pick<HarnessConnection, "id" | "machineId" | "harness" | "label" | "active" | "configured" | "retiredAt"> & { access: ConnectionAccess };
export type GrantResourceKind = "machine" | "connection";
/** Who a grant names: the whole team, or one member. */
export type GrantSubject = { kind: "team" } | { kind: "member"; userId: number; displayName?: string };
/** One machine or connection grant (`GET /api/{machines|connections}/{id}/grants`, owners only). */
/**
 * Teams v1 (#901): the shareable result of finished work. Every field but `source` and `publishedAt` is optional and
 * omitted when absent; never the session, reply, paths, branch or reporter.
 */
export interface PublishedResult {
  summary?: string;
  links?: ReportLink[];
  prUrl?: string;
  commit?: string;
  source: "report" | "observation" | "snapshot";
  publishedAt: string;
}
/** A pull request's state as recorded; Stage never checks it with the forge. */
export type PullRequestState = "draft" | "open" | "merged" | "closed";
export interface PullRequest {
  url: string;
  /** Omitted when unknown. */
  state?: PullRequestState;
}
export interface ReportLink {
  label: string;
  url: string;
}
/** Where a task's work lives, as its agent or a person recorded it (ADR 0039). */
export interface WorkDetails {
  pullRequests: PullRequest[];
  branch?: string;
  commit?: string;
  /** On a shared server, only for the account that recorded it. */
  worktree?: string;
  links: ReportLink[];
  updatedAt: string;
  /** Null for details read from a result published before work details existed. */
  updatedBy: "agent" | "user" | null;
}
/** PATCH /tasks/:id/work: an omitted field stays, "" clears; `replace` makes each given list the whole list. */
export interface WorkDetailsRequest {
  pullRequests?: PullRequest[];
  branch?: string;
  commit?: string;
  worktree?: string;
  links?: ReportLink[];
  replace?: boolean;
}
/** Teams v1 (#908): what the caller may do with a task's current live session. */
export interface LiveAccess {
  read: boolean;
  interact: boolean;
}
export interface Grant {
  id: number;
  resource: { kind: GrantResourceKind; id: number };
  machineId: number;
  subject: GrantSubject;
  /** legacy: the team-wide grant migrated from before Teams. */
  origin: "explicit" | "legacy";
  grantedBy: number | null;
  createdAt: string;
}
export interface GrantList { resource: { kind: GrantResourceKind; id: number }; grants: Grant[] }
/** A team member the owner can share with: no email, no other memberships. */
export interface GrantRecipient { userId: number; displayName: string }
/** A revocation's effect: only members who actually lost use. */
export interface AccessLoss {
  teamId: number;
  machineId: number;
  users: number[];
  connections: { connectionId: number; users: number[] }[];
  affectedRuns: number;
  disposition: "stop" | "finish" | null;
}
/** What revoking a grant would do now (#900): opaque run handles only, never their work. */
export interface GrantImpact {
  impactRevision: string;
  affectedRuns: number;
  runs: { handle: string; connectionId: number }[];
  accessLoss: AccessLoss;
}
/** The run choice a revocation with affected active runs needs. */
export type RevocationDisposition = "stop" | "finish";
/** A run stop's delivery state (docs/api.md "Machine runs"). */
export type RunStopState = "pending" | "acknowledged" | "unsupported" | "failed" | "stopped";
export interface RunStop {
  state: RunStopState;
  disposition?: string;
  requestedAt: string | null;
  updatedAt: string | null;
  errorCode?: string;
}
/** One active run on a machine, as its owner sees it (GET /api/machines/{id}/runs, Teams v1). */
export interface MachineRun {
  handle: string;
  connectionId: number;
  state: TaskState;
  startedAt: string | null;
  /** null when no stop was requested. */
  stop: RunStop | null;
  /** Only when the owner sees the work. */
  task?: { id: number; title: string };
  initiator?: { userId: number; displayName: string };
}
/** An active session no task owns (GET /api/machines/{id}/sessions). */
export interface OutsideSession {
  connectionId: number;
  id: string;
  title: string;
  /** It waits for the user; else it works. */
  needsInput: boolean;
  /** The project folder it runs in; "" when the harness gives none. */
  directory: string;
  links: { native?: string; web?: string; command?: string };
  createdAt: string;
  updatedAt: string;
}
/** What one connection answered: `reason` when it lists nothing. */
export interface SessionSource {
  connectionId: number;
  available: boolean;
  reason?: string;
  /** It has more than are listed. */
  truncated?: boolean;
}
export interface OutsideSessions {
  sessions: OutsideSession[];
  sources: SessionSource[];
  checkedAt: string;
}
/** A machine's OS. */
export type MachineOS = "macos" | "linux" | "other";
/** GET /api/machines/removed: a removed machine a pairing code can bring back with its id, tasks and connections. */
export interface RemovedMachine {
  id: number;
  label: string;
  /** "" when it never reported one. */
  os: MachineOS | "";
  lastSeenAt: string | null;
  removedAt: string;
}
/** A machine's build. */
export interface MachineBuild {
  identity: string;
  version: string;
  commit: string;
  channel: "stable" | "dev";
  /** worker, or headless or desktop for older workers. "" when unknown. */
  mode: string;
  /** The worker can update itself when asked; `reason` names the fix otherwise. */
  updatable: boolean;
  reason?: string;
}
export type MachineUpdatePolicy = "off" | "notify" | "auto";
/** A remote machine against the main server's build. */
export interface MachineUpdate {
  policy: MachineUpdatePolicy;
  status: "up_to_date" | "behind" | "ahead" | "diverged" | "unsupported" | "unknown";
  /** What it should run: main's commit (dev) or a release version (stable); null when unknown. */
  target: string | null;
  reason?: string;
  /** The worker's latest update run. */
  last: MachineUpdateRun | null;
  /** What keeps a behind worker from its target (absent: nothing known, or an older server). */
  problem?: MachineUpdateProblem;
  /** Stage's next own try, counting the first; absent with a problem: the user has to act. */
  retry?: { at: string; attempt: number; attempts: number };
}
/** Why a worker's update is stuck and how to fix it. */
export interface MachineUpdateProblem {
  /** A few words: "not enough disk space". */
  summary: string;
  message: string;
  /** Leads into command when both are set. */
  fix?: string;
  /** Run on that machine. */
  command?: string;
  /** Only the run's log explains it. */
  log?: boolean;
}
/** One worker update run. */
export interface MachineUpdateRun {
  target: string;
  channel: string;
  state: "running" | "succeeded" | "failed" | "rolled_back";
  check?: boolean;
  startedAt: string;
  finishedAt?: string;
  exit: number;
  message?: string;
  logTail?: string;
}
/** POST /api/machines/pairings: a one-time code (10 minutes) that adds a machine. Shown once. */
export interface MachinePairing {
  /** Names the code in GET/DELETE /api/machines/pairings/{id}. */
  id: number;
  code: string;
  label: string;
  expiresAt: string;
  /** STAGE_PUBLIC_URL/join#<code>. */
  link: string;
  /** `<cli> worker join <link>`, run on the machine to add. */
  command: string;
  /** The Stage CLI name the installed worker has (this server's identity). */
  cli: string;
  /** Installs Stage Worker pinned to this server's build; "" when the build cannot be pinned. */
  install: string;
}
/** GET /api/machines/enrollment-keys: a reusable key that joins unattended workers (never its secret; ADR 0034). */
export interface EnrollmentKey {
  id: number;
  label: string;
  createdBy: number;
  createdAt: string;
  /** null: never expires. */
  expiresAt: string | null;
  /** The machines it may add; null: no limit. Re-joins of a machine it knows are free. */
  maxUses: number | null;
  /** The machines it added. */
  uses: number;
  /** The update policy of the machines it adds; "": the default (auto). */
  updatePolicy: MachineUpdatePolicy | "";
  lastUsedAt: string | null;
  /** Past expiresAt: it no longer joins machines. */
  expired: boolean;
}
/** POST /api/machines/enrollment-keys: the new key, shown once. */
export interface NewEnrollmentKey extends EnrollmentKey {
  key: string;
  /** STAGE_PUBLIC_URL: the address workers join. */
  url: string;
  /** `<cli> worker join <url> --key-file <file>`, run on every boot. */
  command: string;
  cli: string;
  /** Installs Stage Worker pinned to this server's build; "" when the build cannot be pinned. */
  install: string;
}
/** POST /api/machines/enrollment-keys body; omitted fields keep their defaults. */
export interface EnrollmentKeyInput {
  label?: string;
  expiresAt?: string;
  maxUses?: number;
  updatePolicy?: MachineUpdatePolicy;
}
/** GET /api/machines/pairings/{id}: where a pairing code stands (never the code). */
export interface PairingStatus {
  id: number;
  /** waiting: redeemable; joined: machineId is the machine it added; expired: unused past expiresAt. */
  state: "waiting" | "joined" | "expired";
  expiresAt: string;
  machineId: number | null;
}
/** One harness instance; at most one active per harness kind on a machine. */
export interface HarnessConnection {
  id: number;
  /** The machine that runs it (one local machine today). */
  machineId: number;
  harness: Harness;
  /** Meaningful for the active connection only. */
  configured: boolean;
  /** Complete tasks when their harness closes a successful session. */
  autoComplete: boolean;
  /** False once another instance of the harness replaced it: its tasks and bindings stay read-only. */
  active: boolean;
  /** T3 environment label or OpenCode address. */
  label: string;
  retiredAt: string | null;
  /** Forgotten retired connections leave Settings; their tasks keep the label. */
  forgottenAt: string | null;
  tasks: number;
  bindings: number;
  /** The connection's Stage defaults: the model and options new tasks here start with (permission and mode empty); null = none set, so new tasks start at the harness default. */
  newTaskConfig: ExecutionConfig | null;
  /** The caller's effective access (Teams v1 shared servers only). `configure` false: served minimally (no settings or counts). */
  access?: ConnectionAccess;
}
/** The connection a pairing replaced. */
export interface ReplacedConnection { id: number; label: string; tasks: number; bindings: number }
export interface HarnessChoice {id: string; label: string; available: boolean; reason?: string}
/** How a launch option takes its value: one of `values`, true or false, or a string the harness validates. */
export type HarnessOptionKind = "choice" | "boolean" | "text";
/**
 * A launch option a harness declares (harness-wide, or a model's own). An older harness may omit `kind` (boolean when
 * every value is boolean, else choice) and `label` (reads as the id): lib/options.ts fills them in.
 */
export interface HarnessOption {
  id: string;
  kind?: HarnessOptionKind;
  /** The option's name in the harness's own words. */
  label?: string;
  /** A choice's values; a boolean's true and false; none for text. */
  values: (string | boolean)[];
  /** Display labels keyed by a choice's string values. */
  valueLabels?: Record<string, string>;
  default?: string | boolean | null;
  /** The harness has no setting of its own (the adapter decides): an omitted option means `default`, and forms show it selected, never "Harness default". */
  fixed?: boolean;
  /** Notes keyed by a choice's string values, shown while that value applies. */
  valueNotes?: Record<string, string>;
  /** A choice's listed values it can't take now, each with the reason. */
  unavailableValues?: Record<string, string>;
  /** It applies only while another option of the same config has this value (baseRef only with worktree on). */
  dependsOn?: { option: string; value: string | boolean };
}
export interface HarnessModel extends HarnessChoice {
  group: string;
  options: HarnessOption[] | null;
  permissions: HarnessChoice[] | null;
}
/** An operation a harness declares in its capabilities (Go execution.Op). */
export type OperationId =
  | "launch"
  | "stop"
  | "reply"
  | "attention"
  | "images"
  | "respond"
  | "send"
  | "steer"
  | "queue"
  | "queueManage"
  | "queueEdit"
  | "queueReorder"
  | "activity"
  | "sessionRename"
  | "workspaceAdd"
  | "directoryBrowse"
  | "sessionList";
export interface Capabilities {
  permissions?: HarnessChoice[];
  /** Harness-wide options, beside the selected model's own (ids never collide). */
  options?: HarnessOption[];
  /** The mode choice in the harness's own words ("Agent"); absent reads "Interaction mode". */
  modeLabel?: string;
  operations: Partial<Record<OperationId, {available: boolean; reason?: string}>>;
  models: HarnessModel[] | null;
  /** The harness checked for models but has none to offer at this scope. */
  modelListEmptyReason?: string;
  /** Native project now resolved at the selected folder. Requires confirmation. */
  replacementExternalId?: string;
  modes: HarnessChoice[] | null;
  actions?: HarnessAction[];
  /** How `workspaceAdd` adds a workspace, in the harness's words (ADR 0012). */
  workspaceSources?: WorkspaceSource[];
}
/** One harness-declared way to add a workspace: its input fields and, when set, the confirmation it needs. */
export interface WorkspaceSource {
  id: string;
  label: string;
  help?: string;
  input?: SetupField[];
  /** The harness's confirmation text: send `confirmed: true` only after the person agreed. */
  confirm?: string;
  availability: { available: boolean; reason?: string };
}
/** GET /api/connections/:id/directories: one folder's child folders on the harness's host (at most 500; `parent` "" at the root). */
export interface DirectoryListing {
  path: string;
  parent: string;
  entries: { name: string; path: string }[];
  truncated: boolean;
}
/** POST /api/connections/:id/workspaces. Retry an uncertain outcome (504 `outcome_uncertain`) with the same requestId. */
export interface AddWorkspaceRequest {
  sourceId: string;
  input: Record<string, unknown>;
  requestId: string;
  /** Put the workspace in this project group; omitted lets Stage group it. */
  projectId?: number;
  confirmed?: boolean;
}
/** 201 body: the destination the harness now lists, its group, and whether the harness already had it. */
export interface AddedWorkspace {
  workspace: Destination & { path?: string };
  group: { id: number; title: string };
  existing: boolean;
  message?: string;
  facts?: HarnessFact[];
}
export interface ExecutionConfig {
  model: string;
  options: ModelOption[];
  permission: string;
  mode: string;
}

export interface LaunchLinkPreview {
  attempt: number;
  revision: number;
  environment: string;
  observation: {
    session: { connectionId: number; externalSessionId: string };
    title: string;
    state: string;
    project: string;
    branch: string;
    directory: string;
    facts?: HarnessFact[];
  };
}
/** When a pause takes effect: after the agent's current turn, or now (the turn is interrupted). */
export type PauseWhen = "turn" | "now";

/** A task's pause (ADR 0042): requested, and in effect once `pausedAt` is set (its run stopped for it). */
export interface TaskPause {
  when: PauseWhen;
  by: FinishedBy;
  requestedAt: string;
  pausedAt: string | null;
  /** Its tree's pause asked for it; resuming the tree resumes it. */
  withTree: boolean;
}

export interface TaskWorkspace {
  bindingId: number;
  path: string;
  externalId?: string;
  source: "pinned" | "chosen" | "primary";
}

export interface Task {
  /** Public navigation marker only. The owner route decides whether to show a review. */
  reviewId?: string;
  /** Names the elevated command that waits for the viewer, as `reviewId` does. */
  commandId?: string;
  /** Opens it in Stage; absent in lists (docs/api.md "Stage links"). */
  stageLink?: string;
  links?: ExecutionLinks;
  executionConfig?: ExecutionConfig | null;
 launch?: LaunchRecovery;
  session: SessionRef | null;
  originSession: SessionRef | null;
  /** Null for backlog with no harness yet: no workspace, empty execution config, Stage cannot launch it. */
  connectionId: number | null;
  /** Stage picks the machine when it starts (opt-in); `connectionId` is then where it would run now, or ran. */
  autoMachine?: boolean;
  bindingId: number | null;
  workspaceId?: string;
  workspace: TaskWorkspace | null;
  harness: Harness | null;
  /** False once the task's connection was replaced: read-only history, Stage no longer follows it. */
  connectionActive: boolean;
  /** The connection's T3 environment label or OpenCode address. */
  connectionLabel: string;
  /** Teams v1: whether the caller may start it at its destination (omitted elsewhere). */
  startEligibility?: StartEligibility;
  /** Teams v1: a backlog task Stage would launch on its own, under its authorizer (omitted otherwise). */
  automation?: AutomationView;
  visibility?: Visibility;
  ownerId?: number;
  /** Teams v1 (#901): the newest published result, for everyone who sees the task; omitted when none and elsewhere. */
  result?: PublishedResult;
  /** Its recorded work details, on task detail and tree members; omitted when none and in task lists. */
  work?: WorkDetails;
  /** Teams v1 (#908): the caller's rights on the current attempt's live session; omitted on legacy and personal servers. */
  liveAccess?: LiveAccess;
  acceptanceId: number | null;
  acceptanceRevision: number;
  /** The task's one status (see `TaskStatus`). */
  status: TaskStatus;
  /** Its pause, requested or in effect; absent from an older server. */
  pause?: TaskPause | null;
  /** Its tree is paused, so it does not start; absent from an older server. */
  treePaused?: boolean;
  /** Completed tasks only: the session went on after completion (a follow-up turn); null otherwise. */
  sessionActivity: SessionActivity | null;
  /** Counts the task's real state transitions; a guarded answer names the one it answers (first answer wins). */
  stateRevision: number;
  completedAt: string | null;
  /** Provenance of the current acceptance; null while open. */
  completionProvenance: Provenance | null;
  /** Who completed it; null unless completed. */
  completedBy: FinishedBy | null;
  /** When it was closed (ADR 0031); null unless closed. */
  closedAt: string | null;
  closedBy: FinishedBy | null;
  closeReason: string | null;
  /** Closed because its tree was completed or closed; reopening the tree reopens it. */
  closedWithTree: boolean;
  /** Needs that are closed: a closed need never releases its dependents, so the task stays blocked. */
  closedNeeds: number[];
  id: number;
  projectId: number;
  projectTitle: string;
  title: string;
  prompt: string;
  state: TaskState;
  externalSessionId: string | null;
  /** The task's tree; null outside one. */
  treeId: number | null;
  treeTitle: string | null;
  /** Who runs it: its tree's for a member, else its own. */
  runBy: RunBy;
  /** The task's own review policy; null inherits the tree's. */
  review: Review | null;
  /** review, else the tree's, else optional. */
  effectiveReview: Review;
  /** Backlog tree members only; null otherwise. */
  readiness: Readiness | null;
  /** Tasks (same tree) this one needs, by id. */
  needs: number[];
  /** Tasks that need this one, by id. */
  dependents: number[];
  /** All of a manual task's needs completed (the ready notification episode); null otherwise. */
  readyAt: string | null;
  /** Recurring schedule that spawned this task. */
  scheduleId: number | null;
  scheduleTitle: string | null;
  /** The origin session's title; null when unknown. */
  originSessionTitle: string | null;
  /** Images sent with the prompt on every launch, upload order. */
  attachments: Attachment[];
  launchAttempt: number;
  lastError: string | null;
  launchedAt: string | null;
  finishedAt: string | null;
  /** Elapsed run span of the task's session: first run start to newest run completion. */
  runStartedAt: string | null;
  runEndedAt: string | null;
  /** The session's latest assistant reply as one plain line. */
  lastWordPreview: string | null;
  lastWordAt: string | null;
  createdAt: string;
  /** User id of its creator (a schedule's creator for a task the schedule spawned). */
  createdBy: number;
  /** Machine whose agent gateway forwarded the create; null when not through a gateway or spawned by a schedule. */
  sourceMachineId: number | null;
  updatedAt: string;
  /** When the task entered its current state (latest event into it); null without one. */
  stateSince: string | null;
  /** When the task was archived; null when not archived. Activity on it unarchives it. */
  archivedAt: string | null;
  /**
   * When a person discarded its last run and moved it back to backlog (ADR 0029); null otherwise. While set it is held:
   * Stage launches none of it on its own and it never reads ready, until Start (or a claim) runs it again.
   */
  runDiscardedAt: string | null;
  /** Its tree's status; null outside a tree. */
  treeStatus: TreeStatus | null;
  /** Server eligibility: deletable only when no recorded work, launch or session exists. */
  deletable: boolean;
  /** Its latest agent run (ADR 0016); null when never claimed or released. */
  agentRun: AgentRun | null;
  /** Why Stage could not start it on its own; null when not blocked. Start is never refused for it. */
  launchBlock: TaskLaunchBlock | null;
}

/** An automatic start (a released tree member or a scheduled run) that failed before anything was sent. */
export interface TaskLaunchBlock {
  /** Machine-readable cause; `restricted` when the viewer may not see the reason (shared servers). */
  code: string;
  reason: string;
  since: string;
  /** Stage's next try; null when held until a person starts it. */
  retryAt: string | null;
}

/** Who claimed agent-run work: an agent, or the user ("you"). */
export type AgentRunActor = "agent" | "user";

/**
 * A claimed task's run (ADR 0016): an agent (or the user) works it anywhere and reports back; Stage launches and
 * watches no session for it while `active`.
 */
export interface AgentRun {
  active: boolean;
  actor: AgentRunActor;
  claimedAt: string;
  /** The last report or note; the claim's freshness. */
  reportedAt: string;
  endedAt: string | null;
  endReason: "reported" | "released" | null;
  /** The claimant's session, when it called from one. */
  session: SessionRef | null;
  sessionTitle: string | null;
  /** Claimed while its tree was run by agent. */
  viaTree: boolean;
  /** Claimed from a Stage-launched session, which Stage no longer follows for this attempt. */
  tookOver: boolean;
  /** Held for its session: another session's claim is refused until it reports or releases (ADR 0025). */
  exclusive: boolean;
  /** When an open claim with no further note or report reads stale (null once ended). Stage never releases it. */
  staleAt: string | null;
  /** `staleAt` had passed when the task was read. */
  stale: boolean;
  /** The latest task note since the claim, from anyone, as one plain line: the row's preview. */
  lastNote: AgentNotePreview | null;
  /** Who the claimant says it is (free-form, unverified); null when it gave none. */
  reporter: Reporter | null;
  /** The other sessions working the claim (attached, or a later claim or report), oldest first; never the claimant. */
  sessions: ClaimSession[];
}

/** `AgentRun.lastNote`: a note's one-line preview (at most 240 characters) and when it was written. */
export interface AgentNotePreview {
  preview: string;
  at: string;
}

/** GET /tasks/:id?brief=1: the task with its pickup brief (prompt, accepted needs, how to claim it). */
export interface TaskWithBrief extends TaskDetail {
  brief: string;
}

/** GET /trees/:id?brief=1: the tree with its brief (ordering rules, each member). */
export interface TreeWithBrief extends TreeDetail {
  brief: string;
}

/**
 * A free-form account of who works or reports agent-run work (ADR 0016 "Reporters, sessions and evidence"), for a
 * harness Stage has no connection for. Stage verifies none of it; `url` is linked only when http(s).
 */
export interface Reporter {
  label?: string;
  harness?: string;
  url?: string;
}

/** A session listed on an open claim besides its claimant. */
export interface ClaimSession {
  session: SessionRef | null;
  sessionTitle: string | null;
  reporter: Reporter | null;
  actor: AgentRunActor;
  attachedAt: string;
}

/** A labelled link a report named (a CI run, a deploy, a doc). */
export interface ReportLink {
  label: string;
  url: string;
}

/** POST /tasks/:id/claim. */
export interface ClaimTaskResponse {
  task: Task;
  /** What to work from: the prompt, accepted needs and how to report. */
  brief: string;
  /** False when the task was already claimed. */
  created: boolean;
}

/** POST /tasks/:id/discard-run (ADR 0029): back to backlog, held until started again. */
export interface DiscardRunRequest {
  /** The attempt the person saw (the task's launchAttempt); another attempt is 409. A repeat replays. */
  attempt: number;
  /** Stop an active session first; a failed stop changes nothing. */
  stop: boolean;
  /** Replaces the prompt for the next run. */
  prompt?: string;
}

export interface DiscardRunResponse {
  task: Task;
  replayed: boolean;
}

/** POST /tasks/:id/report: an agent-run task's outcome (or work finished elsewhere, which takes its session over). */
export interface ReportTaskRequest {
  state: "done" | "failed" | "needs_input";
  /** Required for done. */
  summary?: string;
  /** Required for failed. */
  reason?: string;
  /** Required for needs_input: what the claimant asks the user. */
  question?: string;
  /** needs_input only: answers to pick from (a free answer is always allowed). */
  options?: string[];
  branch?: string;
  worktree?: string;
  prUrl?: string;
  /** Done: the commit the work is in. */
  commit?: string;
  /** Done: up to 20 labelled links. */
  links?: ReportLink[];
  /** Who reports; listed on the claim when not yet. */
  reporter?: Reporter;
  /** Done only, default true: also complete the task with the report as its accepted result. */
  complete?: boolean;
  /** Replays an identical report; the same id with other content is a 409. */
  requestId: string;
}

export interface ReportTaskResponse {
  task: Task;
  acceptanceId: number | null;
  replayed: boolean;
  /** The question a needs_input report asked; null otherwise. */
  question: AgentQuestion | null;
  /** A done report left the task for a person to complete (its review is required). */
  reviewRequired: boolean;
  /** The caller's session belongs to an earlier or discarded attempt: the report only left a note (ADR 0029). */
  superseded: boolean;
  message?: string;
}

export interface WorkAttribution {
  actor?: {
    kind: "human" | "personal" | "agent" | "machine" | "system" | "cron" | "unknown" | "historical";
    userId?: number;
    initiatorUserId?: number;
    credentialAccountId?: number;
    displayName?: string;
  };
  sourceMachineId?: number | null;
  cause?: {
    kind: string;
    taskId?: number;
    acceptanceId?: number;
    scheduleId?: number;
    attempt?: number;
    session?: SessionRef;
    requestId?: string;
  };
}

export interface TaskEvent extends WorkAttribution {
  id: number;
  taskId: number;
  fromState: TaskState | null;
  toState: TaskState;
  detail: string;
  at: string;
}

/** What a session consumed over its life, as its harness records it (cumulative, best effort). */
export interface Usage {
  /** Prompts the session answered or is answering. */
  turns: number;
  /** Uncached input; cache reads and writes are separate. */
  inputTokens: number;
  cacheReadTokens: number;
  cacheWriteTokens: number;
  /** Includes reasoning. */
  outputTokens: number;
  /** The reasoning part of outputTokens; absent when none or not split out. */
  reasoningTokens?: number;
  /** The model's context in use after its last response, of contextWindow; each absent when unknown. */
  contextTokens?: number;
  contextWindow?: number;
  /** Time spent on finished turns; 0 when unknown. */
  workingMs: number;
  /** A cost the harness itself reports; null when it reports none (Claude Code never does). */
  costUsd: number | null;
}

interface TaskSessionState {
  /** Last observed harness title, omitted when unknown or private. */
  title?: string;
  attempt: number;
  current: boolean;
  state: string;
  stateReason: string;
  observedAt: string | null;
  links?: ExecutionLinks;
  /** When the harness says the session started and last changed; omitted when unknown or private. */
  createdAt?: string;
  activeAt?: string;
  /** Teams v1 (#908): whether the caller may read this attempt's live session; omitted elsewhere. */
  readable?: boolean;
}

export interface TaskSessionSummary extends TaskSessionState {
  /** Private attempts expose progress without a session reference. */
  session?: SessionRef;
  recordedAt: string;
}

interface TaskReply {
  itemId: string;
  runId: string;
  text: string;
  truncated: boolean;
  updatedAt: string;
}

/** Where a session's harness says it works, and the settings it reports as configuration IDs. */
export interface ReportedSession {
  branch?: string;
  directory?: string;
  model?: string;
  permission?: string;
  mode?: string;
}

export interface TaskSessionSnapshot extends TaskSessionState {
  session: SessionRef;
  reply: TaskReply | null;
  usage: Usage | null;
  facts: HarnessFact[];
  reported?: ReportedSession;
}

/**
 * When a harness last pushed a change to session data Stage reads on demand. `live`: its event stream has no
 * current error, so readers may rely on `changedAt` and poll slowly.
 */
export interface SessionPush {
  changedAt: string;
  live: boolean;
}

export interface TaskDetail extends Task {
  finalReply?: TaskReply;
  sessions: TaskSessionSummary[];
  /** The current session's usage, when its harness reports one. */
  usage?: Usage;
  /** The current session's pushed data changes (native queue, usage); absent when its harness pushes none. */
  sessionPush?: SessionPush;
  facts?: HarnessFact[];
  /**
   * The current session's own availability of the message operations, which narrows the connection's (it can't take
   * one now, e.g. it continues in another app); absent when its harness reports none.
   */
  sessionOperations?: Partial<Record<Delivery, { available: boolean; reason?: string }>>;
  /** What the current session's harness reports about where and how it works; absent when it reports nothing. */
  reported?: ReportedSession;
  acceptances: Acceptance[];
  events: TaskEvent[];
  /** The task's tree; null outside one. */
  tree: TreeDetail | null;
  /** Tasks the task's origin session created; null without an origin session. */
  /** Handoff records of the current launch attempt, one per need; empty when none. */
  currentHandoffs: Handoff[];
  /** The open or last agent claim's questions and messages; non-null whenever `agentRun` is. */
  agentInbox: AgentInbox | null;
}

/** An agent-run task's exchange with people since its claim opened, both lists oldest first. */
export interface AgentInbox {
  questions: AgentQuestion[];
  /** Notes a person left the agent since the claim. */
  messages: AgentMessage[];
  /** The agent's own notes since the claim: progress, findings and its reported outcome (question notes excluded). */
  notes: AgentMessage[];
}

/** A question the claimant asked (the task waits in needs_input until it is answered or withdrawn). */
export interface AgentQuestion {
  id: number;
  /** Its id in GET /tasks/:id/requests ("q<id>"). */
  requestId: string;
  question: string;
  options: string[];
  askedAt: string;
  askedBy: AgentRunActor;
  answer: string | null;
  answeredAt: string | null;
  answeredBy: AgentRunActor | null;
  /** Withdrawn unanswered: the claimant reported or released. */
  closedAt: string | null;
  closeReason: "reported" | "released" | null;
}

/** A note a person left the claimant (answers excluded). */
export interface AgentMessage {
  /** Its journal entry id. */
  id: number;
  text: string;
  /** The note's category (finding, decision, blocker, outcome), omitted when it has none. */
  category?: NoteCategory;
  createdAt: string;
}

export interface AcceptedEvidence {
  session: SessionRef | null;
  taskId: number;
  title: string;
  treeId: number | null;
  treeTitle: string | null;
  projectId: number;
  externalSessionId: string | null;
  sessionLink: string | null;
  branch: string | null;
  worktreePath: string | null;
  executionState: TaskState;
  runId: string | null;
  replyRunId: string | null;
  replyItemId: string | null;
  reply: string | null;
  replyTruncated: boolean;
  replyAt: string | null;
  observedAt: string | null;
  journalThroughId: number;
  /** The pull request a report named. */
  prUrl?: string;
  /** "agent" or "you" when the reply is a report's summary rather than an observed final reply. */
  reportedBy?: string;
  /** What a report named: its commit, labelled links and reporter (unverified). */
  commit?: string;
  links?: ReportLink[];
  reporter?: Reporter;
}
/** `user`, `historical_settlement`, or a harness closure’s provenance (`HarnessDescriptor.closures`). */
export type Provenance = string;

export interface Acceptance extends WorkAttribution {
  id: number;
  taskId: number;
  acceptedAt: string;
  capturedAt: string;
  provenance: Provenance;
  evidence: AcceptedEvidence;
  note: string;
  /** Teams v1 (#901): the shared result this acceptance pinned. */
  result?: PublishedResult;
}
export interface CompletionPreview {
  revision: number;
  evidenceVersion: string;
  evidence: AcceptedEvidence;
  blockedReason: string;
  dependents: { taskId: number; title: string; claimed: boolean; runBy: RunBy }[];
}
export interface AcceptanceRequest {
  requestId: string;
  /** The acceptance revision reviewed. Complete requires it; a reopen without it acts on the current revision. */
  revision?: number;
  evidenceVersion?: string;
  note?: string;
}
export interface AcceptanceResult {
  revision: number;
  acceptanceId: number | null;
}

/** What a launch attempt appended (or why it appended nothing) from one need. */
export interface Handoff {
  attempt: number;
  status: "sent" | "skipped";
  sourceTaskId: number | null;
  session?: SessionRef;
  sourceTitle: string;
  /** The appended block; "" when skipped. */
  text: string;
  /** Skip reason; null when sent. */
  reason: string | null;
  at: string;
}

// ---- Trees ----

/** A DAG of tasks: each member's needs are members that must be completed before it starts. */
/** open; completed or closed (ADR 0031): finished, it refuses changes to it and its members until reopened. */
export type TreeStatus = "open" | "completed" | "closed";

export interface Tree {
  id: number;
  title: string;
  /** Who runs its members; they follow it. */
  runBy: RunBy;
  review: Review;
  status: TreeStatus;
  /** When it was completed or closed; null while open. */
  finishedAt: string | null;
  finishedBy: FinishedBy | null;
  finishReason: string | null;
  /** When it was archived (a hide flag, separate from status); null when not archived. */
  archivedAt: string | null;
  /** Nothing new of it starts while set (ADR 0042); absent from an older server. */
  pausedAt?: string | null;
  pausedBy?: FinishedBy | null;
  createdAt: string;
  /** User id of its creator. */
  createdBy: number;
  /** Machine whose agent gateway forwarded the create; null when not through a gateway. */
  sourceMachineId: number | null;
  updatedAt: string;
  /** Server eligibility: deletion must not discard recorded work, including departed members. */
  deletable: boolean;
  visibility?: Visibility;
  ownerId?: number;
}

/** taskId needs needId. */
export interface TreeEdge {
  taskId: number;
  needId: number;
}

/** Tree roll-up times. */
export interface TreeTimes {
  /** First member launch; null before any. */
  startedAt: string | null;
  /** Latest of the tree's creation, a member's updatedAt and its session's updatedAt. */
  lastActivityAt: string;
}

export interface TreeDetail extends Tree, TreeTimes {
  /** Opens it in Stage; absent in lists (docs/api.md "Stage links"). */
  stageLink?: string;
  tasks: Task[];
  edges: TreeEdge[];
  /** Task ids per level (longest need path from a root), roots first; each level by id. */
  levels: number[][];
  /** The members' 50 newest task events, newest first. */
  events: TaskEvent[];
}

/** Member counts by status; blocked and ready split backlog. */
export interface TreeCounts {
  total: number;
  backlog: number;
  blocked: number;
  ready: number;
  running: number;
  needsInput: number;
  toReview: number;
  failed: number;
  /** Absent from an older server. */
  paused?: number;
  completed: number;
  closed: number;
}

/** A member project of a tree summary. */
export interface ProjectRef {
  id: number;
  title: string;
}

export interface TreeSummary extends Tree, TreeTimes {
  counts: TreeCounts;
  levels: number;
  /** Member project titles, sorted. */
  projects: string[];
  /** Member projects with their ids, sorted by title then id; absent from an older server. */
  projectRefs?: ProjectRef[];
  /** Member tasks' harness kinds, sorted. */
  harnesses: Harness[];
  /** Member tasks' harness connections, ascending; absent from an older server. */
  connectionIds?: number[];
  /** `connectionIds`, the latest active first; absent from an older server. */
  recentConnectionIds?: number[];
  /** Latest completion or close once every member is completed or closed; null while work remains. */
  completedAt: string | null;
}

/** A tree pause or resume: the members it paused or continued, and the ones that failed. */
export interface TreeMembersResponse {
  tree: TreeDetail;
  tasks: Task[];
  errors: { taskId: number; error: string; code?: string }[];
}

export interface TreeList {
  trees: TreeSummary[];
}

export interface TreeMemberRequest {
  taskId: number;
  /** Members of the tree this task needs; omitted keeps the task's needs. */
  needs?: number[];
}

export interface CreateTreeRequest {
  title: string;
  runBy?: RunBy;
  review?: Review;
  tasks: TreeMemberRequest[];
  /** Teams v1 only (legacy servers reject it): every member must already have it. Omitted: team. */
  visibility?: Visibility;
}

export interface UpdateTreeRequest {
  title?: string;
  runBy?: RunBy;
  review?: Review;
}

/**
 * POST /trees/:id/target: one run-target box for every unstarted member; the others stay while the target accepts
 * them. `model` and `effort` "" are the harness default.
 */
export type TreeTargetRequest = { machineId: number } | { autoMachine: true } | { harness: Harness } | { model: string } | { effort: string };

/** A member the change could not complete: its field to choose, and the partial target it would have had. */
export interface TreeTargetSkip {
  taskId: number;
  field: "machine" | "harness" | "workspace" | "model" | "effort" | "state";
  reason: string;
  draft: { machineId: number | null; harness: Harness | null; connectionId: number | null; workspaceId: string | null; model: string; effort: string };
}

export interface TreeTargetResponse {
  updated: number[];
  unchanged: number[];
  skipped: TreeTargetSkip[];
}

/** POST /trees/:id/complete|close and /tasks/:id/close: the reason is optional for a person. */
export interface FinishRequest {
  requestId: string;
  reason?: string;
}

/** POST /tasks/:id/close: `held` when review required held an agent's close for a person. */
export interface CloseTaskResponse {
  task: Task;
  held: boolean;
}

/**
 * Trees page and API view: active (open, with unfinished work), completed, closed, archived, finished (completed or
 * closed, archived or not), all. active, completed and closed leave out archived trees.
 */
export type TreeView = "active" | "completed" | "closed" | "archived" | "finished" | "all";

export interface TreeListQuery {
  status?: TreeView;
  /** With active: also open trees completed at or after this. */
  completedFrom?: string;
  /** The latest member completion is before this. */
  completedBefore?: string;
  /** Paged lists only: newest created (default) or newest completed first. */
  sort?: ListSort;
  project?: number;
}

/** A paged list's order, newest first: by creation, or by completion. */
export type ListSort = "created" | "completed";

/** One page of trees (`GET /api/trees?limit=`); `total` counts every match. */
export interface TreePage {
  trees: TreeSummary[];
  nextCursor: string | null;
  total: number;
}

/** Started members are claimed (`launching`): the server sends them to their harness after it answers. */
export interface StartTreeResponse {
  started: Task[];
  errors: { taskId: number; error: string; code?: string }[];
}

/** A pending approval, question or input request a task's session waits on (docs/api.md "Session interaction"). */
export interface SessionRequest {
  id: string;
  kind: "approval" | "question" | "input";
  title: string;
  detail?: string;
  /** Preformatted: the command, path, URL or input the request acts on. */
  preview?: string;
  options?: HarnessChoice[];
  /** The option whose answer may carry `text` (a reason sent with a denial). */
  textOption?: string;
  /** A question request's questions, answered together. */
  questions?: RequestQuestion[];
  createdAt: string;
}

export interface RequestQuestion {
  id: string;
  header?: string;
  prompt: string;
  /** Answered by label. */
  options?: RequestQuestionOption[];
  /** Several options may be picked. */
  multi?: boolean;
  /** Free text is accepted in place of an option. */
  custom?: boolean;
}

export interface RequestQuestionOption {
  label: string;
  description?: string;
  /** Preformatted text the option shows (monospaced). */
  preview?: string;
}

/** Answers a SessionRequest: an option id, text, or both; a question request answers each question id (labels, or one free text). */
export interface RequestResponse {
  option?: string;
  text?: string;
  answers?: Record<string, string[]>;
}

export type Delivery = "send" | "steer" | "queue";

/** A preview from the current session's native queue. */
export interface QueuedMessage {
  id: string;
  text: string;
  delivery: "queue" | "steer";
  createdAt: string;
  source: "stage" | "harness" | "";
  /** The text is a prefix of the queued message (cut by the harness or Stage). */
  truncated?: boolean;
}

/** A message into a task's session (POST /tasks/:id/messages); nonblank, at most 32 KiB. */
export interface SendMessageRequest {
  text: string;
  delivery?: Delivery;
  /** Guards a reply: the task's `stateRevision` while it needs input (409 `already_answered` when it moved on or was answered first). */
  expectedStateRevision?: number;
}

export interface ActivityItem {
  id: string;
  at: string;
  kind: "message_user" | "message_agent" | "reasoning" | "tool" | "command" | "file_change" | "plan" | "event";
  title: string;
  text: string;
  status: "running" | "done" | "failed" | "";
  preview: string;
}

export interface PlanStep {
  text: string;
  status: "pending" | "in_progress" | "done";
}

export interface FileChange {
  path: string;
  additions: number;
  deletions: number;
  countsUnknown?: boolean;
  status: "added" | "modified" | "deleted" | "";
}

export interface Activity {
  items: ActivityItem[];
  plan: PlanStep[];
  files: FileChange[];
  model: string;
  truncated: boolean;
  details?: unknown;
  at: string;
}

export interface TaskList {
  tasks: Task[];
}

export interface CreateTaskRequest {
  /** Null or omitted saves backlog with no harness yet. */
  connectionId?: number | null;
  /** Null saves an explicitly unresolved backlog item. */
  workspaceId?: string | null;
  executionConfig?: ExecutionConfig;
  projectId?: number;
  title: string;
  /** Blank allowed: Stage sends the title when it launches the task. */
  prompt: string;
  initialNote?: string;
  /** Join this tree (default: the needs' tree, else a new tree when there are needs). */
  treeId?: number;
  /** Tasks this one needs (not with start). */
  needs?: number[];
  /** A standalone task's own; a task joining a tree (treeId, needs) follows the tree. Omitted: stage. */
  runBy?: RunBy;
  /** Omitted inherits the tree's (optional outside a tree). */
  review?: Review;
  /** Staged uploads to attach (max 8). */
  attachmentIds?: number[];
  start?: boolean;
  /** Stage picks the machine when it starts; needs a connection and workspace. */
  autoMachine?: boolean;
  /** Teams v1 only (legacy servers reject it). Omitted: the tree's or needs' scope, else team. */
  visibility?: Visibility;
}

/** A duplicate copies its source's visibility: none is sent. */
export type DuplicateTaskRequest = Pick<CreateTaskRequest, "projectId" | "title" | "prompt" | "executionConfig" | "attachmentIds" | "autoMachine"> & {
  connectionId: number | null;
  workspaceId: string | null;
};

export interface UpdateTaskRequest {
  /** Confirm a same-folder replacement without moving the task to another project. */
  repairFromWorkspaceId?: string;
  /** Null (backlog only) clears connection, workspace and execution config. */
  connectionId?: number | null;
  workspaceId?: string | null;
  executionConfig?: ExecutionConfig;
  projectId?: number;
  title?: string;
  prompt?: string;
  /** Backlog only. A new `connectionId` without it pins the task to that machine. */
  autoMachine?: boolean;
  /** Backlog, standalone only (a member follows its tree). */
  runBy?: RunBy;
  /** Any state: null inherits the tree's. */
  review?: Review | null;
  /** Backlog only: the exact image set (task's own ids + staged uploads). */
  attachmentIds?: number[];
}

// ---- Append-only journals ----

export type JournalOwner = { taskId: number; treeId?: never } | { treeId: number; taskId?: never };
export type JournalKind = "notes" | "events" | "all";
export type NoteCategory = "" | "finding" | "decision" | "blocker" | "outcome";

export interface JournalEntry extends WorkAttribution {
  sourceSession: SessionRef | null;
  id: number;
  kind: "note" | "event";
  taskId: number | null;
  treeId: number | null;
  sourceTaskId: number | null;
  attempt: number | null;
  category: string;
  text: string;
  eventType: string;
  fromTreeId: number | null;
  toTreeId: number | null;
  createdAt: string;
  /** Legacy creator id. Actor attribution is in actor. */
  createdBy: number;
  /** Source machine recorded for the write, when known. */
  sourceMachineId: number | null;
  truncated: boolean;
}

export interface JournalQuery {
  kind?: JournalKind;
  category?: NoteCategory;
  q?: string;
  /** Tree reads only. */
  taskId?: number;
  cursor?: string;
  limit?: number;
}

export interface JournalPage {
  entries: JournalEntry[];
  nextCursor: string | null;
}

export interface AppendNoteInput {
  text: string;
  category: NoteCategory;
  requestId: string;
  sourceTaskId?: number | null;
  sourceSession?: SessionRef | null;
}

// ---- Schedules ----

/** started: spawned and launched by Stage; ready: spawned for an agent to pick up (run by agent); manual: Run now. */
export const SCHEDULE_RUN_OUTCOMES = ["started", "ready", "skipped", "missed", "manual"] as const;
export type ScheduleRunOutcome = (typeof SCHEDULE_RUN_OUTCOMES)[number];

/** Recurring task template: each cron fire spawns a task with this config. */
export interface Schedule {
  /** Opens it in Stage; absent in lists (docs/api.md "Stage links"). */
  stageLink?: string;
  executionConfig?: ExecutionConfig | null;
  /** Null implies no workspace; such a schedule stays paused unless run by agent. */
  connectionId: number | null;
  bindingId: number | null;
  workspaceId?: string;
  originSession: SessionRef | null;
  /** stage: each run launches its task; agent: each run spawns a task for an agent to pick up. */
  runBy: RunBy;
  id: number;
  projectId: number;
  projectTitle: string;
  title: string;
  prompt: string;
  notes: string;
  attachments: Attachment[];
  /** Standard 5-field cron, evaluated in tz. */
  cron: string;
  tz: string;
  paused: boolean;
  /** Next fire (UTC); null while paused. */
  nextRunAt: string | null;
  lastRunAt: string | null;
  lastTaskId: number | null;
  lastTaskState: TaskState | null;
  createdAt: string;
  /** User id of its creator; the tasks it spawns inherit it. */
  createdBy: number;
  /** Machine whose agent gateway forwarded the create; null when not through a gateway. Spawned tasks do not inherit it. */
  sourceMachineId: number | null;
  updatedAt: string;
  /** Teams v1, run by Stage: who authorizes its runs and whether they are paused (omitted elsewhere). */
  automation?: AutomationView;
  visibility?: Visibility;
  ownerId?: number;
}

export interface ScheduleRun extends WorkAttribution {
  id: number;
  scheduleId: number;
  fireAt: string;
  outcome: ScheduleRunOutcome;
  taskId: number | null;
  detail: string;
  at: string;
  /** The spawned task on detail reads. */
  task: Task | null;
}

export interface ScheduleDetail extends Schedule {
  /** Newest first, at most 50. */
  runs: ScheduleRun[];
}

export interface ScheduleList {
  schedules: Schedule[];
}

export interface ScheduleListQuery {
  project?: number;
  /** Go duration, e.g. "24h". */
  dueWithin?: string;
}

export interface CreateScheduleRequest {
  /** Null saves without a destination (paused only, unless run by agent). */
  connectionId?: number | null;
  workspaceId?: string;
  executionConfig?: ExecutionConfig;
  projectId?: number;
  title: string;
  prompt: string;
  notes?: string;
  attachmentIds?: number[];
  cron: string;
  tz: string;
  paused?: boolean;
  /** Default stage. */
  runBy?: RunBy;
  /** Teams v1 only (legacy servers reject it); set at creation only. Omitted: team. */
  visibility?: Visibility;
}

/** Visibility is set at creation only. */
export type UpdateScheduleRequest = Partial<Omit<CreateScheduleRequest, "workspaceId" | "visibility">> & { workspaceId?: string | null };

export interface SchedulePreviewRequest {
  cron: string;
  tz: string;
}

export interface SchedulePreview {
  /** Next three fires, UTC. */
  next: string[];
}

export interface TaskListQuery {
  project?: number;
  state?: TaskState[];
  q?: string;
  from?: string;
  to?: string;
  /** completedAt >= this (ISO date or datetime). */
  completedFrom?: string;
  /** Omitted: work left, not archived; true: completed or closed, archived or not; all: everything. */
  finished?: "true" | "all";
  /** Completed or closed tasks only, or neither only. */
  completed?: boolean;
  /** completedAt < this. */
  completedBefore?: string;
  /** none: tasks outside a tree. */
  tree?: "none";
  /** Paged lists only: newest created (default) or newest completed first (needs `finished: "true"`). */
  sort?: ListSort;
}

/** One page of tasks (`GET /api/tasks?limit=`); `total` counts every match. */
export interface TaskPage {
  tasks: Task[];
  nextCursor: string | null;
  total: number;
}

// ---- Snippets ----

/** Reusable prompt text; `projectId` null = global (shown in every project). */
export interface Snippet {
  id: number;
  name: string;
  body: string;
  projectId: number | null;
  createdAt: string;
  updatedAt: string;
}

export interface SnippetList {
  snippets: Snippet[];
}

export interface CreateSnippetRequest {
  name: string;
  body: string;
  projectId?: number | null;
}

export type UpdateSnippetRequest = Partial<CreateSnippetRequest>;

// ---- Notes ----

export const NOTE_STATUSES = ["open", "archived", "all"] as const;
export type NoteStatus = (typeof NOTE_STATUSES)[number];

/** A checklist line ("- [ ] text") of a note, numbered from 1; `line` is its 1-based line in the text. */
export interface NoteItem {
  n: number;
  line: number;
  text: string;
  done: boolean;
}

/** A note without its text, as lists carry it (ADR 0043). */
export interface NoteSummary extends WorkAttribution {
  /** Opens it in Stage; absent in lists (docs/api.md "Stage links"). */
  stageLink?: string;
  id: number;
  title: string;
  /** Null: no project. */
  projectId: number | null;
  projectTitle: string | null;
  /** Null: no task, or one this viewer may not see. */
  taskId: number | null;
  taskTitle: string | null;
  pinned: boolean;
  archivedAt: string | null;
  items: NoteItem[];
  unticked: number;
  /** Counts changes to the title, text, project and task; a write naming an older one is refused (409 `note_changed`). */
  revision: number;
  createdAt: string;
  updatedAt: string;
  updatedBy: "user" | "agent";
  createdBy: number;
  visibility?: Visibility;
  ownerId?: number;
}

/** A markdown note that people and agents keep. */
export interface Note extends NoteSummary {
  body: string;
}

export interface NoteList {
  notes: NoteSummary[];
}

export interface NoteListQuery {
  status?: NoteStatus;
  project?: number;
  task?: number;
  /** Text in the title or body. */
  q?: string;
  unticked?: boolean;
}

export interface CreateNoteRequest {
  title: string;
  body?: string;
  projectId?: number | null;
  taskId?: number | null;
  pinned?: boolean;
  visibility?: Visibility;
}

export interface UpdateNoteRequest {
  title?: string;
  /** Replaces the whole text; needs `revision`. */
  body?: string;
  projectId?: number | null;
  taskId?: number | null;
  pinned?: boolean;
  archived?: boolean;
  revision?: number;
}

export interface TickNoteRequest {
  items: number[];
  done: boolean;
  revision?: number;
}

/** What a task or session ran with; work without a session has only its project. */
export interface StatsRun {
  projectId: number;
  /** The harness's own model key ("" when none was recorded). */
  model: string;
  machineId: number | null;
  harness: Harness | null;
}

export interface StatsWork extends StatsRun {
  tasks: number;
  sessions: number;
  runSeconds: number;
}

/** One finished tree: what its members ran with, each once. */
export interface StatsTree {
  runs: StatsRun[];
}

export interface StatsPullRequests {
  repo: string;
  state: PullRequestState | null;
  count: number;
}

/** GET /api/stats (docs/api/stats.md): the work that finished and ran in a date range. */
export interface Stats {
  /** The first recorded work, whatever the range; null when there is none. */
  since: string | null;
  pullRequestsSince: string | null;
  work: StatsWork[];
  trees: StatsTree[];
  /** How long at least one task ran: tasks at once count once here, and each on their own in `runSeconds`. */
  clockSeconds: number;
  pullRequests: StatsPullRequests[];
}

export interface StatsQuery {
  /** Inclusive. */
  from?: string;
  /** Exclusive. */
  to?: string;
  project?: number;
}

export interface StatsPullRequest {
  url: string;
  repo: string;
  state: PullRequestState | null;
  /** When its task was completed, else when it was recorded. */
  at: string;
  taskId: number;
  taskTitle: string;
  branch: string | null;
}

export interface StatsPullRequestPage {
  pullRequests: StatsPullRequest[];
  total: number;
}

export interface StatsPullRequestQuery extends StatsQuery {
  repo?: string;
  /** "none": no state recorded. */
  state?: PullRequestState | "none";
  limit?: number;
}

// ---- Preferences ----

/**
 * defaultConnectionId: the preferred connection in the new task form (null = no preference). Each connection
 * pins its own new-task model (HarnessConnection.newTaskConfig).
 * notifyEvents: events that notify on every device. Shared mode keeps muted events in history as read.
 */
export interface Preferences {
  defaultConnectionId: number | null;
  notifyEvents: NotificationEvent[];
  sharedNotifications?: boolean;
}

// ---- App icon (GET/PUT /api/appearance/icon) ----

/** How the server's app icon is drawn: the stock icon, a colored tile, an initials badge on ink, or both. */
export type AppIconStyle = "default" | "tile" | "badge" | "tile_badge";

/** One tile color. `fg` draws the bars and badge text on the tile; `step` the top step at `stepOpacity`. */
export interface AppIconSwatch {
  id: string;
  name: string;
  tile: string;
  fg: string;
  step: string;
  stepOpacity: number;
}

/** The stored choice; `initials` "" derives them from the machine label. */
export interface AppIconSettings {
  style: AppIconStyle;
  color: string;
  initials: string;
}

export interface AppIcon extends AppIconSettings {
  autoInitials: string;
  /** What the icon draws now (the default resolved; never `default`). */
  drawn: { style: AppIconStyle; color: string; initials: string };
  /** What the default style draws on this server. */
  defaultDrawn: { style: AppIconStyle; color: string; initials: string };
  /** The tile a development server always draws, whatever is stored; null (absent on older servers) on a stable one. */
  devSwatch?: AppIconSwatch | null;
  /** A style other than the default. */
  customized: boolean;
  /** The local machine's label: blank initials derive from it, and it is the suggested app name suffix. */
  label: string;
  /** The optional app name suffix; "" when unset (PUT /api/appearance/name). */
  nameSuffix: string;
  /** The app name: "Stage" ("Stage Dev" on a development server), then " · <suffix>" when set. */
  name: string;
  version: string;
  /** Anyone on a personal server; an admin on a shared one. */
  canEdit: boolean;
  styles: AppIconStyle[];
  palette: AppIconSwatch[];
}

// ---- Notifications (Web Push) ----

export interface PushConfig {
  /** VAPID public key, base64url (the browser's applicationServerKey). */
  publicKey: string;
}

/** `PushSubscription.toJSON()` subset. */
export interface PushSubscriptionBody {
  endpoint: string;
  keys: { p256dh: string; auth: string };
}

export interface PushEndpointBody {
  endpoint: string;
}

export interface Badge {
  /** Tasks in needs_input + external sessions needing input. */
  needsInput: number;
  /** The signed-in user's unread notification count, in shared mode. */
  unread?: number;
}

// ---- Notifications inbox ----

/**
 * What a notification reports, by subject. Tasks: needs_input, failed, ready, completed (accepted by inference or
 * an agent, never your own completion). Trees: tree_completed. Schedules: schedule_started, schedule_skipped
 * (skipped or missed). Untracked sessions: needs_input, failed, done ("Session finished"); older task rows also
 * carry done ("Run finished"). Machines: update_blocked (a worker on Auto can't update until the user acts).
 */
export type NotificationEvent =
  | "needs_input"
  | "failed"
  | "ready"
  | "completed"
  | "agent_message"
  | "tree_completed"
  | "schedule_started"
  | "schedule_skipped"
  | "done"
  | "update_blocked";

export interface Notification {
  reviewPending?: boolean;
  links?: ExecutionLinks;
  connectionId: number;
  id: number;
  event: NotificationEvent;
  /** null for external sessions, tree and schedule rows (or once the task is deleted). */
  taskId: number | null;
  /** The tree of a tree_completed row (null otherwise, or once deleted). */
  treeId: number | null;
  /** The schedule of a schedule_started or schedule_skipped row (null otherwise, or once deleted). */
  scheduleId: number | null;
  externalSessionId: string | null;
  /** Snapshot at send time. */
  title: string;
  /** An agent_message's plain text; null otherwise. Absent on an older server. */
  text?: string | null;
  projectTitle: string | null;
  /** Live: the one project the entry is about; null for several, none or a deleted subject. Absent on an older server. */
  projectId?: number | null;
  /** Stored notification destination (historical values are preserved). */
  url: string;
  createdAt: string;
  readAt: string | null;
  /** Live: the task's state, or the external session's. null = unknown, and always for tree and schedule rows. */
  currentState: TaskState | null;
  /** Live: the task has an open agent claim (its requests are the claimant's questions); false for non-task rows. */
  agentRun: boolean;
}

export interface NotificationPage {
  notifications: Notification[];
  unread: number;
  /** `before` for the next (older) page; null when none. */
  nextBefore: number | null;
}

export interface NotificationGroup extends Notification {
  key: string;
  eventCount: number;
  unreadCount: number;
}

export interface WaitingSession {
  links?: ExecutionLinks;
  connectionId: number;
  externalSessionId: string;
  title: string;
  projectTitle: string | null;
  /** Absent on an older server. */
  projectId?: number | null;
  /** The session's working folder when its harness reports one (null for T3). */
  directory: string | null;
}

export interface NotificationGroupPage {
  waitingSessions: WaitingSession[];
  groups: NotificationGroup[];
  unread: number;
  /** Newest event across all groups, independent of priority order. */
  latestId: number;
  nextCursor: string | null;
}

/** Push tags (`task-<id>`, `session-<connectionId>:<externalSessionId>`) of groups with unread notifications. */
export interface UnreadNotificationTags {
  tags: string[];
}

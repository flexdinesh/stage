// Platform contract: everything the shared app needs from its host (the
// browser/PWA and the MyGo desktop shell). Product code reaches these through
// usePlatform()/useApi(); it never touches the underlying browser APIs.
// Hosts implement each part; optional parts are capabilities a host may lack.
// docs/architecture.md describes the boundaries.
import { BOOT_KEY, MORE_KEY } from "../lib/boot.ts";
import { DESKTOP_OPEN_KEY } from "../lib/desktopOpen.ts";
import { SIDEBAR_WIDTH_KEY } from "../lib/sidebarWidth.ts";

/** Paths are Stage API paths relative to the API root, e.g. `/tasks/12`. */
export interface Transport {
  /** One HTTP request. Resolves with the response for any status; rejects only when the request could not be made. */
  request(path: string, init: RequestInit): Promise<Response>;
  /** URL the page can load directly (an `<img src>` or a link), for immutable assets such as attachments. */
  assetUrl(path: string): string;
  /** Opens a server-sent event stream. The host owns reconnection (resuming from the last event id). */
  subscribe(path: string, handlers: StreamHandlers): Subscription;
}

export interface StreamHandlers {
  open?: () => void;
  /** The stream dropped. `closed`: it will not reconnect (the server refused it). */
  error?: (closed: boolean) => void;
  /** Named events and their raw `data`, e.g. `{ item: (data) => ... }`. */
  events: Record<string, (data: string) => void>;
}

export interface Subscription {
  /** Stops the stream; no handler runs afterwards. */
  close(): void;
}

export interface Clipboard {
  writeText(text: string): Promise<void>;
}

/** `command` is a copyable shell command that resumes the session; hosts never open it. */
export interface ExecutionLinks {native: string | null; web: string | null; command: string | null}
export interface Links {
  /**
   * This device is the Stage server's own machine, so an app or local address on that machine opens here too. False
   * unless the host can tell. Open in <harness> needs it (lib/harnesses.ts sessionDestination).
   */
  onServerMachine(): boolean;
  /**
   * The copyable Stage link for an app path (`/tasks/12`, `/sessions/<id>`):
   * the page's own address in a browser, the public URL or a `stage://` deep
   * link on desktop. Agents (`stage show`, MCP `context_read`) parse every form.
   */
  stageLink(path: string): string;
  /** Opens an external web page outside the app. */
  openExternal(url: string): void;
  /** Hands a native app link to the OS. */
  openApp(url: string): void;
}

/**
 * - `insecure`: not a secure context (plain HTTP on a non-localhost origin); push needs HTTPS or localhost
 * - `unsupported`: no service worker / Push API / Notification API (native: no OS notification service)
 * - `ios-install`: iOS/iPadOS browser tab; Web Push needs the Home Screen app
 * - `blocked`: permission denied (only the OS/browser settings can undo it)
 * - `off` / `on`: whether this device receives notifications
 *
 * The native channel never reports `insecure` or `ios-install`.
 */
export type PushState = "insecure" | "unsupported" | "ios-install" | "blocked" | "off" | "on";

/** System notification delivery on this device. */
export interface NotificationDelivery {
  /**
   * How notifications reach this device. Absent means `web-push`.
   * - `web-push`: the server pushes to this browser's subscription
   * - `native`: the desktop host shows OS notifications from the server inbox
   */
  channel?: "web-push" | "native";
  state(): Promise<PushState>;
  /**
   * Call from a user gesture. Web Push: asks permission and registers this
   * device. Native: turns delivery on (also "try again" after `blocked`) and
   * shows a confirmation notification, which may trigger the OS permission prompt.
   */
  enable(): Promise<void>;
  disable(): Promise<void>;
  /** Web Push: asks the server to send a test notification to this device. Native: shows one locally, no server push. */
  test(): Promise<void>;
  /** Closes shown system notifications with `tag` (all when omitted). Best effort, never rejects. */
  closeShown(tag?: string): Promise<void>;
  /** Closes shown notifications for groups already viewed on any device. Best effort, never rejects. */
  syncShown(): Promise<void>;
  /** Runs `listener` whenever a notification is delivered to this device. Returns an unsubscribe. */
  onDelivered(listener: () => void): () => void;
  /** Opens the OS notification settings for this app. Resolves false when the host cannot; absent when it never can. */
  openSystemSettings?(): Promise<boolean>;
  /**
   * Web Push: this device's subscription endpoint, or null when not subscribed. Presence reports it so the server
   * keeps pushes away from the device in use. Never rejects; absent where the server does not push (native).
   */
  endpoint?(): Promise<string | null>;
  /**
   * Teams v1 (#903): this delivery bound to one team, its requests over that team's transport. Web Push binds the
   * browser's one subscription to the team it is enabled in. Absent where delivery is not per team (native).
   */
  forTeam?(teamId: number, transport: Transport): NotificationDelivery;
  /** The team a `forTeam` delivery is bound to; absent otherwise. */
  team?: number;
}

/** Ambient needs-input signal outside the page (tab icon, app badge). */
export interface Attention {
  /** `undefined` while the count is unknown. */
  setNeedsInput(count: number | undefined): void;
}

/** This server's app identity outside the page (DESIGN.md "Brand mark"). */
export interface AppIdentityInfo {
  /** Changes whenever the server's icon files change (`GET /api/appearance/icon` `version`). */
  iconVersion: string;
  /** The app name: "Stage", or "Stage · <suffix>" when the server sets one. */
  name: string;
}

/** Shows the server's app icon and name in host chrome: the tab icon (browser), the Dock icon and window title (desktop). */
export interface AppIdentity {
  set(identity: AppIdentityInfo): void;
  /** A downloadable PNG for installed web apps whose icons are managed manually. */
  iconDownloadUrl?(version: string): string;
}

/** Whether the server has a newer build of the app than this page runs. Reloading the page picks it up. */
export interface AppUpdates {
  /** A newer build is there and not dismissed. */
  ready(): boolean;
  /** Hides this build: `ready` stays false until a still newer one. */
  dismiss(): void;
  /** Looks for builds while subscribed, and runs `listener` when `ready` changes. Returns an unsubscribe. */
  subscribe(listener: () => void): () => void;
}

/**
 * Preferences of the device itself, the same for every server, account and team: they carry no data of any. The
 * startup script reads them before the app runs (packages/app/boot/start.ts), so hosts store them under these names.
 */
export const DEVICE_PREFERENCES: ReadonlySet<string> = new Set(["stage-theme", BOOT_KEY, MORE_KEY, SIDEBAR_WIDTH_KEY, DESKTOP_OPEN_KEY]);

/** Per-device preferences. Never throws: unavailable storage reads as null and drops writes. */
export interface PreferenceStorage {
  get(key: string): string | null;
  /** `null` removes the key. */
  set(key: string, value: string | null): void;
}

/** Shared-session lifecycle signals from the host. Signals carry no credential or account data. */
export interface SessionLifecycle {
  /** Announces a change to the session held by other views of this server. */
  changed(): void;
  /** Drops host-owned state for the protected view being discarded. */
  clearPrivateState(): void;
  subscribe(listener: (event: "changed" | "resume" | "suspend") => void): () => void;
}

/**
 * Where a host-managed connection to the Stage server stands. Only hosts that
 * start and supervise the connection themselves (desktop) provide one.
 * - `starting`: ensuring the per-user service and waiting for readiness
 * - `ready`: the server answers with a compatible API
 * - `reconnecting`: it was ready and stopped answering; retrying
 * - `stopped`: not running (after the reconnect window, or stopped on purpose)
 * - `failed`: the service or server failed (exited, crash loop, unhealthy)
 * - `unsupported`: no usable per-user service manager on this machine
 * - `misconfigured`: invalid configuration, permissions or app location
 * - `conflict`: another (terminal) server owns the data and cannot be used
 * - `incompatible`: the server speaks another API version
 * - `unreachable`: a remote server does not answer, or refuses this app (polling continues)
 *
 * For a remote target (`HostState.target.kind === "remote"`) only `starting` (steps `server`, `api`),
 * `ready`, `reconnecting`, `unreachable` and `incompatible` occur. The host never manages a remote server.
 */
export type HostPhase =
  | "starting"
  | "ready"
  | "reconnecting"
  | "stopped"
  | "failed"
  | "unsupported"
  | "misconfigured"
  | "conflict"
  | "incompatible"
  | "unreachable";

export interface HostProblem {
  code: string;
  message: string;
  fix: string;
}

/** The last Stage server the host reached. */
export interface HostServer {
  sharedAccess?: boolean;
  /** The target (saved server) id it belongs to: `local` or a remote's. */
  id: string;
  version: string;
  apiVersion: number;
  identity: string;
  /** STAGE_PUBLIC_URL of the server, when configured. */
  publicUrl: string | null;
  /** Unix socket path the host talks to; "" for a remote. */
  socket: string;
  /** Supervised by the per-user service (false: started from a terminal). */
  managed: boolean;
  pid: number | null;
}

/** The Stage server the host connects to: this machine's (`local`) or a saved remote. */
export interface HostTarget {
  /** `local` for this machine; a saved remote's id otherwise. */
  id: string;
  /** "This machine" for local; the user's name for a remote. */
  name: string;
  kind: "local" | "remote";
  /** A remote's base URL (`http(s)://host[:port]`); "" for local. */
  url: string;
}

export interface HostState {
  phase: HostPhase;
  /** Progress while starting. */
  step: "service" | "server" | "api" | null;
  /** One-line headline for the phase ("Stage server failed to start"). */
  title: string;
  /** Detail sentence, or "". */
  message: string;
  /** What to do about it, or "". */
  fix: string;
  /** A shell command that fixes or works around it, or "". */
  command: string;
  problems: HostProblem[];
  /** Last server log lines, oldest first. */
  logTail: string[];
  app: { name: string; version: string; identity: string; apiVersion: number };
  server: HostServer | null;
  /** Connected to a server started from a terminal, not the service. */
  foreground: boolean;
  /** Server build differs from the app's bundled server. */
  versionSkew: boolean;
  /** The active server. A change of `target.id` is a server switch: the app's data belongs to another server. */
  target: HostTarget;
  /** Increments each time the connection becomes ready, so live streams reopen. */
  epoch: number;
  /** Readies of the active server; a switch resets it to 0 (the app was never ready on the new server yet). */
  serverEpoch: number;
  /** Changes when the active server's native session changes. */
  accountEpoch?: number;
  /**
   * Teams v1: the active sign-in's team view generation (`HostTeams.select`), 0 or absent before the page selected.
   * A higher value than the page's own selection means the host ended that view (the account left the team).
   */
  viewGeneration?: number;
  /** A retry, start or restart is running. */
  busy: boolean;
  /** Development run against a foreground dev server. */
  dev: boolean;
}

export interface HostConnection {
  /** The latest state; the same object until it changes. */
  current(): HostState;
  /** Runs `listener` on every change. Returns an unsubscribe. */
  subscribe(listener: (state: HostState) => void): () => void;
  retry(): Promise<void>;
  startServer(): Promise<void>;
  /** Restarts the service onto the app's bundled server. */
  restartServer(): Promise<void>;
  /** Plain-text report for support: versions, status, problems, log tail. */
  diagnostics(): Promise<string>;
}

/** A login startup setting of the native host: `get` reads its real state, `set` changes it. Both reject with the host's message. */
export interface LoginStartup {
  get(): Promise<boolean>;
  set(enabled: boolean): Promise<void>;
}

/** One Stage server the host can connect to, as listed for switching. */
export interface HostServerEntry {
  id: string;
  name: string;
  kind: "local" | "remote";
  /** A remote's base URL; "" for local. */
  url: string;
  /** The host shows this server. */
  active: boolean;
  /** The server's needs-input count from its notification stream; null until known. */
  needsInput: number | null;
  /** The installation id and public URL the server last reported; "" or absent until it did. */
  installation?: string;
  publicUrl?: string;
}

/** A remote server to save. */
export interface HostServerInput {
  name: string;
  /** `http(s)://host[:port]`, no path. */
  url: string;
}

/** Result of testing a server URL before saving it. */
export interface HostServerTest {
  /** Something answered at the URL (even a refusal). */
  reachable: boolean;
  /** Its `/api/health`; 0 / "" when it did not answer as a Stage server. */
  apiVersion: number;
  identity: string;
  version: string;
  /** Why the server is not usable; "" when it is. */
  error: string;
  /** What to do about `error`; "". */
  hint: string;
  /** A setting or command to copy that fixes it (`STAGE_ALLOWED_ORIGINS=<url>` for a refused hostname); "". */
  command: string;
}

/**
 * The servers a native host can switch between: this machine's (always first, not editable or removable)
 * and saved remotes on a trusted network (no auth). Methods reject with the host's message on invalid input.
 */
export interface HostServers {
  list(): Promise<HostServerEntry[]>;
  /** Saves a remote server; does not switch to it. */
  add(input: HostServerInput): Promise<HostServerEntry>;
  /** Renames a remote or changes its URL (the active one reconnects on a new URL). */
  update(id: string, input: HostServerInput): Promise<HostServerEntry>;
  /** Removes a remote (switching to this machine first when it is active). */
  remove(id: string): Promise<void>;
  /** Makes a server active; the connection state follows (`HostState.target`, `serverEpoch` 0). */
  switch(id: string): Promise<void>;
  /** Checks a URL without saving it. Never rejects for an unreachable server. */
  test(url: string): Promise<HostServerTest>;
  /** Runs `listener` with the new list on every change (edits, switches, needs-input counts). Returns an unsubscribe. */
  subscribe(listener: (servers: HostServerEntry[]) => void): () => void;
}

/**
 * What the host tells about the last link it opened: it switched servers for it, or the link names a server that is
 * not saved (`url` is the address the link gives, "" for none; the host has not contacted it).
 */
export type HostLinkNotice =
  | { kind: "switched"; from: { id: string; name: string }; to: string }
  | { kind: "unknown"; path: string; installation: string; url: string };

/** Links a native host opens on the server they name. */
export interface HostLinks {
  /** The notice to show; the same object until it changes, null for none. */
  current(): HostLinkNotice | null;
  subscribe(listener: () => void): () => void;
  dismiss(): void;
  /**
   * Saves the server an `unknown` link names, switches to it and opens the link. Rejects, saving nothing, when no
   * server or another installation answers at the URL.
   */
  addServer(input: HostServerInput & { installation: string; path: string }): Promise<void>;
}

/** The page view a team call belongs to: the target and account generation it was mounted for (`HostState`). */
export interface HostTeamExpect {
  targetId: string;
  targetUrl: string;
  accountEpoch: number;
}

/**
 * Teams v1 selection held by a native host for the active server's sign-in. Server selection stays separate
 * (`HostServers.switch`); neither pairs a machine or manages a service. Methods reject when `expect` no longer
 * describes the active target and account (a stale view).
 */
export interface HostTeams {
  /** The team this sign-in last selected, after the host rechecked the account and membership; null when none. */
  hint(expect: HostTeamExpect): Promise<number | null>;
  /**
   * Makes a verified team (null: none, the chooser) this sign-in's view and returns the fresh view generation. The
   * host ends the previous view's requests, streams and attachment windows, and refuses scoped requests of any other
   * view. Its native notifications follow the selected team.
   */
  select(selection: HostTeamExpect & { team: number | null }): Promise<number>;
}

/** Host-owned services of a native shell. */
export interface HostServices {
  connection: HostConnection;
  /**
   * "Run Stage in the background at login" controls this machine's Stage service at login.
   * It leaves the running state and the app's login item alone. Changes are unavailable in a
   * development run and while a remote is active.
   */
  backgroundAtLogin: LoginStartup;
  /** "Open the app at login": the app's own login item only (a login launch opens it without a window). */
  openAppAtLogin: LoginStartup;
  /** Switching between Stage servers; absent when the host connects to one server only. */
  servers?: HostServers;
  /** Links to other servers; absent without server switching. */
  links?: HostLinks;
  /** Teams v1 selection the host enforces for a shared server's sign-in; absent where the page alone selects (browser). */
  teams?: HostTeams;
  /** Paths the host asks the app to show (deep links, menu items). Returns an unsubscribe. */
  onNavigate(listener: (path: string) => void): () => void;
}

/** A browser that can hand its links to the Stage desktop app. */
export interface DesktopApp {
  /**
   * The app path this page was opened with from outside Stage, once and only shortly after loading; null for a
   * reload, back or forward, a link inside Stage, a background tab and an installed web app window.
   */
  takeArrival(): string | null;
}

export interface Platform {
  transport: Transport;
  clipboard: Clipboard;
  links: Links;
  /** System notification delivery; absent when the host has none (yet). */
  notifications?: NotificationDelivery;
  attention: Attention;
  /** Host chrome that shows the server's app icon and name; absent where the host has none. */
  appIdentity?: AppIdentity;
  /** Newer builds of the app; absent where the host ships the app itself (desktop). */
  appUpdates?: AppUpdates;
  storage: PreferenceStorage;
  sessionLifecycle?: SessionLifecycle;
  /**
   * The host shows its own back and forward (a browser tab), so the app hides its arrows. Absent or false: the app
   * shows them (desktop shell, installed web app window).
   */
  hostHistoryControls?: boolean;
  /** Absent where no desktop app can open: in that app, and on phones and tablets. */
  desktopApp?: DesktopApp;
  /** Native shell services; absent in the browser. */
  host?: HostServices;
}

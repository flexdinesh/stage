import type {
  AccessStatus, Account, AppIcon, AppIconSettings, AccountRole, AgentCredential, AgentSetup, GrantInfo, GrantKind, Invitation, IssuedLink,
  IssuedTeamInvite, TeamInvitation, TeamMember, TeamMembershipChange, TeamRole, TeamSummary,
  AddedWorkspace, AddWorkspaceRequest, DirectoryListing, HarnessAction,
  Machine, MachineSkill, MachineSkillAction, MachineColor, MachineIconName, MachinePairing, MachineUpdatePolicy, PairingStatus, RemovedMachine, EnrollmentKey, EnrollmentKeyInput, NewEnrollmentKey,
  AccessLoss, Grant, GrantImpact, GrantList, GrantRecipient, GrantResourceKind, GrantSubject, LoadBucket, MachineRun, MinimalConnection, MinimalMachine, OutsideSessions,
  PauseWhen, RevocationDisposition, RunStop,
  ActionResult, Harness, HarnessFact, HarnessConnection, HarnessesReply, HarnessStatus, Capabilities, ExecutionConfig, ExecutionLinks, TaskState,
  CompletionPreview,
  AcceptanceRequest,
  AcceptanceResult,
  CloseTaskResponse,
  FinishRequest,
  AppendNoteInput,
  JournalEntry,
  JournalOwner,
  JournalPage,
  JournalQuery,
  CreateTreeRequest,
  StartTreeResponse,
  TreeDetail,
  TreeMembersResponse,
  TreeWithBrief,
  TreeList,
  TreePage,
  TreeListQuery,
  UpdateTreeRequest,
  TreeTargetRequest,
  TreeTargetResponse,
  Attachment,
  ElevatedCommand, ElevatedCommands, ElevatedPolicy, HostReview, MachineCommands, MachineInstructions, MachinePackage, SecretStatus, SharedInstructions, ExistingInstructions, SessionRef, VaultApproval, VaultChange, VaultList,
  Badge,
  CreateProjectRequest,
  CreateTaskRequest,
  DuplicateTaskRequest,
  CreateNoteRequest,
  CreateSnippetRequest,
  Note,
  NoteList,
  NoteListQuery,
  CreateScheduleRequest,
  DestinationCatalog,
  Schedule,
  ScheduleDetail,
  ScheduleList,
  ScheduleListQuery,
  SchedulePreview,
  SchedulePreviewRequest,
  UpdateScheduleRequest,
  Stats,
  StatsPullRequestPage,
  StatsPullRequestQuery,
  StatsQuery,
  Health,
  NotificationEvent,
  NotificationGroupPage,
  NotificationPage,
  Preferences,
  Project,
  ProjectEvent,
  ProjectGroup,
  GroupEdit,
  GroupEditInput,
  ProjectList,
  PushConfig,
  PushEndpointBody,
  PushSubscriptionBody,
  SyncResult,
  RequestResponse,
  Activity,
  Delivery,
  QueuedMessage,
  SessionRequest,
  Task,
  ClaimTaskResponse,
  DiscardRunRequest,
  DiscardRunResponse,
  ReportTaskRequest,
  ReportTaskResponse,
  TaskDetail,
  TaskWithBrief,
  TaskSessionSnapshot,
  LaunchLinkPreview,
  TaskList,
  TaskListQuery,
  TaskPage,
  Snippet,
  SnippetList,
  UnreadNotificationTags,
  UpdateTaskRequest,
  TickNoteRequest,
  UpdateNoteRequest,
  UpdateSnippetRequest,
  User,
  WorkDetails,
  WorkDetailsRequest,
  WorkspaceInventory,
} from "./types.ts";
import type { Transport } from "../platform/index.ts";
import { fullConnection, fullMachine } from "../lib/sharing.ts";

/** Non-2xx API response; `message` is the server's `{ error }` text, `code` its optional reason. */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string | null;
  readonly preview: unknown;
  /** The whole error body (unchecked), for codes that carry more than a message (`affectedRuns`). */
  readonly details: unknown;

  constructor(status: number, message: string, code: string | null = null, preview?: unknown, details: unknown = null) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.preview = preview;
    this.details = details;
  }
}

type QueryValue = string | number | boolean | readonly (string | number)[] | undefined;

/** Builds `?a=1&b=x,y`, skipping undefined and empty values. Arrays join with commas. */
/** A task list's filters as query params (paging params excluded). */
function taskListParams(q: TaskListQuery): Record<string, QueryValue> {
  return {
    project: q.project,
    state: q.state,
    q: q.q,
    from: q.from,
    to: q.to,
    completedFrom: q.completedFrom,
    completedBefore: q.completedBefore,
    completed: q.completed,
    finished: q.finished,
    tree: q.tree,
  };
}

/** A tree list's filters as query params (paging params excluded). */
function treeListParams(q: TreeListQuery): Record<string, QueryValue> {
  return { status: q.status, completedFrom: q.completedFrom, completedBefore: q.completedBefore, project: q.project };
}

export function toQuery(params: Record<string, QueryValue>, repeatable: readonly string[] = []): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined) continue;
    if (Array.isArray(value) && repeatable.includes(key)) {
      for (const item of value) search.append(key, String(item));
      continue;
    }
    const text = Array.isArray(value) ? value.join(",") : String(value);
    if (text !== "") search.set(key, text);
  }
  const query = search.toString();
  return query === "" ? "" : `?${query}`;
}

function errorCode(body: unknown): string | null {
  if (typeof body === "object" && body !== null && "code" in body && typeof body.code === "string") return body.code;
  return null;
}

function errorMessage(body: unknown, fallback: string): string {
  if (typeof body === "object" && body !== null && "error" in body && typeof body.error === "string") {
    return body.error;
  }
  return fallback;
}

type RequestOptions = { method?: string; body?: unknown; actionConfirmed?: boolean; signal?: AbortSignal | undefined };

const post = (body?: unknown): RequestOptions => (body === undefined ? { method: "POST" } : { method: "POST", body });
const actionPost = (body: Record<string, unknown>, confirmed: boolean): RequestOptions => ({ ...post(body), actionConfirmed: confirmed });
const patch = (body: unknown): RequestOptions => ({ method: "PATCH", body });
const put = (body: unknown): RequestOptions => ({ method: "PUT", body });
const del: RequestOptions = { method: "DELETE" };

const grantBase = (kind: GrantResourceKind, id: number) => (kind === "machine" ? `/machines/${id}` : `/connections/${id}`);

const harnessPath = (kind: Harness, rest: string) => `/harnesses/${encodeURIComponent(kind)}${rest}`;

type Fetch = <T>(path: string, init?: RequestOptions) => Promise<T>;

/** A machine's harness connection setup calls: base "" is the local machine (/api/harnesses), else /machines/{id}. A remote machine's call answers 503 with code machine_offline, machine_needs_update or machine_setup_starting when its worker cannot answer. */
function harnessCalls(apiFetch: Fetch, base: string) {
  const path = (kind: Harness, rest: string) => `${base}${harnessPath(kind, rest)}`;
  return {
    /** The harness kinds the server knows, their policies and copy, and what the machine can run and set up. */
    harnesses: () => apiFetch<HarnessesReply>(`${base}/harnesses`),
    /** Connection setup of a connectable harness (404 unknown kind, 409 none on the machine); `refresh` probes again instead of answering from cache. */
    harnessStatus: <D = unknown>(kind: Harness, { refresh = false }: { refresh?: boolean } = {}) =>
      apiFetch<HarnessStatus<D>>(path(kind, refresh ? "/status?refresh=1" : "/status")),
    /** Saves settings keyed by setup field id (null resets). */
    configureHarness: <D = unknown>(kind: Harness, settings: Record<string, unknown>) => apiFetch<HarnessStatus<D>>(path(kind, "/settings"), put(settings)),
    runHarnessAction: <D = unknown>(kind: Harness, action: string, input?: Record<string, unknown>, confirmed = false) =>
      apiFetch<HarnessStatus<D>>(path(kind, `/actions/${encodeURIComponent(action)}`), confirmed ? actionPost(input ?? {}, true) : post(input)),
    /** Forgets the connection's credentials; tasks and history stay. */
    disconnectHarness: <D = unknown>(kind: Harness) => apiFetch<HarnessStatus<D>>(path(kind, "/connection"), del),
    };
}

/** One machine's harness setup calls (the local machine's are on Api itself). */
export type HarnessApi = ReturnType<typeof harnessCalls>;

/** Typed Stage API client over a host transport (trusted contract: docs/api.md and docs/api/*.md). */
export type Api = ReturnType<typeof createApi>;

export function createApi(transport: Transport) {
  // Never queue, retry or retain owner traffic in a query/mutation cache.
  async function ownerRequest<T>(path: string, init: RequestInit): Promise<T> {
    const response = await transport.request(path, {
      ...init, credentials: "same-origin", redirect: "error", cache: "no-store",
    });
    if (!response.ok) {
      throw new ApiError(response.status, "Private request unavailable.", errorCode(await response.json().catch(() => null)));
    }
    return response.json();
  }

  async function request(path: string, init: RequestOptions): Promise<Response> {
    const headers: Record<string, string> = { Accept: "application/json" };
    if (init.actionConfirmed) headers["Stage-Action-Confirmed"] = "1";
    const req: RequestInit = { method: init.method ?? "GET", headers };
    if (init.signal !== undefined) req.signal = init.signal;
    if (init.body instanceof FormData) {
      req.body = init.body; // the transport sets the multipart boundary
    } else if (init.body !== undefined) {
      headers["Content-Type"] = "application/json";
      req.body = JSON.stringify(init.body);
    }
    const res = await transport.request(path, req);
    if (!res.ok) {
      const body: unknown = await res.json().catch(() => null);
      const code = errorCode(body);
      const preview = code === "preview_changed" && typeof body === "object" && body !== null && "preview" in body ? body.preview : undefined;
      throw new ApiError(res.status, errorMessage(body, `${res.status} ${res.statusText}`), code, preview, body);
    }
    return res;
  }

  /** Requests `path` and returns the JSON body typed as `T`. */
  async function apiFetch<T>(path: string, init: RequestOptions = {}): Promise<T> {
    const res = await request(path, init);
    return res.json();
  }

  /** For endpoints that return 204 No Content. */
  async function apiSend(path: string, init: RequestOptions = {}): Promise<void> {
    await request(path, init);
  }

  return {
    health: () => apiFetch<Health>("/health"),
    agentSetup: () => apiFetch<AgentSetup>("/agent-setup"),
    /** The caller's desktop app: `seen` with this server, `recent` within a day (docs/api/desktop.md). */
    desktop: () => apiFetch<{ seen: boolean; recent: boolean }>("/desktop"),
    openInDesktop: (path: string) => apiFetch<{ code: string; link: string }>("/desktop/opens", post({ path })),
    desktopOpened: (code: string) => apiFetch<{ opened: boolean }>(`/desktop/opens/${encodeURIComponent(code)}`),
    confirmDesktopOpen: (code: string) => apiSend(`/desktop/opens/${encodeURIComponent(code)}`, { method: "POST" }),
    accessStatus: () => apiFetch<AccessStatus>("/auth/status"),
    account: () => apiFetch<Account>("/me"),
    /** Teams v1: the caller's active memberships (unchecked JSON; parse with lib/teamScope.ts). */
    teams: () => apiFetch<unknown>("/teams"),
    /** Teams v1: checks one selection without changing any session or other client; 403 team_forbidden when not a member. */
    team: (id: number) => apiFetch<unknown>(`/teams/${id}`),
    login: (email: string, password: string) => apiFetch<Account>("/auth/login", post({ email, password })),
    desktopSignIn: (email: string, password: string) => apiSend("/auth/login", post({ email, password })),
    logout: () => apiSend("/auth/logout", post()),
    inspectGrant: (kind: GrantKind, token: string) => apiFetch<GrantInfo>(`/auth/${kind}/inspect`, post({ token })),
    setupAccount: (token: string, email: string, name: string, password: string) =>
      apiFetch<Account>("/auth/setup", post({ token, email, name, password })),
    acceptInvite: (token: string, name: string, password: string) =>
      apiFetch<Account>("/auth/invite", post({ token, name, password })),
    resetPassword: (token: string, password: string) => apiSend("/auth/reset", post({ token, password })),
    updateName: (name: string) => apiFetch<Account>("/account", patch({ name })),
    changePassword: (currentPassword: string, password: string) =>
      apiSend("/account/password", post({ currentPassword, password })),
    /** Teams v1 passes the team the credential acts in (account routes ignore Stage-Team-Id); without one the account's own credential. */
    issueAgentCredential: (teamId?: number) =>
      apiFetch<AgentCredential>("/account/agent-credential", post(teamId === undefined ? undefined : { teamId })),
    revokeAgentCredential: (teamId?: number) =>
      apiSend("/account/agent-credential", teamId === undefined ? del : { ...del, body: { teamId } }),
    accounts: (limit: number, beforeId?: number) => apiFetch<Account[]>(`/admin/accounts${toQuery({ limit, beforeId })}`),
    invitations: (limit: number, beforeId?: number) => apiFetch<Invitation[]>(`/admin/invitations${toQuery({ limit, beforeId })}`),
    setAccountRole: (id: number, role: AccountRole) => apiSend(`/admin/accounts/${id}/role`, patch({ role })),
    disableAccount: (id: number) => apiSend(`/admin/accounts/${id}/disable`, post()),
    issueResetLink: (id: number) => apiFetch<IssuedLink>(`/admin/accounts/${id}/reset`, post()),
    invite: (email: string) => apiFetch<IssuedLink>("/admin/invitations", post({ email })),
    replaceInvite: (id: number) => apiFetch<IssuedLink>(`/admin/invitations/${id}/replace`, post()),
    revokeInvite: (id: number) => apiSend(`/admin/invitations/${id}`, del),
    /**
     * Teams v1: accepts an invitation addressed to the signed-in account and returns the new membership (unchecked JSON;
     * parse with lib/teamScope.ts). 403 grant_unavailable when it is unusable or addressed to another account.
     */
    acceptTeamInvite: (token: string) => apiFetch<unknown>("/auth/invite/accept", post({ token })),
    /** Teams v1 team administration (team admins of `teamId` only; the team travels in the path, never a header). */
    teamMembers: (teamId: number) => apiFetch<TeamMember[]>(`/teams/${teamId}/members`),
    /** 409 last_team_admin when it would leave the team without an active Team Admin. */
    setMemberRole: (teamId: number, userId: number, role: TeamRole) =>
      apiFetch<TeamMembershipChange>(`/teams/${teamId}/members/${userId}`, patch({ role })),
    /** Ends one membership; the account and its other memberships remain. 409 last_team_admin as above. */
    removeMember: (teamId: number, userId: number) => apiSend(`/teams/${teamId}/members/${userId}`, del),
    teamInvitations: (teamId: number, limit: number, beforeId?: number) =>
      apiFetch<TeamInvitation[]>(`/teams/${teamId}/invitations${toQuery({ limit, beforeId })}`),
    inviteTeamMember: (teamId: number, email: string, role: TeamRole) =>
      apiFetch<IssuedTeamInvite>(`/teams/${teamId}/invitations`, post({ email, role })),
    replaceTeamInvite: (teamId: number, id: number) => apiFetch<IssuedTeamInvite>(`/teams/${teamId}/invitations/${id}/replace`, post()),
    revokeTeamInvite: (teamId: number, id: number) => apiSend(`/teams/${teamId}/invitations/${id}`, del),
    /** Teams v1 instance administration (instance admins only; no team access). Newest first. */
    adminTeams: (limit: number, beforeId?: number) => apiFetch<TeamSummary[]>(`/admin/teams${toQuery({ limit, beforeId })}`),
    createTeam: (name: string) => apiFetch<TeamSummary>("/admin/teams", post({ name })),
    /** A not-yet-activated team's invitation history (403 team_forbidden once it has had a membership). */
    firstAdminInvitations: (teamId: number, limit: number, beforeId?: number) =>
      apiFetch<TeamInvitation[]>(`/admin/teams/${teamId}/first-admin-invitations${toQuery({ limit, beforeId })}`),
    /** Always a Team Admin invitation. 409 account_conflict when the team is activated or the address has an open invitation. */
    inviteFirstAdmin: (teamId: number, email: string) =>
      apiFetch<IssuedTeamInvite>(`/admin/teams/${teamId}/first-admin-invitations`, post({ email })),
    replaceFirstAdminInvite: (teamId: number, id: number) =>
      apiFetch<IssuedTeamInvite>(`/admin/teams/${teamId}/first-admin-invitations/${id}/replace`, post()),
    revokeFirstAdminInvite: (teamId: number, id: number) => apiSend(`/admin/teams/${teamId}/first-admin-invitations/${id}`, del),
    ...harnessCalls(apiFetch, ""),
    /** A remote machine's harness setup, driven through its worker. */
    forMachine: (id: number): HarnessApi => harnessCalls(apiFetch, `/machines/${id}`),
    /** Teams v1: only usable connections, each with `access`; a use-only one is minimal (filled in, lib/sharing.ts). */
    connections: () =>
      apiFetch<{connections: (HarnessConnection | MinimalConnection)[]}>("/connections").then((r) => ({ connections: r.connections.map(fullConnection) })),
    /** Machines not removed, local (id 1) first. Teams v1: only those the caller owns or holds a grant on, each with `access`. */
    machines: () => apiFetch<{machines: (Machine | MinimalMachine)[]}>("/machines").then((r) => ({ machines: r.machines.map(fullMachine) })),
    /** Teams v1 sharing (owner in person): a machine's or connection's own grants. 403 sharing_forbidden for grantees. */
    grants: (kind: GrantResourceKind, id: number) => apiFetch<GrantList>(`${grantBase(kind, id)}/grants`),
    /** Members the owner can share with (IDs and display names only). */
    grantRecipients: (kind: GrantResourceKind, id: number) => apiFetch<{recipients: GrantRecipient[]}>(`${grantBase(kind, id)}/grants/recipients`),
    /** 201 added, 200 an identical grant exists; 409 connection_retired. */
    putGrant: async (kind: GrantResourceKind, id: number, subject: GrantSubject): Promise<{grant: Grant; created: boolean}> => {
      const res = await request(`${grantBase(kind, id)}/grants`, put({ subject: subject.kind === "team" ? { kind: "team" } : { kind: "member", userId: subject.userId } }));
      const grant: Grant = await res.json();
      return { grant, created: res.status === 201 };
    },
    /** What revoking `grantId` would do now (#900): affected active runs as opaque handles, and who loses use. */
    grantImpact: (kind: GrantResourceKind, id: number, grantId: number) =>
      apiFetch<GrantImpact>(`${grantBase(kind, id)}/grants/${grantId}/impact`),
    /**
     * No disposition: active runs that would lose access answer 409 revocation_disposition_required (`affectedRuns` in
     * ApiError.details) and nothing changes. A `choice` (from the impact route) sends `{disposition, impactRevision}`;
     * a stale revision answers 409 revocation_impact_stale with the current impact in ApiError.details.
     */
    revokeGrant: (kind: GrantResourceKind, id: number, grantId: number, choice?: { disposition: RevocationDisposition; impactRevision: string }) =>
      apiFetch<{accessLoss: AccessLoss}>(`${grantBase(kind, id)}/grants/${grantId}`, choice === undefined ? del : { method: "DELETE", body: choice }),
    /** `from`: an ISO time; `step`: minutes a bucket covers. */
    machineLoadHistory: (id: number, from: string, step: number) => apiFetch<{ buckets: LoadBucket[] }>(`/machines/${id}/load/history${toQuery({ from, step })}`),
    /** Its active sessions that Stage did not start, from the harnesses that list them. The owner's, never stored. */
    outsideSessions: (id: number) => apiFetch<OutsideSessions>(`/machines/${id}/sessions`),
    /** Teams v1, the machine's owner: its active runs, task and initiator only where the owner sees the work. */
    machineRuns: (id: number) => apiFetch<{runs: MachineRun[]}>(`/machines/${id}/runs`),
    /**
     * Stops one run by its opaque handle without reading it. 202 pending or acknowledged, 200 stopped; 409
     * operation_unavailable or run_not_active and 502 stop_failed carry `stop` in ApiError.details.
     */
    stopMachineRun: (id: number, handle: string) =>
      apiFetch<{handle: string; stop: RunStop | null}>(`/machines/${id}/runs/${encodeURIComponent(handle)}/stop`, post()),
    /** 400 blank or over 100 characters; 404 unknown or removed. */
    renameMachine: (id: number, label: string) => apiFetch<Machine>(`/machines/${id}`, patch({label})),
    setMachineColor: (id: number, color: MachineColor | "auto") => apiFetch<Machine>(`/machines/${id}`, patch({color})),
    setMachineIcon: (id: number, icon: MachineIconName | "auto") => apiFetch<Machine>(`/machines/${id}`, patch({icon})),
    /** Runs that hold back Auto starts there (1 or more); null: no limit. */
    setMachineRunLimit: (id: number, runLimit: number | null) => apiFetch<Machine>(`/machines/${id}`, patch({runLimit})),
    setMachineElevated: (id: number, elevated: ElevatedPolicy) => apiFetch<Machine>(`/machines/${id}`, patch({elevated})),
    /** Its latest elevated commands and what it can run (docs/reference/exec.md). */
    machineCommands: (id: number) => apiFetch<MachineCommands>(`/machines/${id}/elevated`),
    /** What a person can install there and its state now. The machine checks when asked: seconds, at most about 45. */
    machinePackages: (id: number) => apiFetch<{ packages: MachinePackage[] }>(`/machines/${id}/packages`),
    /** The caller's shared instructions and the machines that use them (docs/api/instructions.md). */
    instructions: () => apiFetch<SharedInstructions>("/instructions"),
    /** 409 `instructions_changed`: someone saved since `revision`. Answers once every machine did, or after at most 30 s. */
    saveInstructions: (body: { text: string; revision: number }) => apiFetch<SharedInstructions>("/instructions", put(body)),
    /** The machine's owner only, like the three below. */
    machineInstructions: (id: number) => apiFetch<MachineInstructions>(`/machines/${id}/instructions`),
    setMachineInstructions: (id: number, body: { on?: boolean; extra?: string }) => apiFetch<MachineInstructions>(`/machines/${id}/instructions`, patch(body)),
    /** Put the shared text in this agent's file; what is there moves aside. */
    putSharedInstructions: (id: number, agent: Harness) => apiFetch<MachineInstructions>(`/machines/${id}/instructions/use`, post({ agent })),
    /** The instructions files there are on the machine now. */
    instructionsFiles: (id: number) => apiFetch<{ files: ExistingInstructions[] }>(`/machines/${id}/instructions/files`),
    /** `password` is for root. Never through a mutation: its variables would keep it. */
    runMachineCommand: (id: number, body: { command: string; root: boolean; dir: string; password?: string }) =>
      apiFetch<ElevatedCommand>(`/machines/${id}/elevated`, post(body)),
    /** The current run's elevated commands. */
    taskCommands: (id: number) => apiFetch<ElevatedCommands>(`/tasks/${id}/elevated`),
    decideCommand: (id: string, allow: boolean, password?: string) =>
      apiFetch<ElevatedCommand>(`/elevated/${id}/decision`, post({ allow, ...(password === undefined ? {} : { password }) })),
    replyCommand: (id: string, text: string, hidden: boolean) => apiFetch<ElevatedCommand>(`/elevated/${id}/reply`, post({ text, hidden })),
    stopCommand: (id: string) => apiFetch<ElevatedCommand>(`/elevated/${id}/stop`, post()),
    /** A remote machine's worker update policy (409 `local_machine` for machine 1). */
    setMachineUpdatePolicy: (id: number, updatePolicy: MachineUpdatePolicy) => apiFetch<Machine>(`/machines/${id}`, patch({updatePolicy})),
    /** Ask a remote machine's worker to update: to its target, or `to` (a release or a commit of main). 202 once started. */
    updateMachine: (id: number, to = "", check = false) =>
      apiFetch<{target: string}>(`/machines/${id}/update`, post({...(to === "" ? {} : {to}), ...(check ? {check} : {})})),
    /** Install the Stage skill for its agents (an edited copy is kept beside it), or remove it for good. */
    changeMachineSkill: (id: number, action: MachineSkillAction) => apiFetch<{skill: MachineSkill}>(`/machines/${id}/skill`, post({action})),
    /** Revokes its token and retires its connections as history (409 `local_machine` for machine 1). */
    removeMachine: (id: number) => apiSend(`/machines/${id}`, del),
    /** Removed machines a pairing code can re-pair, most recently removed first. */
    removedMachines: () => apiFetch<{machines: RemovedMachine[]}>("/machines/removed"),
    /**
     * A one-time 10 minute code (409 `public_url_required` without STAGE_PUBLIC_URL). The code appears only here.
     * `machineId` re-pairs that removed machine (409 `machine_active` while it is still joined).
     */
    createPairing: (label: string, machineId?: number) =>
      apiFetch<MachinePairing>("/machines/pairings", post({...(label === "" ? {} : {label}), ...(machineId === undefined ? {} : {machineId})})),
    /** 404 when unknown, revoked or pruned. */
    pairingStatus: (id: number) => apiFetch<PairingStatus>(`/machines/pairings/${id}`),
    /** Revokes a code not yet redeemed (409 `pairing_redeemed` once it added a machine). */
    revokePairing: (id: number) => apiSend(`/machines/pairings/${id}`, del),
    /** Enrollment keys, newest first (never their secrets). */
    enrollmentKeys: () => apiFetch<{keys: EnrollmentKey[]}>("/machines/enrollment-keys"),
    /** A reusable key for unattended workers (409 `public_url_required` without STAGE_PUBLIC_URL). The key appears only here. */
    createEnrollmentKey: (input: EnrollmentKeyInput) => apiFetch<NewEnrollmentKey>("/machines/enrollment-keys", post(input)),
    /** Machines it joined keep their own tokens (404 when unknown). */
    revokeEnrollmentKey: (id: number) => apiSend(`/machines/enrollment-keys/${id}`, del),
    setAutoComplete: (connectionId: number, autoComplete: boolean) => apiFetch<{connection: HarnessConnection}>(`/connections/${connectionId}/auto-complete`, put({autoComplete})),
    /** `workspaceId`: the workspace whose models the config was chosen from, when the connection lists none itself. */
    setNewTaskConfig: (connectionId: number, config: ExecutionConfig | null, workspaceId?: string) => apiFetch<{connection: HarnessConnection}>(`/connections/${connectionId}/new-task-config`, put({config, workspaceId})),
    /** Forgets a retired connection, or a disconnected active one (409 while connected or its machine is offline, 404 when unknown or already forgotten). */
    forgetConnection: (id: number) => apiSend(`/connections/${id}`, del),
    connectionFacts: (id: number) => apiFetch<{ facts: HarnessFact[] }>(`/connections/${id}/facts`),
    runConnectionAction: (id: number, action: string, input: Record<string, unknown>, confirmed: boolean) =>
      apiFetch<ActionResult>(`/connections/${id}/actions/${encodeURIComponent(action)}`, actionPost(input, confirmed)),
    capabilities: (id: number, scope?: { workspaceId: string }, signal?: AbortSignal) =>
      apiFetch<Capabilities>(`/connections/${id}/capabilities${toQuery({ ...scope })}`, signal === undefined ? undefined : { signal }),
    sync: () => apiFetch<SyncResult>("/sync", post()),

    projects: (archived: ArchivedFilter = "false") => apiFetch<ProjectList>(`/projects${toQuery({ archived })}`),
    destinations: (signal: AbortSignal) => apiFetch<DestinationCatalog>("/projects?view=destinations&archived=all", { signal }),
    project: (id: number) => apiFetch<Project>(`/projects/${id}`),
    projectGroups: (signal: AbortSignal) =>
      apiFetch<{ groups: ProjectGroup[] }>("/project-groups?archived=all", { signal }),
    projectGroup: (id: number, signal: AbortSignal) =>
      apiFetch<ProjectGroup>(`/project-groups/${id}`, { signal }),
    projectIconImage: (id: number, key: string, signal: AbortSignal) =>
      apiFetch<{ image: string }>(`/projects/${id}/icon/${encodeURIComponent(key)}`, { signal }),
    setProjectIcon: (id: number, choice: { automatic: true } | { initials: string; color: string } | File) => {
      if (choice instanceof File) {
        const form = new FormData();
        form.append("file", choice);
        return apiSend(`/projects/${id}/icon`, put(form));
      }
      return apiSend(`/projects/${id}/icon`, put(choice));
    },
    editProjectGroup: (input: GroupEditInput, signal: AbortSignal, previewToken = "") =>
      apiFetch<GroupEdit>("/project-groups/membership", { ...post({ ...input, previewToken }), signal }),
    createProject: (body: CreateProjectRequest) => apiFetch<Project>("/projects", post(body)),
    /** An omitted field keeps its value: a rename sends only the title. */
    updateProject: (id: number, body: { title?: string; archived?: boolean }) => apiFetch<Project>(`/projects/${id}`, patch(body)),
    workspaces: (connectionId: number, refresh = true, signal?: AbortSignal) =>
      apiFetch<WorkspaceInventory>(`/connections/${connectionId}/workspaces${refresh ? "" : "?refresh=false"}`, { signal }),
    /** Asks the connection's harness to add a workspace (ADR 0012): 201, or 409/400/502 `workspace_not_listed`/504 `outcome_uncertain`. */
    addWorkspace: (connectionId: number, body: AddWorkspaceRequest) =>
      apiFetch<AddedWorkspace>(`/connections/${connectionId}/workspaces`, post(body)),
    /** Lists a folder's child folders on the connection's host (`directoryBrowse`); "" is the harness's default start. People only. */
    browseDirectories: (connectionId: number, path: string, hidden: boolean, signal?: AbortSignal) =>
      apiFetch<DirectoryListing>(`/connections/${connectionId}/directories${toQuery({ path, hidden: hidden ? "true" : undefined })}`, { signal }),
    projectEvents: (id: number) => apiFetch<{ events: ProjectEvent[] }>(`/projects/${id}/events`),
    projectActions: (id: number, scope: { connectionId: number; workspaceId: string }, signal?: AbortSignal) =>
      apiFetch<HarnessAction[]>(`/projects/${id}/actions${toQuery(scope)}`, { signal }),
    runProjectAction: (id: number, scope: { connectionId: number; workspaceId: string }, action: string, input: Record<string, unknown>, confirmed: boolean) =>
      apiFetch<ActionResult>(`/projects/${id}/actions/${encodeURIComponent(action)}${toQuery(scope)}`, actionPost(input, confirmed)),

    tasks: (q: TaskListQuery = {}) => apiFetch<TaskList>(`/tasks${toQuery(taskListParams(q))}`),
    /** One page of `q` (newest first); `cursor` is the previous page's `nextCursor`. */
    taskPage: (q: TaskListQuery, limit: number, cursor?: string) =>
      apiFetch<TaskPage>(`/tasks${toQuery({ ...taskListParams(q), sort: q.sort, limit, cursor })}`),
    previewLaunchLink: (id: number, link: string) => apiFetch<LaunchLinkPreview>(`/tasks/${id}/launch-link/preview`, { method: "POST", body: { link } }),
    attachLaunchLink: (id: number, link: string, preview: LaunchLinkPreview) => apiFetch<Task>(`/tasks/${id}/launch-link`, { method: "POST", body: { link, attempt: preview.attempt, revision: preview.revision, environment: preview.environment } }),
    task: (id: number) => apiFetch<TaskDetail>(`/tasks/${id}`),
    /** The task with its pickup brief: what an agent needs to claim and run it anywhere (Full brief). */
    taskBrief: (id: number) => apiFetch<TaskWithBrief>(`/tasks/${id}?brief=1`),
    taskSession: (id: number, attempt: number) => apiFetch<TaskSessionSnapshot>(`/tasks/${id}/sessions/${attempt}`),
    completionPreview: (id: number) => apiFetch<CompletionPreview>(`/tasks/${id}/completion-preview`),
    completeTask: (id: number, body: AcceptanceRequest) => apiFetch<AcceptanceResult>(`/tasks/${id}/complete`, post(body)),
    /** Reopens a completed or closed task (a closed task's reopen ignores `revision`). */
    reopenTask: (id: number, body: AcceptanceRequest) => apiFetch<AcceptanceResult>(`/tasks/${id}/reopen`, post(body)),
    /** Closes a task (ADR 0031): refused while running or needs input, or once completed (reopen first). */
    closeTask: (id: number, body: FinishRequest) => apiFetch<CloseTaskResponse>(`/tasks/${id}/close`, post(body)),
    journal: (owner: JournalOwner, q: JournalQuery = {}) =>
      apiFetch<JournalPage>(`${journalPath(owner)}${toQuery({ ...q })}`),
    journalEntry: (id: number) => apiFetch<JournalEntry>(`/journal/${id}`),
    appendNote: (owner: JournalOwner, body: AppendNoteInput) =>
      apiFetch<JournalEntry>(journalPath(owner), post(body)),
    createTask: (body: CreateTaskRequest) => apiFetch<Task>("/tasks", post(body)),
    updateTask: (id: number, body: UpdateTaskRequest) => apiFetch<Task>(`/tasks/${id}`, patch(body)),
    /** Deletes only when the server permits it (409 when work is recorded: archive it). */
    deleteTask: (id: number) => apiSend(`/tasks/${id}`, del),
    archiveTask: (id: number) => apiFetch<Task>(`/tasks/${id}/archive`, post()),
    unarchiveTask: (id: number) => apiFetch<Task>(`/tasks/${id}/unarchive`, post()),
    startTask: (id: number) => apiFetch<Task>(`/tasks/${id}/start`, post()),
    /**
     * Pauses the task's run (ADR 0042): after the agent's turn, or now. A persisted interrupt adds `stop` (202 while
     * pending: the machine has not acknowledged it).
     */
    pauseTask: (id: number, when: PauseWhen) => apiFetch<Task & { stop?: RunStop }>(`/tasks/${id}/pause`, post({ when })),
    /** Withdraws a requested pause, or continues a paused task's session. */
    resumeTask: (id: number) => apiFetch<Task>(`/tasks/${id}/resume`, post()),
    /**
     * Teams v1 (docs/api/shared-work.md#automation): makes the caller the authorizer of the task's automatic start at
     * `expectedRevision`. 409 `automation_revision_changed` when its instructions moved on, 403 `destination_unavailable`
     * without Start, 409 out of backlog, 404 on legacy servers.
     */
    resumeTaskAutomation: (id: number, expectedRevision: number) =>
      apiFetch<Task>(`/tasks/${id}/resume-automation`, post({ expectedRevision })),
    /** Makes the task agent-run (ADR 0016): Stage launches and watches nothing for it until a report or release. */
    claimTask: (id: number) => apiFetch<ClaimTaskResponse>(`/tasks/${id}/claim`, post()),
    /** Reports an agent-run task's outcome; without an open claim it takes a running or ended session over first. */
    reportTask: (id: number, body: ReportTaskRequest) => apiFetch<ReportTaskResponse>(`/tasks/${id}/report`, post(body)),
    /** Records where the task's work lives (ADR 0039); allowed in any state and changes none. */
    setWorkDetails: (id: number, body: WorkDetailsRequest) => apiFetch<WorkDetails>(`/tasks/${id}/work`, patch(body)),
    /** Ends the task's claim and returns it to backlog. */
    releaseTask: (id: number) => apiFetch<Task>(`/tasks/${id}/release`, post()),
    /** Discards the task's run (ADR 0029): Stage stops following its session and holds the task in backlog. */
    discardRun: (id: number, body: DiscardRunRequest) => apiFetch<DiscardRunResponse>(`/tasks/${id}/discard-run`, post(body)),
    taskActions: (id: number) => apiFetch<HarnessAction[]>(`/tasks/${id}/actions`),
    runTaskAction: (id: number, actionId: string, input: Record<string, unknown>, confirmed: boolean) =>
      apiFetch<ActionResult>(`/tasks/${id}/actions/${encodeURIComponent(actionId)}`, actionPost(input, confirmed)),
    secretVault: (id: number, attempt: number, signal: AbortSignal) =>
      ownerRequest<VaultList>(`/tasks/${id}/attempts/${attempt}/secret-requests/vault`, { method: "GET", signal }),
    changeSecretVault: (id: number, attempt: number, change: VaultChange) =>
      ownerRequest<VaultList>(`/tasks/${id}/attempts/${attempt}/secret-requests/vault`, {
        method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(change),
      }),
    approveVaultUse: (review: HostReview, approval: VaultApproval) =>
      ownerRequest<SecretStatus>(`/tasks/${review.taskId}/attempts/${review.attempt}/secret-requests/${encodeURIComponent(review.ref)}/decision`, {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ revision: review.revision, decision: review.decision, allow: true,
          save: approval.save, saved: approval.saved, value: approval.value }),
      }),
    secretReviews: (id: number, attempt: number, signal: AbortSignal) =>
      ownerRequest<{ reviews: HostReview[]; available: boolean }>(`/tasks/${id}/attempts/${attempt}/secret-requests/reviews`, { method: "GET", signal }),
    decideSecret: (review: HostReview, allow: boolean, value?: string) =>
      ownerRequest<SecretStatus>(`/tasks/${review.taskId}/attempts/${review.attempt}/secret-requests/${encodeURIComponent(review.ref)}/decision`, {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ revision: review.revision, decision: review.decision, allow,
          ...(allow && review.state === "pending_input" ? { value } : {}) }),
      }),
    /** What the task's session waits on (409 `operation_unavailable` when its harness can't answer from Stage). */
    taskRequests: (id: number) => apiFetch<{requests: SessionRequest[]}>(`/tasks/${id}/requests`),
    getActivity: (id: number, q: {attempt?: number; limit?: number} = {}) =>
      apiFetch<{activity: Activity}>(`/tasks/${id}/activity${toQuery(q)}`),
    taskQueue: (id: number, signal?: AbortSignal) =>
      apiFetch<{messages: QueuedMessage[]}>(`/tasks/${id}/queue`, { signal }),
    cancelQueuedMessage: (id: number, messageId: string) =>
      apiSend(`/tasks/${id}/queue/${encodeURIComponent(messageId)}`, del),
    steerQueuedMessage: (id: number, messageId: string) =>
      apiSend(`/tasks/${id}/queue/${encodeURIComponent(messageId)}/steer`, post()),
    /** Replaces the whole text (`queueEdit`). The harness keeps no revision: the last edit wins. */
    editQueuedMessage: (id: number, messageId: string, text: string) =>
      apiSend(`/tasks/${id}/queue/${encodeURIComponent(messageId)}`, patch({ text })),
    /** Moves before another queued message, or to the end with `null` (`queueReorder`). 409 when `before` left the queue. */
    moveQueuedMessage: (id: number, messageId: string, before: string | null) =>
      apiSend(`/tasks/${id}/queue/${encodeURIComponent(messageId)}/move`, post(before === null ? {} : { before })),
    /**
     * Answers one request, a person only (400 the answer doesn't fit, 404 no longer pending, 403 `principal_forbidden` for an agent). With
     * `expectedStateRevision` (the task's `stateRevision`) the first answer wins: 409 `already_answered` when it moved on or was answered first.
     */
    respondRequest: (id: number, requestId: string, body: RequestResponse, expectedStateRevision?: number) =>
      apiFetch<Task>(`/tasks/${id}/requests/${encodeURIComponent(requestId)}`, post(expectedStateRevision === undefined ? body : { ...body, expectedStateRevision })),
    /** Delivers a session message, a person only (409 `session_busy` when it can't take it now, 409 `already_answered` when a guarded reply lost, 403 `principal_forbidden` for an agent). */
    sendMessage: (id: number, text: string, delivery?: Delivery, expectedStateRevision?: number) =>
      apiFetch<Task>(`/tasks/${id}/messages`, post({text, delivery, expectedStateRevision})),
    duplicateTask: (id: number, draft?: DuplicateTaskRequest) => apiFetch<Task>(`/tasks/${id}/duplicate`, post(draft)),
    /** Replaces a backlog task's needs ([] clears them); a task outside a tree joins the needs' tree. */
    setNeeds: (id: number, needs: number[]) => apiFetch<Task>(`/tasks/${id}/needs`, { method: "PUT", body: { needs } }),

    trees: (q: TreeListQuery = {}) => apiFetch<TreeList>(`/trees${toQuery(treeListParams(q))}`),
    /** One page of `q` (newest first); `cursor` is the previous page's `nextCursor`. */
    treePage: (q: TreeListQuery, limit: number, cursor?: string) =>
      apiFetch<TreePage>(`/trees${toQuery({ ...treeListParams(q), sort: q.sort, limit, cursor })}`),
    tree: (id: number) => apiFetch<TreeDetail>(`/trees/${id}`),
    /** The tree with its brief: ordering rules and each member, for an agent running it (Full brief). */
    treeBrief: (id: number) => apiFetch<TreeWithBrief>(`/trees/${id}?brief=1`),
    createTree: (body: CreateTreeRequest) => apiFetch<TreeDetail>("/trees", post(body)),
    updateTree: (id: number, body: UpdateTreeRequest) => apiFetch<TreeDetail>(`/trees/${id}`, patch(body)),
    /** Completes or closes the tree: every member not completed or closed is closed with it (ADR 0031). */
    completeTree: (id: number, body: FinishRequest) => apiFetch<TreeDetail>(`/trees/${id}/complete`, post(body)),
    closeTree: (id: number, body: FinishRequest) => apiFetch<TreeDetail>(`/trees/${id}/close`, post(body)),
    /** Nothing new of the tree starts until it is resumed; its running tasks finish, or are paused now. */
    pauseTree: (id: number, running: "finish" | "now") => apiFetch<TreeMembersResponse>(`/trees/${id}/pause`, post({ running })),
    /** Ends the tree's pause and continues the tasks it paused. */
    resumeTree: (id: number) => apiFetch<TreeMembersResponse>(`/trees/${id}/resume`, post()),
    /** Reopens a finished tree and the members closed with it. */
    reopenTree: (id: number) => apiFetch<TreeDetail>(`/trees/${id}/reopen`, post({})),
    /** Archive hides a tree from default lists and changes nothing else. */
    archiveTree: (id: number) => apiFetch<TreeDetail>(`/trees/${id}/archive`, post({})),
    unarchiveTree: (id: number) => apiFetch<TreeDetail>(`/trees/${id}/unarchive`, post({})),
    /** Deletes a tree and its tasks only when no recorded work prevents it. */
    deleteTree: (id: number) => apiSend(`/trees/${id}`, del),
    /** Detaches tasks and archives the tree, retaining its notes and event history. */
    dissolveTree: (id: number) => apiSend(`/trees/${id}/dissolve`, post()),
    /** Adds a task (a member of another tree moves); needs omitted keeps its needs. */
    addToTree: (id: number, taskId: number, needs?: number[]) =>
      apiFetch<TreeDetail>(`/trees/${id}/tasks`, post(needs === undefined ? { taskId } : { taskId, needs })),
    /** Splices the task out: its dependents take over its needs. */
    removeFromTree: (id: number, taskId: number) => apiSend(`/trees/${id}/tasks/${taskId}`, del),
    /** Starts every ready member, or only `taskIds`. */
    startTree: (id: number, taskIds?: number[]) => apiFetch<StartTreeResponse>(`/trees/${id}/start`, post(taskIds === undefined ? undefined : { taskIds })),
    /** Sets one run-target box on every unstarted member; members it could not complete come back as skipped drafts. */
    setTreeTarget: (id: number, body: TreeTargetRequest) => apiFetch<TreeTargetResponse>(`/trees/${id}/target`, post(body)),
    /** Ends the tree's agent claim: automatic starts resume (409 when not claimed). */

    schedules: (q: ScheduleListQuery = {}) =>
      apiFetch<ScheduleList>(`/schedules${toQuery({ project: q.project, dueWithin: q.dueWithin })}`),
    schedule: (id: number) => apiFetch<ScheduleDetail>(`/schedules/${id}`),
    createSchedule: (body: CreateScheduleRequest) => apiFetch<Schedule>("/schedules", post(body)),
    updateSchedule: (id: number, body: UpdateScheduleRequest) => apiFetch<Schedule>(`/schedules/${id}`, patch(body)),
    deleteSchedule: (id: number) => apiSend(`/schedules/${id}`, del),
    runSchedule: (id: number) => apiFetch<Task>(`/schedules/${id}/run`, post()),
    /** Teams v1: resumes the schedule's automatic fires as the caller at `expectedRevision` (as resumeTaskAutomation). */
    resumeScheduleAutomation: (id: number, expectedRevision: number) =>
      apiFetch<Schedule>(`/schedules/${id}/resume-automation`, post({ expectedRevision })),
    previewSchedule: (body: SchedulePreviewRequest) => apiFetch<SchedulePreview>("/schedules/preview", post(body)),

    uploadImage: (file: File) => {
      const form = new FormData();
      form.append("file", file);
      return apiFetch<Attachment>("/uploads", post(form));
    },
    deleteAttachment: (id: number) => apiSend(`/attachments/${id}`, del),

    resolveRef: (ref: string, connectionId?: number, cached?: boolean, signal?: AbortSignal) => apiFetch<{ kind: string; taskId: number | null; attempt?: number; session: SessionRef | null; links: ExecutionLinks; state?: TaskState; sessionTitle?: string; readable?: boolean }>(`/refs/resolve${toQuery({ ref, connectionId, cached })}`, { signal }),

    snippets: () => apiFetch<SnippetList>("/snippets"),
    createSnippet: (body: CreateSnippetRequest) => apiFetch<Snippet>("/snippets", post(body)),
    updateSnippet: (id: number, body: UpdateSnippetRequest) => apiFetch<Snippet>(`/snippets/${id}`, patch(body)),
    deleteSnippet: (id: number) => apiSend(`/snippets/${id}`, del),

    stats: (q: StatsQuery) => apiFetch<Stats>(`/stats${toQuery({ from: q.from, to: q.to, project: q.project })}`),
    statsPullRequests: (q: StatsPullRequestQuery) =>
      apiFetch<StatsPullRequestPage>(`/stats/pull-requests${toQuery({ from: q.from, to: q.to, project: q.project, repo: q.repo, state: q.state, limit: q.limit })}`),

    notes: (q: NoteListQuery = {}) => apiFetch<NoteList>(`/notes${toQuery({ status: q.status, project: q.project, task: q.task, q: q.q, unticked: q.unticked })}`),
    note: (id: number) => apiFetch<Note>(`/notes/${id}`),
    createNote: (body: CreateNoteRequest) => apiFetch<Note>("/notes", post(body)),
    updateNote: (id: number, body: UpdateNoteRequest) => apiFetch<Note>(`/notes/${id}`, patch(body)),
    tickNote: (id: number, body: TickNoteRequest) => apiFetch<Note>(`/notes/${id}/tick`, post(body)),
    deleteNote: (id: number) => apiSend(`/notes/${id}`, del),

    me: () => apiFetch<User>("/me"),

    preferences: () => apiFetch<Preferences>("/preferences"),
    setDefaultConnection: (connectionId: number | null) =>
      apiFetch<Preferences>("/preferences/default-connection", { method: "PUT", body: { connectionId } }),
    setNotifyEvents: (events: NotificationEvent[]) =>
      apiFetch<Preferences>("/preferences/notifications", { method: "PUT", body: { events } }),
    appIcon: () => apiFetch<AppIcon>("/appearance/icon"),
    setAppIcon: (body: AppIconSettings) => apiFetch<AppIcon>("/appearance/icon", { method: "PUT", body }),
    setAppName: (suffix: string) => apiFetch<AppIcon>("/appearance/name", { method: "PUT", body: { suffix } }),


    pushConfig: () => apiFetch<PushConfig>("/push/config"),
    subscribePush: (body: PushSubscriptionBody) => apiSend("/push/subscriptions", post(body)),
    checkPushSubscription: (body: PushEndpointBody) => apiFetch<{ bound: boolean }>("/push/subscriptions/check", post(body)),
    unsubscribePush: (body: PushEndpointBody) => apiSend("/push/subscriptions", { method: "DELETE", body }),
    testPush: (body: PushEndpointBody) => apiSend("/push/test", post(body)),
    /** This client is (or stopped being) in active use: visible and focused (docs/api.md "Presence"). */
    reportPresence: (body: { clientId: string; active: boolean; endpoint?: string }) => apiSend("/presence", post(body)),
    badge: () => apiFetch<Badge>("/badge"),
    notifications: (q: { limit?: number; before?: number | undefined; group?: string } = {}) =>
      apiFetch<NotificationPage>(`/notifications${toQuery({ limit: q.limit, before: q.before, group: q.group })}`),
    notificationGroups: (q: { limit?: number; cursor?: string | undefined; filter?: "unread" | undefined } = {}) =>
      apiFetch<NotificationGroupPage>(`/notifications/groups${toQuery({ limit: q.limit, cursor: q.cursor, filter: q.filter })}`),
    markNotificationsRead: (upTo: number) => apiSend("/notifications/read", post({ upTo })),
    markNotificationGroupsRead: (groups: string[]) => apiSend("/notifications/read", post({ groups })),
    unreadNotificationTags: () => apiFetch<UnreadNotificationTags>("/notifications/unread-tags"),

    /** Image bytes URL (immutable; safe to cache). */
    attachmentUrl: (id: number) => transport.assetUrl(`/attachments/${id}`),
  };
}

export type ArchivedFilter = "true" | "false" | "all";

function journalPath(owner: JournalOwner): string {
  return owner.taskId === undefined ? `/trees/${owner.treeId}/journal` : `/tasks/${owner.taskId}/journal`;
}

// Primitives gallery (/dev/ui): every shared component in its states, for visual checks in both themes and at
// phone width. Unlinked and lazy-loaded; not a product page.
import { useState, type ReactNode } from "react";
import { IconArrowRight, IconBell, IconClose, IconOpen, IconPlus, IconRefresh, IconSearch, IconTrash } from "../components/icons.tsx";
import { RequestCard, RowRequestControls, RowRequestLine } from "../components/Requests.tsx";
import { ActivitySection } from "../components/session/ActivitySection.tsx";
import { ConversationPanel } from "../components/session/AgentView.tsx";
import { SessionDetails } from "../components/session/SessionDetails.tsx";
import { UsagePanel } from "../components/Usage.tsx";
import { SessionComposer } from "../components/session/SessionComposer.tsx";
import { ApiError } from "../api/client.ts";
import type { GrantImpact, MachineRun, PublishedResult, RevocationDisposition, WorkDetails } from "../api/types.ts";
import { ResultPanel, ResultSection } from "../components/Result.tsx";
import { WorkPanel, WorkSection } from "../components/WorkDetails.tsx";
import { PrivateSessionNotice } from "../components/session/SessionView.tsx";
import { ActiveRunsView } from "../components/MachineRuns.tsx";
import { RunChoice } from "../components/Sharing.tsx";
import { WAITING_ELSEWHERE } from "../lib/liveAccess.ts";
import { TASK_STATUSES, type ActionResult, type AgentInbox, type AgentQuestion, type Capabilities, type Delivery, type ExecutionConfig, type HarnessAction, type SessionRequest, type Usage } from "../api/types.ts";
import { OutcomeProvenance, StatusTag, statusChipView } from "../components/StateBadge.tsx";
import { CapabilityList } from "../components/ConnectionCapabilities.tsx";
import { HarnessFields } from "../components/HarnessFields.tsx";
import { SessionToolbarActions } from "../components/SessionToolbarActions.tsx";
import { ResumeCommand } from "../components/SessionAction.tsx";
import { LaunchMeta } from "../components/LaunchMeta.tsx";
import { launchParts, runSummary } from "../lib/capabilities.ts";
import { sessionDetails, type SessionDetail } from "../lib/sessionDetails.ts";
import { isHalted, isLive } from "../lib/tasks.ts";
import { LoadCharts, LoadStrip } from "../components/LoadHistory.tsx";
import { MachineName } from "../components/MachineLabel.tsx";
import { loadSlots, loadWindow } from "../lib/loadHistory.ts";
import { MACHINE_COLORS, MACHINE_ICONS } from "../lib/machines.ts";
import { RunLine } from "../components/TaskRunLine.tsx";
import { AGENT_TARGET, harnessTarget, rowRequestAction } from "../lib/requests.ts";
import { composerDelivery } from "../lib/sessionComposer.ts";
import { FIXTURE_ACTIVITY, FIXTURE_DELIVERY } from "../harnesses/index.ts";
import {
  Alert,
  Button,
  Checkbox,
  ChoiceList,
  ChoiceRow,
  Chip,
  Combobox,
  ConfirmDialog, ConfirmInline,
  CornerBadge,
  CopyButton,
  CommandBox,
  CommandTabs,
  Detail,
  Details,
  DisclosureButton,
  Drawer,
  EmptyState,
  ErrorText,
  ExternalLink,
  Field,
  FieldGroup,
  Highlight,
  Hint,
  AppIconButton,
  IconButton,
  IdTag,
  InlineError,
  Input,
  KeyHints,
  Kbd,
  linkClass,
  Marker,
  Menu,
  MenuGroup,
  MenuItem,
  MenuSeparator,
  Meta,
  MetaLine,
  Muted,
  PageHeader,
  Panel,
  PanelHeader,
  PopoverPanel,
  Radio,
  RelTime,
  Row,
  RowButton,
  RowList,
  SectionHeading,
  Segmented,
  Skeleton,
  SkeletonBar,
  SkeletonRows,
  StateText,
  SubHeading,
  TextButton,
  TextLink,
  Textarea,
  useMenu,
  usePopover,
  type ChipTone,
} from "../components/ui.tsx";

const LONG_OPTIONS = Array.from({ length: 24 }, (_, i) => ({ value: String(i), label: `workspace-${i + 1}`, detail: `/home/dev/workspace-${i + 1}` }));
const TONES: readonly ChipTone[] = ["need", "run", "review", "done", "ok", "bad", "idle", "plain"];
/** Each status chip with a tag or provenance line it can carry (ADR 0031). */
const STATUS_DETAIL: Record<(typeof TASK_STATUSES)[number], { tag?: string; provenance?: string }> = {
  backlog: { tag: "blocked · need #4 closed" },
  running: { tag: "launching" },
  needs_input: {},
  to_review: {},
  failed: { tag: "interrupted" },
  paused: { tag: "continues on resume" },
  completed: { provenance: "completed by agent" },
  closed: { provenance: 'closed by you · "approach abandoned"' },
};
const BADGES: readonly (readonly [number, "plain" | "need" | "bad"])[] = [[3, "plain"], [55, "plain"], [120, "plain"], [7, "need"], [2, "bad"]];
const COLORS = ["bg", "surface", "panel", "line", "line-strong", "fg", "muted", "accent", "need", "need-fg", "run", "review", "done", "ok", "bad", "idle"] as const;
const TYPE_ROLES = ["label", "meta-sm", "meta", "detail", "small", "ui", "body", "title", "headline"] as const;

const choice = (id: string, label: string) => ({ id, label, available: true });
const SAMPLE_APPROVAL: SessionRequest = {
  id: "r1",
  kind: "approval",
  title: "Run a command",
  detail: "Create p2.txt and echo made",
  preview: "touch p2.txt && echo made",
  options: [choice("allow", "Allow"), choice("deny", "Deny")],
  textOption: "deny",
  createdAt: "2026-11-25T07:00:00Z",
};
const SAMPLE_ALWAYS: SessionRequest = {
  ...SAMPLE_APPROVAL,
  id: "r2",
  title: "Run a command",
  detail: "Run the migration check",
  preview: Array.from({ length: 12 }, (_, i) => `step ${i + 1}: go test ./internal/db/... -run TestMigration${i + 1}`).join("\n"),
  options: [
    choice("allow", "Allow"),
    choice("always:0", "Always allow `Bash(go test:*)` in this project (.claude/settings.local.json)"),
    choice("always:1", "Allow and accept edits for this session"),
    choice("deny", "Deny"),
  ],
};
const SAMPLE_QUESTION: SessionRequest = {
  id: "r3",
  kind: "question",
  title: "Claude Code asks",
  questions: [
    { id: "0", header: "Color", prompt: "Which color do you prefer?", options: [{ label: "Red", description: "Warm" }, { label: "Blue", description: "Cool" }], custom: true },
    { id: "1", header: "Sizes", prompt: "Which sizes ship first?", options: [{ label: "Small" }, { label: "Medium" }, { label: "Large" }], multi: true },
    { id: "2", header: "Name", prompt: "What should the release be called?", options: [], custom: true },
  ],
  createdAt: "2026-11-25T07:00:00Z",
};
// An agent-run task's pending question, as GET /tasks/:id/requests serves it.
const SAMPLE_AGENT_QUESTION: SessionRequest = {
  id: "q7",
  kind: "question",
  title: "Agent asks",
  questions: [{ id: "answer", prompt: "Keep the old /v1 route as a redirect, or remove it?", options: [{ label: "Redirect" }, { label: "Remove" }], custom: true }],
  createdAt: "2026-11-25T07:00:00Z",
};
const agentQuestion = (id: number, question: string, extra: Partial<AgentQuestion> = {}): AgentQuestion => ({
  id, requestId: `q${id}`, question, options: [], askedAt: "2026-11-25T06:40:00Z", askedBy: "agent",
  answer: null, answeredAt: null, answeredBy: null, closedAt: null, closeReason: null, ...extra,
});
const SAMPLE_AGENT_INBOX: AgentInbox = {
  questions: [
    agentQuestion(5, "Which branch should the fix land on?", { answer: "release/2.4, then cherry-pick to main.", answeredAt: "2026-11-25T06:44:00Z", answeredBy: "user" }),
    agentQuestion(6, "Run the full e2e suite before reporting?", { askedAt: "2026-11-25T06:50:00Z", options: ["Yes", "No"], closedAt: "2026-11-25T06:52:00Z", closeReason: "released" }),
    agentQuestion(7, "Keep the old /v1 route as a redirect, or remove it?", { askedAt: "2026-11-25T07:00:00Z", options: ["Redirect", "Remove"] }),
  ],
  messages: [{ id: 41, text: "The flaky login test is known; skip it for now.", createdAt: "2026-11-25T06:47:00Z" }],
  notes: [
    { id: 38, text: "Reproduced: the session cookie drops on the /v2 redirect.", category: "finding", createdAt: "2026-11-25T06:42:00Z" },
    { id: 44, text: "Fix in place on release/2.4; running the unit suite.", createdAt: "2026-11-25T06:55:00Z" },
  ],
};
const noop = () => undefined;
// A harness as its capabilities declare it: the Harness group, the capability list and the launch meta line read only this.
const SAMPLE_CAPS: Capabilities = {
  models: [
    { id: "gpt-5", label: "GPT-5", available: true, group: "", permissions: null, options: [{ id: "effort", kind: "choice", label: "Reasoning effort", values: ["low", "medium", "high"], default: "medium" }] },
    { id: "gpt-5-mini", label: "GPT-5 mini", available: true, group: "", permissions: null, options: null },
  ],
  options: [
    { id: "worktree", kind: "boolean", label: "Worktree", values: [true, false], default: false, fixed: true },
    { id: "baseRef", kind: "text", label: "Base branch", values: [], dependsOn: { option: "worktree", value: true } },
  ],
  permissions: [choice("read-only", "Read only"), choice("workspace", "Workspace write"), choice("full", "Full access")],
  modes: null,
  operations: {
    launch: { available: true },
    stop: { available: true },
    reply: { available: true },
    attention: { available: true },
    images: { available: true },
    respond: { available: false, reason: "Approvals are answered in the Codex terminal." },
    send: { available: false },
    sessionRename: { available: true },
  },
};
/** Every count reported with a context window, then a harness that names no window, turns or time. */
const SAMPLE_USAGE: Usage[] = [
  { turns: 4, inputTokens: 38_140, cacheReadTokens: 361_330, cacheWriteTokens: 16_652, outputTokens: 12_480, reasoningTokens: 7_900, contextTokens: 95_120, contextWindow: 475_000, workingMs: 252_000, costUsd: 1.234 },
  { turns: 0, inputTokens: 120, cacheReadTokens: 0, cacheWriteTokens: 0, outputTokens: 70, contextTokens: 1_450, workingMs: 0, costUsd: null },
];

const SAMPLE_SESSION_DETAILS = [
  {
    harness: "T3",
    details: sessionDetails({
      facts: [
        { id: "provider", label: "Provider", value: "Codex" },
        { id: "model", label: "Model", value: "gpt-6.2-sol" },
        { id: "permission", label: "Runtime mode", value: "full-access" },
        { id: "mode", label: "Interaction mode", value: "default" },
        { id: "projectFolder", label: "Project folder", value: "/Users/user/workspace/app" },
        { id: "runs", label: "Runs", value: "3" },
        { id: "lastRun", label: "Last run took", value: "16m 4s" },
        { id: "pullRequest1", label: "Pull request", value: "acme/app#212 open", link: "https://github.com/acme/app/pull/212" },
      ],
      reported: { branch: "main" },
      choices: [{ id: "reasoningEffort", label: "Reasoning effort", value: "high" }],
    }),
  },
  {
    harness: "Claude Code",
    details: sessionDetails({
      facts: [
        { id: "model", label: "Model", value: "claude-opus-5-5" },
        { id: "effort", label: "Effort", value: "High" },
        { id: "permission", label: "Permissions", value: "Accept edits" },
        { id: "kind", label: "Session type", value: "Background" },
        { id: "continueIn", label: "Continue in", value: "Couldn't move to Claude Desktop: not installed", tone: "warn" },
      ],
      reported: { branch: "worktree-fix-empty-state", directory: "/home/user/src/zero/.claude/worktrees/fix-empty-state" },
    }),
  },
] satisfies { harness: string; details: SessionDetail[] }[];

const SAMPLE_CONFIG: ExecutionConfig = { model: "gpt-5", options: [{ id: "effort", value: "high" }, { id: "worktree", value: true }, { id: "baseRef", value: "main" }], permission: "workspace", mode: "" };

function HarnessFieldsDemo() {
  const [config, setConfig] = useState(SAMPLE_CONFIG);
  return <HarnessFields title="Harness · Codex" config={config} caps={SAMPLE_CAPS} onChange={setConfig} disabled={false} />;
}

/** A saved config whose model no longer declares its options: one alert names them (effort by another model's label), Remove clears them. */
function LeftoverOptionsDemo() {
  const [config, setConfig] = useState<ExecutionConfig>({ model: "gpt-5-mini", options: [{ id: "effort", value: "high" }, { id: "fastMode", value: false }], permission: "", mode: "" });
  return <HarnessFields title="Harness · Codex (saved options not offered)" config={config} caps={SAMPLE_CAPS} onChange={setConfig} disabled={false} />;
}

/** A fixed choice (the adapter decides, no "Harness default"): a note on one value, or that value unavailable with why. */
function continueInCaps(unavailable?: string): Capabilities {
  return {
    models: [{ id: "opus", label: "Opus", available: true, group: "", permissions: null, options: null }],
    options: [{
      id: "continueIn", kind: "choice", label: "Continue in", values: ["cli", "desktop"],
      valueLabels: { cli: "Claude Code CLI", desktop: "Claude Desktop" },
      valueNotes: { desktop: "Claude Code can't start a session in Claude Desktop. Stage starts it in the Claude Code CLI and moves it to Claude Desktop when the first turn ends. If Claude first asks a question or for permission, Stage has it end the turn and restate the ask; you answer in Claude Desktop." },
      default: unavailable === undefined ? "desktop" : "cli",
      fixed: true,
      ...(unavailable === undefined ? {} : { unavailableValues: { desktop: unavailable } }),
    }],
    permissions: [],
    modes: null,
    operations: { launch: { available: true } },
  };
}

function FixedOptionDemo({ title, unavailable }: { title: string; unavailable?: string }) {
  const [config, setConfig] = useState<ExecutionConfig>({ model: "", options: [], permission: "", mode: "" });
  return <HarnessFields title={title} config={config} caps={continueInCaps(unavailable)} onChange={setConfig} disabled={false} modelOnly />;
}
const BUSY_ERROR = new ApiError(409, "The turn has ended. Send a new message.", "session_busy");

/** One composer with its own draft, as task detail holds it. */
function ComposerDemo({ state, initial = "", unavailable = false, elsewhere, error, sent }: {
  state: string; initial?: string; unavailable?: boolean; elsewhere?: string; error?: unknown; sent?: Delivery;
}) {
  const [draft, setDraft] = useState(initial);
  const [receipt, setReceipt] = useState(sent === undefined ? undefined : { delivery: sent, at: FIXTURE_ACTIVITY.at });
  const operations = unavailable ? { steer: { available: false, reason: "This session cannot be steered." }, queue: { available: false, reason: "Queue messages in Hosted." } } : FIXTURE_DELIVERY;
  const refused = elsewhere === undefined ? undefined : { available: false, reason: elsewhere };
  const session = refused === undefined ? undefined : { send: refused, steer: refused, queue: refused };
  const delivery = composerDelivery(state, operations, { ready: true, count: 0 }, "Hosted", session);
  const away = session === undefined ? {} : {
    forward: <CopyButton text="hosted --app --resume 4f1c" label="Copy resume command" small />,
    destination: <a href="#composer" className={`${linkClass("rest")} inline-flex items-center gap-1`}>Session actions <IconArrowRight size={12} /></a>,
  };
  return <SessionComposer harness="Hosted" {...delivery} {...away} draft={draft} onDraft={setDraft} result={receipt === undefined ? { error } : { receipt }} onSend={(mode) => {
    setReceipt({ delivery: mode, at: new Date().toISOString() });
    setDraft("");
  }} />;
}

const SAMPLE_SESSION_ACTIONS: HarnessAction[] = [
  { id: "settle", label: "Settle in T3", target: "session", destructive: false, callers: ["user", "agent"], availability: { available: true },
    confirm: "T3 settles this session. If this connection infers acceptance from harness closure, Stage completes the task." },
  { id: "archive", label: "Archive in T3", target: "session", destructive: false, callers: ["user", "agent"], availability: { available: true },
    confirm: "T3 archives this session. Stage completes the task only when T3 settles it." },
];

const runSampleAction = (id: string): Promise<ActionResult> => new Promise((resolve) => {
  setTimeout(() => resolve({ message: id === "settle" ? "Settled in T3." : "Archived in T3." }), 600);
});

function SessionActionsDemo({ actions }: { actions: HarnessAction[] }) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button>Open in T3</Button>
      <Button>Stop</Button>
      <SessionToolbarActions actions={actions} run={runSampleAction} />
      <Button>Duplicate</Button>
      <Button>Edit</Button>
      <Button className="ml-auto">Archive</Button>
    </div>
  );
}

function Section({ title, meta, children }: { title: string; meta?: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2">
      <SectionHeading title={title} meta={meta} />
      {children}
    </section>
  );
}

function Swatch({ name }: { name: (typeof COLORS)[number] }) {
  return (
    <div className="flex items-center gap-2">
      <span className="size-6 shrink-0 border border-line" style={{ background: `var(--${name})` }} />
      <Meta>{name}</Meta>
    </div>
  );
}

function OverlayDemos() {
  const menu = useMenu();
  const popover = usePopover();
  const [removing, setRemoving] = useState(false);
  const [drawer, setDrawer] = useState(false);
  const [sort, setSort] = useState("Newest");
  return (
    <div className="flex flex-wrap items-start gap-3">
      <Button {...menu.triggerProps}>Menu</Button>
      <Menu menu={menu} label="Demo actions" className="w-52">
        <MenuItem onSelect={() => undefined}>Rename</MenuItem>
        <MenuItem onSelect={() => undefined} leading="task">
          Open with a leading kind
        </MenuItem>
        <MenuSeparator />
        <MenuItem onSelect={() => undefined} reason="Stop the running task first">
          Close tree
        </MenuItem>
        <MenuItem onSelect={() => undefined} danger>
          Delete
        </MenuItem>
        <MenuSeparator />
        <MenuGroup label="Sort">
          {["Newest", "Oldest", "Title"].map((label) => (
            <MenuItem key={label} checked={sort === label} onSelect={() => setSort(label)}>
              {label}
            </MenuItem>
          ))}
        </MenuGroup>
      </Menu>
      <div {...popover.wrapProps} className="relative">
        <Button {...popover.triggerProps}>Popover</Button>
        <PopoverPanel popover={popover} label="Demo popover" className="absolute top-full left-0 mt-1 w-72">
          <PanelHeader title="Servers" meta="2" />
          <RowList>
            <li>
              <RowButton selected>
                <Marker tone="ok" />
                <span className="font-mono text-meta">this computer</span>
              </RowButton>
            </li>
            <li>
              <RowButton>
                <Marker tone="idle" />
                <span className="font-mono text-meta">workstation</span>
              </RowButton>
            </li>
          </RowList>
        </PopoverPanel>
      </div>
      <Button onClick={() => setDrawer(true)}>Drawer</Button>
      {drawer ? (
        <Drawer title="Drawer" onClose={() => setDrawer(false)} footer={<Button variant="primary">Save</Button>}>
          <div className="flex flex-col items-start gap-3">
            <Muted>Drawer body. Esc closes; focus is trapped and restored.</Muted>
            <Button variant="danger" onClick={() => setRemoving(true)}>Disconnect</Button>
          </div>
        </Drawer>
      ) : null}
      {removing ? (
        <ConfirmDialog title="Disconnect Codex?" confirmLabel="Disconnect" onConfirm={() => setRemoving(false)} onCancel={() => setRemoving(false)}>
          <p>Tasks and history stay. Esc closes this and leaves the drawer open.</p>
        </ConfirmDialog>
      ) : null}
    </div>
  );
}

/** A fixed sample time for the gallery's relative-time demos. */
const SAMPLE_AT = "2026-01-01T09:00:00.000Z";

export function DevUiPage() {
  const [seg, setSeg] = useState<"open" | "closed" | "all">("open");
  const [combo, setCombo] = useState("b");
  const [longCombo, setLongCombo] = useState("14");
  const [confirming, setConfirming] = useState(false);
  const [folded, setFolded] = useState(false);
  const [checked, setChecked] = useState(true);
  const [radio, setRadio] = useState("a");
  const [way, setWay] = useState<"cli" | "mcp">("cli");

  return (
    <div className="flex flex-col gap-8 pb-12">
      <PageHeader title="UI primitives" meta="components/ui · tokens in index.css · DESIGN.md Primitives" />

      <Section title="Tokens" meta="color and type roles">
        <Panel>
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-5">
            {COLORS.map((c) => (
              <Swatch key={c} name={c} />
            ))}
          </div>
        </Panel>
        <Panel flush>
          <RowList>
            {TYPE_ROLES.map((r) => (
              <Row key={r} className="flex items-baseline gap-4">
                <Meta className="w-20 shrink-0">{r}</Meta>
                <span style={{ fontSize: `var(--fs-${r})` }}>The ink workbench</span>
              </Row>
            ))}
          </RowList>
        </Panel>
      </Section>

      <Section title="Buttons">
        <Panel>
          <div className="flex flex-col gap-3">
            <div className="flex flex-wrap items-center gap-2">
              <Button variant="primary">Primary</Button>
              <Button>Secondary</Button>
              <Button variant="ghost">Ghost</Button>
              <Button variant="danger">Delete</Button>
              <Button busy>Busy</Button>
              <Button disabled>Disabled</Button>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Button small variant="primary">
                Small primary
              </Button>
              <Button small>Small</Button>
              <Button small variant="ghost">
                Small ghost
              </Button>
              <IconButton label="New task" icon={IconPlus} variant="primary" />
              <IconButton label="Search" icon={IconSearch} variant="secondary" />
              <IconButton label="Close" icon={IconClose} />
              <IconButton label="Close" icon={IconClose} small />
              <IconButton label="Refresh" icon={IconRefresh} variant="secondary" busy />
              <AppIconButton href="#" label="Open in T3" icon={IconOpen} small />
              <TextButton className="text-ui">Text button</TextButton>
            </div>
            <div className="flex flex-wrap items-center gap-3">
              {BADGES.map(([count, tone]) => (
                <span key={`${count}-${tone}`} className="relative inline-flex">
                  <IconButton label={`Notifications, ${count} unread`} icon={IconBell} variant="secondary" />
                  <CornerBadge count={count} tone={tone} />
                </span>
              ))}
              {BADGES.map(([count, tone]) => (
                <span key={`icon-${count}-${tone}`} className="relative inline-flex">
                  <IconButton label={`Notifications, ${count} unread`} icon={IconBell} />
                  <CornerBadge count={count} tone={tone} anchor="icon" />
                </span>
              ))}
            </div>
          </div>
        </Panel>
      </Section>

      <Section title="Chips and markers">
        <Panel>
          <div className="flex flex-col gap-3">
            <div className="flex flex-wrap gap-2">
              {TONES.map((t) => (
                <Chip key={t} tone={t} dot>
                  {t}
                </Chip>
              ))}
            </div>
            <div className="flex flex-wrap items-start gap-x-4 gap-y-2">
              {TASK_STATUSES.map((status) => {
                const view = statusChipView(status);
                const detail = STATUS_DETAIL[status];
                return (
                  <div key={status} className="flex flex-col items-start gap-0.5">
                    <Chip tone={view.tone} dot live={isLive(status)} halted={isHalted(status)}>
                      {view.label}
                    </Chip>
                    <StatusTag tag={detail.tag ?? null} />
                    <OutcomeProvenance line={detail.provenance ?? null} />
                  </div>
                );
              })}
            </div>
            <div className="flex flex-wrap items-center gap-3">
              {TONES.map((t) => (
                <Marker key={t} tone={t} />
              ))}
              <Marker tone="run" live={isLive("running")} />
              <Marker tone="idle" halted={isHalted("paused")} />
              <StateText tone="ok">connected</StateText>
              <StateText tone="need">expired</StateText>
              <StateText tone="bad">unreachable</StateText>
              <Kbd>Ctrl K</Kbd>
            </div>
          </div>
        </Panel>
      </Section>

      <Section title="Forms">
        <Panel>
          <div className="grid gap-4 md:grid-cols-2">
            <Field label="Title" hint="Shown in lists and the palette.">
              {(id) => <Input id={id} placeholder="Name the task" />}
            </Field>
            <Field label="Model">
              {(id) => (
                <Combobox
                  id={id}
                  listLabel="Models"
                  value={combo}
                  onChange={setCombo}
                  options={[
                    { value: "a", label: "claude-opus-5-5" },
                    { value: "b", label: "claude-sonnet-5-5" },
                    { value: "c", label: "claude-haiku-5-5" },
                  ]}
                />
              )}
            </Field>
            <Field label="Workspace" hint="Over 8 options: a mouse types in the control, a finger gets a search field on the list.">
              {(id) => <Combobox id={id} listLabel="Workspaces" value={longCombo} onChange={setLongCombo} options={LONG_OPTIONS} />}
            </Field>
            <Field label="Prompt">{(id) => <Textarea id={id} rows={3} placeholder="What should the agent do?" />}</Field>
            <FieldGroup label="Inline" hint="In a meta line. A long list searches on the list.">
              <div>
                <Combobox inline="boxed" listLabel="Workspaces" aria-label="Workspace" value={longCombo} onChange={setLongCombo} options={LONG_OPTIONS} />
              </div>
            </FieldGroup>
            <FieldGroup label="View" hint="A labelled group around a Segmented control.">
              <div>
                <Segmented
                  label="View"
                  value={seg}
                  onChange={setSeg}
                  options={[
                    { value: "open", label: "Open" },
                    { value: "closed", label: "Closed" },
                    { value: "all", label: "All" },
                  ]}
                />
              </div>
            </FieldGroup>
            <FieldGroup label="Events">
              <ChoiceRow control={<Checkbox checked={checked} onChange={(e) => setChecked(e.currentTarget.checked)} />} detail="waits on you">
                Needs input
              </ChoiceRow>
              <ChoiceRow control={<Checkbox disabled />} detail="run finished">
                Done (disabled)
              </ChoiceRow>
            </FieldGroup>
            <FieldGroup label="Workspace">
              <ChoiceRow control={<Radio name="dev-ui-radio" checked={radio === "a"} onChange={() => setRadio("a")} />}>Project root</ChoiceRow>
              <ChoiceRow control={<Radio name="dev-ui-radio" checked={radio === "b"} onChange={() => setRadio("b")} />} detail="auto · same path">
                New worktree
              </ChoiceRow>
            </FieldGroup>
            <FieldGroup label="ChoiceList" hint="Ways to do one thing; the picked row opens its body.">
              <ChoiceList
                label="Method"
                value={way}
                onChange={setWay}
                options={[
                  { value: "cli", label: "CLI + skill", description: "Recommended. Agents learn the full workflow.", meta: "server · workers", body: <CommandBox command="npx skills add flexdinesh/stage -g" /> },
                  { value: "mcp", label: "MCP", description: "Stage tools in any MCP client.", meta: "any machine", body: <CommandBox command="stage setup --mcp" /> },
                ]}
              />
            </FieldGroup>
          </div>
        </Panel>
      </Section>

      <Section title="Feedback">
        <div className="flex flex-col gap-3">
          <Alert tone="need">Two tasks need your input.</Alert>
          <Alert tone="plain" actions={<Button small>Undo</Button>}>
            Saved.
          </Alert>
          <ErrorText error={new Error("T3 is not reachable. Check the connection in Settings.")} />
          <InlineError>launch failed: worktree path already exists</InlineError>
          <ConfirmInline confirmLabel="Resume" onConfirm={() => undefined} onCancel={() => undefined}>
            Resume as you? Future runs start on your access.
          </ConfirmInline>
          <div>
            <Button variant="danger" onClick={() => setConfirming(true)}>
              Delete
            </Button>
          </div>
          {confirming ? (
            <ConfirmDialog title="Delete this snippet?" subject={<span className="min-w-0 font-medium">review</span>} confirmLabel="Delete snippet" confirmIcon={IconTrash}
              onConfirm={() => setConfirming(false)} onCancel={() => setConfirming(false)}>
              <p>This can&apos;t be undone.</p>
            </ConfirmDialog>
          ) : null}
          <Panel title="Tasks" meta="0" flush>
            <EmptyState inset action={<Button small>New task</Button>}>
              No tasks in this project yet.
            </EmptyState>
          </Panel>
          <Muted>Muted paragraph text.</Muted>
          <Hint>Hint text under a control, in Geist.</Hint>
        </div>
      </Section>

      <Section title="Loading">
        <div className="grid gap-3 md:grid-cols-2">
          <Panel title="Rows" flush>
            <SkeletonRows />
          </Panel>
          <Panel title="Custom">
            <Skeleton label="Loading task">
              <div className="flex flex-col gap-2">
                <SkeletonBar className="h-4 w-2/3" />
                <SkeletonBar className="h-control-sm w-20" />
              </div>
            </Skeleton>
          </Panel>
        </div>
      </Section>

      <Section title="Lists and rows">
        <Panel title="Needs input" meta="2" tone="need" flush>
          <RowList>
            <Row className="flex flex-col gap-0.5">
              <span className="flex items-baseline gap-1.5 text-ui">
                <IdTag id={327} />
                <TextLink to="/tasks/327">Second adapter design doc</TextLink>
              </span>
              <MetaLine>
                {"T3"}
                {"Harness default"}
                <RelTime at={SAMPLE_AT} />
              </MetaLine>
            </Row>
            <Row>
              <span className="flex items-baseline gap-1.5 text-ui">
                <IdTag id={318} />
                <span>A plain display row in the need-framed panel</span>
              </span>
            </Row>
          </RowList>
        </Panel>
        <Panel title="Pick" flush>
          <RowList>
            <li>
              <RowButton selected>Selected row</RowButton>
            </li>
            <li>
              <RowButton>Row button</RowButton>
            </li>
            <li>
              <RowButton disabled>Disabled row</RowButton>
            </li>
          </RowList>
        </Panel>
      </Section>

      <Section title="Requests" meta="components/Requests.tsx · a session's approvals and questions">
        <Panel title="Requests" meta="3 pending" flush>
          <RequestCard request={SAMPLE_APPROVAL} target={harnessTarget("Claude Code")} onRespond={noop} />
          <RequestCard request={SAMPLE_ALWAYS} target={harnessTarget("Claude Code")} onRespond={noop} />
          <RequestCard request={SAMPLE_QUESTION} target={harnessTarget("Claude Code")} onRespond={noop} />
        </Panel>
        <Panel title="Completed" flush>
          <RequestCard request={SAMPLE_APPROVAL} target={harnessTarget("Claude Code")} outcome="answered" onRespond={noop} />
          <RequestCard request={{ ...SAMPLE_APPROVAL, id: "r4" }} target={harnessTarget("Claude Code")} outcome="expired" onRespond={noop} />
          <RequestCard request={{ ...SAMPLE_APPROVAL, id: "r5" }} target={harnessTarget("Claude Code")} busy onRespond={noop} />
        </Panel>
        <Panel title="Agent question" meta="agent-run task" flush>
          <RequestCard request={SAMPLE_AGENT_QUESTION} target={AGENT_TARGET} onRespond={noop} />
          <RequestCard request={{ ...SAMPLE_AGENT_QUESTION, id: "q8" }} target={AGENT_TARGET} outcome="answered" onRespond={noop} />
          <RequestCard request={{ ...SAMPLE_AGENT_QUESTION, id: "q9" }} target={AGENT_TARGET} outcome="expired" onRespond={noop} />
        </Panel>
        <ConversationPanel task={{ agentInbox: SAMPLE_AGENT_INBOX }} />
        <Panel title="Row answers" flush>
          <RowList>
            <Row className="flex flex-col gap-1">
              <span className="flex items-baseline gap-1.5 text-ui">
                <IdTag id={375} />
                <TextLink to="/tasks/375">Answer approvals and questions in Stage</TextLink>
              </span>
              <RowRequestLine action={rowRequestAction([SAMPLE_APPROVAL])} />
              <span className="flex flex-wrap gap-1.5">
                <RowRequestControls action={rowRequestAction([SAMPLE_APPROVAL])} taskId={375} onRespond={noop} />
              </span>
            </Row>
            <Row className="flex flex-col gap-1">
              <span className="flex items-baseline gap-1.5 text-ui">
                <IdTag id={376} />
                <TextLink to="/tasks/376">A question or several requests link to the task</TextLink>
              </span>
              <span className="flex flex-wrap gap-1.5">
                <RowRequestControls action={rowRequestAction([SAMPLE_QUESTION])} taskId={376} onRespond={noop} />
                <RowRequestControls action={rowRequestAction([SAMPLE_APPROVAL, SAMPLE_ALWAYS])} taskId={376} onRespond={noop} />
              </span>
            </Row>
          </RowList>
        </Panel>
      </Section>

      <Section title="Session details" meta="components/session/SessionDetails.tsx · facts each harness reports">
        {SAMPLE_SESSION_DETAILS.map(({ harness, details }) => (
          <Panel key={harness} title={`${harness} session`} flush><SessionDetails harness={harness} details={details} /></Panel>
        ))}
        {SAMPLE_USAGE.map((usage) => <UsagePanel key={usage.contextTokens} usage={usage} live />)}
      </Section>

      <Section title="Session composer" meta="components/session/SessionComposer.tsx">
        <ComposerDemo state="running" initial="Also verify the empty response." />
        <ComposerDemo state="done" sent="send" />
        <ComposerDemo state="running" unavailable />
        <ComposerDemo state="done" initial="Ship it once the checks pass." elsewhere="This session continues in Hosted App; reply there." />
        <ComposerDemo state="running" elsewhere="Moving to Hosted App. Reply there once it opens." />
        <ComposerDemo state="running" initial="Run the live test again." error={BUSY_ERROR} />
      </Section>

      <Section title="Session activity" meta="components/session/ActivitySection.tsx">
        <ActivitySection activity={FIXTURE_ACTIVITY} working harness="Hosted" href={null} />
        <ActivitySection activity={{ ...FIXTURE_ACTIVITY, items: [], plan: [], files: [], truncated: false }} harness="Hosted" href={null} />
        <ActivitySection activity={undefined} offline harness="Hosted" href={null} />
        <ActivitySection activity={undefined} error={new Error("The activity read timed out.")} harness="Hosted" href={null} />
      </Section>

      <Section title="Session actions" meta="components/SessionToolbarActions.tsx · declared, beside Open and Stop">
        <SessionActionsDemo actions={SAMPLE_SESSION_ACTIONS} />
        <SessionActionsDemo actions={SAMPLE_SESSION_ACTIONS.map((a) => a.id === "settle"
          ? { ...a, availability: { available: false, reason: "Already settled in T3." } } : a)} />
      </Section>

      <Section title="Harness" meta="read from capabilities · never by harness">
        <HarnessFieldsDemo />
        <LeftoverOptionsDemo />
        <FixedOptionDemo title="Harness · Claude Code (Desktop ready)" />
        <FixedOptionDemo title="Harness · Claude Code (no Desktop)" unavailable="Not installed where Claude Code runs." />
        <Panel title="Capabilities" meta="declared by Codex" flush>
          <CapabilityList operations={SAMPLE_CAPS.operations} name="Codex" />
        </Panel>
        <Panel title="Capabilities" meta="declared by Codex" flush>
          <CapabilityList operations={{}} name="Codex" />
        </Panel>
        <Panel title="Codex session">
          <LaunchMeta parts={launchParts(SAMPLE_CONFIG, SAMPLE_CAPS)} />
        </Panel>
        <Panel title="Machine icons" meta="components/MachineLabel.tsx · system or form factor by color">
          <div className="grid grid-cols-[repeat(auto-fill,minmax(7rem,1fr))] gap-2 font-mono text-meta text-fg">
            {MACHINE_ICONS.flat().flatMap((icon) => MACHINE_COLORS.flatMap((color) => color === "auto" ? [] : [
              <MachineName key={`${icon}:${color}`} name={icon === "auto" ? "unknown" : icon} look={{ color, icon: icon === "auto" ? null : icon }} />,
            ]))}
          </div>
        </Panel>
        <Panel title="Machine load" meta="components/LoadHistory.tsx · a day, its strip, the first hours">
          <div className="grid gap-5 md:grid-cols-2">
            <LoadCharts slots={DEMO_LOAD} range="24h" cpuNow="61% of 14 cores" memoryNow="36.8 GB of 38 GB" runsNow="4 now" />
            <LoadCharts slots={DEMO_LOAD_NEW} range="24h" cpuNow="61% of 14 cores" memoryNow="36.8 GB of 38 GB" runsNow="4 now" />
            <LoadStrip slots={DEMO_LOAD} />
          </div>
        </Panel>
        <Panel title="Run line" meta="components/TaskRunLine.tsx · task rows, tree view rows">
          <div className="flex flex-col gap-2 font-mono text-meta text-muted">
            <RunLine harness="hosted" connection={null} machine={{ id: 2, label: "devbox", kind: "remote", color: "copper", icon: "arch" }} run={runSummary(SAMPLE_CONFIG, SAMPLE_CAPS)} />
            <RunLine harness="hosted" connection={null} run={runSummary(SAMPLE_CONFIG, SAMPLE_CAPS)} />
            <RunLine harness="hosted" connection={null} run={runSummary(null, SAMPLE_CAPS)} />
            <RunLine harness="hosted" connection="worker" run={runSummary({ ...SAMPLE_CONFIG, model: "gpt-5-mini", options: [] }, SAMPLE_CAPS)} />
            <RunLine harness={null} connection={null} run={runSummary(null, undefined)} />
          </div>
        </Panel>
      </Section>

      <Section title="Layout">
        <Panel title="Panel" meta="meta" actions={<Button small variant="ghost">Action</Button>}>
          <div className="flex flex-col gap-3">
            <SubHeading title="Sub heading" meta="1" />
            <Details>
              <Detail label="Model">claude-opus-5-5</Detail>
              <Detail label="Branch">main</Detail>
            </Details>
            <DisclosureButton open={!folded} onClick={() => setFolded((f) => !f)} className="font-mono text-meta text-muted hover:text-fg">
              21 quiet projects
            </DisclosureButton>
            {folded ? null : <Muted>Folded content.</Muted>}
          </div>
        </Panel>
        <Panel title="Collapsed" collapsed>
          {null}
        </Panel>
      </Section>

      <Section title="Text">
        <Panel>
          <div className="flex flex-col gap-2 text-small">
            <Meta>app · claude-opus-5-5 · 14m ago</Meta>
            <MetaLine>
              {"completed 3h ago"}
              {"ran 35m"}
              {""}
              <TextLink to="/trees" variant="rest">
                Tool roadmap
              </TextLink>
            </MetaLine>
            <span>
              <TextLink to="/tasks">Hover link</TextLink> · <TextLink to="/tasks" variant="rest">Resting link</TextLink> ·{" "}
              <TextLink to="/tasks" variant="muted">
                Muted link
              </TextLink>{" "}
              · <ExternalLink href="https://example.com">External</ExternalLink>
            </span>
            <span>
              <Highlight text="search_sessions tool" range={{ start: 7, end: 15 }} />
            </span>
          </div>
        </Panel>
      </Section>

      <Section title="Copy">
        <Panel>
          <div className="flex flex-col gap-3">
            <div>
              <CopyButton text="stage worker" label="Copy" />
            </div>
            <CommandBox command="t3 pair" />
            <CommandTabs
              label="Install"
              tabs={[
                { id: "npm", label: "npm", command: "npm install stage" },
                { id: "pnpm", label: "pnpm", command: "pnpm add stage" },
                { id: "bun", label: "bun", command: "bun add stage" },
              ]}
            />
          </div>
        </Panel>
        <Panel title="Resume command" meta="components/SessionAction.tsx · a waiting row's terminal handoff" flush>
          <RowList>
            <Row className="flex flex-col gap-1">
              <span className="text-body font-medium">shop</span>
              <ResumeCommand command="claude attach 6f9a6b10" connectionId={null} />
            </Row>
            <Row className="flex flex-col gap-1">
              <span className="text-body font-medium">Codex asks for MCP access</span>
              <ResumeCommand command="cd /home/dev/workspace/projects/shop-web && codex resume 019a7f3c-2b1d-7e4f-9a8b-0c1d2e3f4a5b" connectionId={null} />
            </Row>
          </RowList>
        </Panel>
      </Section>

      <Section title="Teams v1 · results and private sessions" meta="components/Result.tsx · session/SessionView.tsx · MachineRuns.tsx · Sharing.tsx">
        <TeamsResultDemos />
      </Section>

      <Section title="Overlays">
        <Panel>
          <OverlayDemos />
        </Panel>
        <div className="border border-line">
          <KeyHints
            hints={[
              ["↑↓", "move"],
              ["↵", "select"],
              ["Esc", "close"],
            ]}
          >
            trailing status
          </KeyHints>
        </div>
      </Section>
    </div>
  );
}

const DEMO_RESULT: PublishedResult = {
  summary: "Shipped the **team inbox** API.\n\n- Scoped entries by team\n- Added receipts",
  source: "report",
  publishedAt: new Date(Date.now() - 25 * 60_000).toISOString(),
};
const DEMO_PR_ONLY: PublishedResult = { prUrl: "https://github.com/example/stage/pull/9", source: "observation", publishedAt: DEMO_RESULT.publishedAt };
const DEMO_LOAD_WINDOW = loadWindow("24h", Date.now());
/** A working day with a sampling gap; memory climbs with it. */
const DEMO_LOAD = loadSlots(DEMO_LOAD_WINDOW, Array.from({ length: DEMO_LOAD_WINDOW.count }, (_, i) => {
  const at = new Date(DEMO_LOAD_WINDOW.from + i * DEMO_LOAD_WINDOW.step * 60_000);
  const day = Math.max(0, Math.sin(((at.getHours() + at.getMinutes() / 60 - 7) / 14) * Math.PI));
  const cpu = 10 + 86 * day + 3 * Math.sin(i * 1.7);
  return { at: at.toISOString(), cpuPercent: cpu, cpuPeak: Math.min(100, cpu + 12), memoryPercent: 38 + 58 * day, memoryPeak: 39 + 59 * day, runs: Math.round(6 * day) };
}).filter((_, i) => i < 10 || i > 12));
const DEMO_LOAD_NEW = DEMO_LOAD.map((s, i) => (i < 42 ? { ...s, cpu: null, cpuPeak: null, memory: null, memoryPeak: null } : s));
const DEMO_WORK: WorkDetails = {
  pullRequests: [
    { url: "https://github.com/example/stage/pull/447", state: "merged" },
    { url: "https://github.com/example/stage/pull/449", state: "closed" },
    { url: "https://github.com/example/design-system/pull/12", state: "draft" },
    { url: "https://github.com/example/stage/pull/450", state: "open" },
  ],
  branch: "feat/team-inbox-receipts-and-read-markers",
  commit: "d9ffa377c0ffee12",
  worktree: "/home/bob/workspace/stage.team-inbox",
  links: [{ label: "CI run", url: "https://ci.example/run/1" }, { label: "Design notes", url: "https://docs.example/inbox" }],
  updatedAt: DEMO_RESULT.publishedAt,
  updatedBy: "agent",
};
const DEMO_RUNS: MachineRun[] = [
  { handle: "run_demo_a", connectionId: 0, state: "running", startedAt: new Date(Date.now() - 12 * 60_000).toISOString(), stop: null,
    task: { id: 412, title: "Isolate notification receipts per team" }, initiator: { userId: 3, displayName: "Bob" } },
  { handle: "run_demo_b", connectionId: 0, state: "needs_input", startedAt: new Date(Date.now() - 3 * 60_000).toISOString(),
    stop: { state: "pending", requestedAt: null, updatedAt: null } },
  { handle: "run_demo_c", connectionId: 0, state: "running", startedAt: null, stop: { state: "failed", requestedAt: null, updatedAt: null, errorCode: "harness_error" } },
];
const DEMO_IMPACT: GrantImpact = {
  impactRevision: "demo", affectedRuns: 2, runs: [{ handle: "run_demo_a", connectionId: 0 }, { handle: "run_demo_b", connectionId: 0 }],
  accessLoss: { teamId: 1, machineId: 1, users: [3], connections: [], affectedRuns: 2, disposition: null },
};

/** Teams v1 fixtures (#908): the Result panel's states, the denied Session body, owner Active runs, the revoke run choice. */
function TeamsResultDemos() {
  const [runChoice, setRunChoice] = useState<RevocationDisposition | null>(null);
  const [changed, setChanged] = useState(false);
  const [removing, setRemoving] = useState(false);
  return (
    <div className="grid gap-3.5 lg:grid-cols-[minmax(0,1fr)_340px]">
      <div className="flex min-w-0 flex-col gap-3.5">
        <ResultPanel result={DEMO_RESULT} />
        <ResultPanel result={DEMO_PR_ONLY} />
        <WorkPanel task={{ id: 412, work: DEMO_WORK }} />
        <WorkPanel task={{ id: 412 }} />
        <ResultPanel result={undefined} />
        <ResultPanel result={undefined} error={new ApiError(503, "Stage is unavailable right now.")} onRetry={() => undefined} />
        <Alert tone="need">T3 needs input. {WAITING_ELSEWHERE}</Alert>
        <PrivateSessionNotice taskId={412} />
        <section aria-label="Owner machine" className="min-w-0 border border-line bg-surface">
          <div className="border-b border-line bg-panel px-3 py-2"><h2 className="text-body font-semibold">studio</h2></div>
          <ActiveRunsView machineId={0} runs={DEMO_RUNS} />
        </section>
        <div><Button small variant="ghost" onClick={() => setRemoving(true)}>Remove access</Button></div>
        {removing ? (
          <ConfirmDialog title="Remove Bob's access to studio?" confirmLabel="Remove access" disabled={runChoice === null} onConfirm={() => setChanged(true)}
            onCancel={() => {
              setRemoving(false);
              setRunChoice(null);
            }}>
            <p>Bob loses use of its connections, except any shared with them directly.</p>
            <RunChoice impact={DEMO_IMPACT} changed={changed} connectionName={() => "Codex"} choice={runChoice} disabled={false} onChoose={setRunChoice} />
          </ConfirmDialog>
        ) : null}
      </div>
      <Panel title="Task #412" flush>
        <div className="flex min-w-0 flex-col gap-2 px-3 py-row">
          <SubHeading title="Result" />
          <ResultSection result={DEMO_RESULT} />
        </div>
        <div className="flex min-w-0 flex-col gap-2 border-t border-line px-3 py-row"><WorkSection task={{ id: 412, work: DEMO_WORK }} /></div>
      </Panel>
    </div>
  );
}

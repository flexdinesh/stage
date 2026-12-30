import { PreviousConnections, useTargetConnection } from "../components/ConnectionRows.tsx";
import { useConnectionAvailability } from "../components/LaunchGate.tsx";
import { connectionSettingsPath } from "../lib/connectionAvailability.ts";
// Settings: three tabs, each its own route (lib/settings.ts). General: user, theme, Info.
// Connections: machines and their harness connections (components/Machines.tsx), each with its new-task defaults.
// Notifications: events and this device's delivery.
import { useIsMutating, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useState } from "react";
import { useSearchParams } from "react-router";
import { useApi, usePlatform } from "../platform/context.tsx";
import { invalidateWork, keys, useHarnesses, useMachines, useMe, usePreferences, useUpdateMachines } from "../api/queries.ts";
import { type NotificationEvent, type Preferences } from "../api/types.ts";
import { harnessStatusKeys } from "../harnesses/index.ts";
import { AgentsPanel } from "../components/AgentsPanel.tsx";
import { AppIconCard } from "../components/AppIcon.tsx";
import { InfoPanel } from "../components/InfoPanel.tsx";
import { EnrollmentKeysPanel } from "../components/EnrollmentKeys.tsx";
import { AddMachineDrawer, MachinePanels, useMachineFold } from "../components/Machines.tsx";
import { useStatusAlert } from "../components/StatusRow.tsx";
import { ServersCard } from "../components/Servers.tsx";
import {
  Alert,
  Button,
  Checkbox,
  ChoiceRow,
  FieldGroup,
  Chip,
  ErrorText,
  ExternalButton,
  Marker,
  MetaLine,
  Muted,
  PageHeader,
  Panel,
  QueryState,
  Row,
  RowList,
  Segmented,
  SkeletonLine,
  SubHeading,
  TabNav,
  TextLink,
  type ChipTone,
  PhoneActionBar,
} from "../components/ui.tsx";
import { HTTPS_DOCS_URL, teamPushIntro, type PushState } from "../lib/push.ts";
import { NOTIFICATION_EVENT_GROUPS, NOTIFICATION_EVENTS, notificationEventTone } from "../lib/notification-events.ts";
import type { NotificationDelivery } from "../platform/index.ts";
import { connectedRows, connectionRows } from "../lib/connectionRows.ts";
import { rowUpdateAction } from "../lib/machines.ts";
import { ownsMachine } from "../lib/sharing.ts";
import { settingsTabs, settingsTabLabel, type SettingsTab } from "../lib/settings.ts";
import { THEMES, useTheme } from "../lib/theme.ts";
import { dateTime, shortDate } from "../lib/format.ts";
import { AccountSettings } from "../components/access/AccountSettings.tsx";
import { useAccountOnly, useActiveTeam, useSharedAccount } from "../components/access/SessionContext.ts";
import { NotFoundPage } from "./NotFoundPage.tsx";

/** The acting user for a personal server. */
function UserCard() {
  const me = useMe();
  return (
    <Panel title="User" meta="no sign-in">
      <QueryState isPending={me.isPending} error={me.error} hasData={me.data !== undefined}>
        {me.data === undefined ? null : (
          <div className="flex flex-col gap-3">
            <div className="min-w-0">
              <p className="truncate text-small font-medium text-fg">{me.data.displayName}</p>
              <MetaLine>
                <span>
                  user #<span className="tabular">{me.data.id}</span>
                </span>
                <span>since {shortDate(me.data.createdAt)}</span>
              </MetaLine>
            </div>
            <Muted>This server uses personal access. Anyone who can reach it can operate the workspace.</Muted>
          </div>
        )}
      </QueryState>
    </Panel>
  );
}


const PUSH_CHIP: Record<PushState, { tone: ChipTone; label: string }> = {
  insecure: { tone: "plain", label: "needs https" },
  unsupported: { tone: "plain", label: "unsupported" },
  "ios-install": { tone: "plain", label: "install first" },
  blocked: { tone: "bad", label: "blocked" },
  off: { tone: "plain", label: "off" },
  on: { tone: "ok", label: "on" },
};

const NOTIFY_EVENTS_KEY = ["setNotifyEvents"];

/** The account filter applies on every device. Each toggle saves immediately and reverts on failure. */
function EventFilter() {
  const api = useApi();
  const qc = useQueryClient();
  const prefs = usePreferences();
  const pending = useIsMutating({ mutationKey: NOTIFY_EVENTS_KEY });
  const save = useMutation({
    mutationKey: NOTIFY_EVENTS_KEY,
    mutationFn: api.setNotifyEvents,
    onMutate: async (events) => {
      await qc.cancelQueries({ queryKey: keys.preferences });
      const previous = qc.getQueryData<Preferences>(keys.preferences);
      if (previous !== undefined) qc.setQueryData<Preferences>(keys.preferences, { ...previous, notifyEvents: events });
      return { previous };
    },
    onError: (_err, _events, ctx) => {
      if (ctx?.previous !== undefined) qc.setQueryData(keys.preferences, ctx.previous);
    },
    // Only the last of overlapping saves writes the server copy (earlier responses are stale).
    onSuccess: (p) => {
      if (qc.isMutating({ mutationKey: NOTIFY_EVENTS_KEY }) <= 1) qc.setQueryData(keys.preferences, p);
    },
  });
  const enabled = prefs.data?.notifyEvents ?? [];
  const shared = prefs.data?.sharedNotifications === true;
  const eventsId = useId();
  const personalCopy = enabled.length === 0
    ? "All events off. Nothing is recorded or pushed."
    : "Checked events push to every device and appear in the inbox. Unchecked events are dropped.";
  const toggle = (event: NotificationEvent, on: boolean) =>
    save.mutate(NOTIFICATION_EVENTS.filter((e) => (e === event ? on : enabled.includes(e))));
  return (
    <FieldGroup label="Events" meta={shared ? "your devices" : "all devices"} aria-busy={pending > 0}>
      <QueryState isPending={prefs.isPending} error={prefs.error} hasData={prefs.data !== undefined}>
        <Muted>
          {shared ? "Checked events arrive unread and can notify your devices. Unchecked events stay in history as read." : personalCopy}
        </Muted>
        {/* One ruled list per subject; each hint names what triggers the event. */}
        <div className="mt-1.5 flex flex-col gap-4">
          {NOTIFICATION_EVENT_GROUPS.map((group) => (
            <section key={group.title} aria-labelledby={`${eventsId}-${group.title}`} className="flex flex-col gap-1">
              <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5 px-3">
                <h4 id={`${eventsId}-${group.title}`} className="text-small font-medium text-fg">
                  {group.title}
                </h4>
                {group.note === undefined ? null : <span className="font-mono text-meta-sm text-muted">{group.note}</span>}
              </div>
              <RowList className="border-y border-line">
                {group.events.map(({ event, label, hint }) => (
                  <Row key={event} bare>
                    <ChoiceRow
                      inset
                      control={
                        <>
                          <Checkbox checked={enabled.includes(event)} onChange={(e) => toggle(event, e.target.checked)} />
                          <Marker tone={notificationEventTone(event)} />
                        </>
                      }
                    >
                      {/* The hint stacks under the label on phones, where it would not fit beside it. */}
                      <span className="flex flex-col md:flex-row md:items-baseline md:justify-between md:gap-3">
                        <span>{label}</span>
                        <span className="font-mono text-meta text-muted">{hint}</span>
                      </span>
                    </ChoiceRow>
                  </Row>
                ))}
              </RowList>
            </section>
          ))}
        </div>
      </QueryState>
      <ErrorText error={save.error} />
    </FieldGroup>
  );
}

/** The event filter always; this device's delivery only when the host has system notifications. */
function NotificationsCard() {
  const { notifications } = usePlatform();
  if (notifications === undefined) {
    return (
      <Panel title="Notifications">
        <EventFilter />
      </Panel>
    );
  }
  return <DeviceNotificationsCard notifications={notifications} />;
}

/** "This device" copy per delivery channel (absent channel = web-push). */
const DEVICE_COPY: Record<NonNullable<NotificationDelivery["channel"]>, { intro: string; unsupported: string; tested: string }> = {
  "web-push": {
    intro: "Web Push to this browser for the checked events.",
    unsupported: "This browser does not support Web Push notifications.",
    tested: "Test notification sent.",
  },
  native: {
    intro: "System notifications from the Stage app for the checked events, when Stage is not in front.",
    unsupported: "This system has no notification service Stage can use.",
    tested: "Test notification shown.",
  },
};

function DeviceNotificationsCard({ notifications }: { notifications: NotificationDelivery }) {
  const qc = useQueryClient();
  const channel = notifications.channel ?? "web-push";
  const copy = DEVICE_COPY[channel];
  const active = useActiveTeam();
  const intro = channel === "web-push" && notifications.team !== undefined && active !== null
    ? teamPushIntro(active.team.name, active.teams.length)
    : copy.intro;
  const canOpenSettings = notifications.openSystemSettings !== undefined;
  // Recheck permission and delivery on focus, including the current Web Push binding.
  const state = useQuery({ queryKey: keys.device.push, queryFn: () => notifications.state(), refetchInterval: false });
  const checkingBinding = channel === "web-push" && state.data === "on" && state.isFetching;
  const deviceState = channel === "web-push" && (state.isError || checkingBinding) ? undefined : state.data;
  const refresh = () => qc.invalidateQueries({ queryKey: keys.device.push });
  const enable = useMutation({ mutationFn: () => notifications.enable(), onSettled: refresh });
  const disable = useMutation({ mutationFn: () => notifications.disable(), onSettled: refresh });
  const test = useMutation({ mutationFn: () => notifications.test(), onSettled: refresh });
  // Resolves false when the host cannot open them; the hint then says where to go. Returning re-checks state on focus.
  const settings = useMutation({ mutationFn: async () => (await notifications.openSystemSettings?.()) ?? false });
  const busy = enable.isPending || disable.isPending || test.isPending || settings.isPending;
  const chip = deviceState === undefined ? null : PUSH_CHIP[deviceState];
  return (
    <Panel
      title="Notifications"
      {...(chip === null ? {} : { actions: <Chip tone={chip.tone} dot>{chip.label}</Chip> })}
    >
      <div className="flex flex-col gap-4">
        <EventFilter />
        <section className="flex flex-col gap-3 border-t border-line pt-4" aria-label="This device">
          <SubHeading title="This device" />
          <Muted>{intro}</Muted>
          <QueryState isPending={state.isPending || checkingBinding} error={state.error} hasData={deviceState !== undefined}>
            {deviceState === "insecure" ? (
              <Alert
                tone="plain"
                actions={
                  <ExternalButton href={HTTPS_DOCS_URL} small>
                    HTTPS setup
                  </ExternalButton>
                }
              >
                Push needs HTTPS, or http://localhost on this machine. This page is served over plain HTTP.
              </Alert>
            ) : null}
            {deviceState === "unsupported" ? <Muted>{copy.unsupported}</Muted> : null}
            {deviceState === "ios-install" ? (
              <Alert tone="plain">
                Add to Home Screen first: Share → Add to Home Screen, then open stage from the Home Screen.
              </Alert>
            ) : null}
            {deviceState === "blocked" && channel === "web-push" ? (
              <Alert tone="plain">Notifications are blocked for this site. Allow them in the browser or system settings, then reload.</Alert>
            ) : null}
            {deviceState === "blocked" && channel === "native" ? (
              <Alert
                tone="plain"
                actions={
                  <>
                    {canOpenSettings ? (
                      <Button small busy={settings.isPending} disabled={busy} onClick={() => settings.mutate()}>
                        Open System Settings
                      </Button>
                    ) : null}
                    <Button small busy={enable.isPending} disabled={busy} onClick={() => enable.mutate()}>
                      Try again
                    </Button>
                  </>
                }
              >
                Notifications from Stage are turned off in system settings. Allow them there, then try again.
              </Alert>
            ) : null}
            {deviceState === "off" ? (
              <div>
                <Button variant="primary" busy={enable.isPending} disabled={busy} onClick={() => enable.mutate()}>
                  Enable notifications
                </Button>
              </div>
            ) : null}
            {deviceState === "on" ? (
              <div className="flex flex-wrap gap-2">
                <Button variant="primary" busy={test.isPending} disabled={busy} onClick={() => test.mutate()}>
                  Send test
                </Button>
                <Button busy={disable.isPending} disabled={busy} onClick={() => disable.mutate()}>
                  Disable
                </Button>
                {channel === "native" && canOpenSettings ? (
                  <Button variant="ghost" busy={settings.isPending} disabled={busy} onClick={() => settings.mutate()}>
                    System settings
                  </Button>
                ) : null}
              </div>
            ) : null}
          </QueryState>
          {settings.data === false ? <Muted>Allow notifications for Stage in your desktop&apos;s settings.</Muted> : null}
          {test.isSuccess ? <Alert tone="plain">{copy.tested}</Alert> : null}
          <ErrorText error={enable.error ?? disable.error ?? test.error ?? settings.error} />
        </section>
      </div>
    </Panel>
  );
}

const THEME_OPTIONS = THEMES.map((t) => ({ value: t, label: t }));

function ThemeCard() {
  const { theme, setTheme } = useTheme();
  return (
    <Panel title="Theme">
      <div className="flex flex-wrap items-center gap-3">
        <Segmented label="Theme" options={THEME_OPTIONS} value={theme} onChange={setTheme} />
        <Muted>{theme === "system" ? "Follows the OS light/dark setting." : `Always ${theme}.`}</Muted>
      </div>
    </Panel>
  );
}

/**
 * Settings' title and tabs; each tab is its own route. The same on every tab, so the tab bar never moves: a tab's
 * details and actions go below it.
 */
function SettingsHeader({ tab }: { tab: SettingsTab }) {
  const alert = useStatusAlert();
  const shared = useSharedAccount();
  const items = settingsTabs(shared !== null).map((t) => ({
    to: t.to,
    label: t.label,
    end: t.tab === "general",
    ...(t.tab === "connections" && alert !== null ? { marker: <Marker tone={alert} /> } : {}),
  }));
  return (
    <>
      <PageHeader title="Settings" name={`${settingsTabLabel(tab)} · Settings`} tabs={{ label: "Settings", items }} />
      <TabNav label="Settings" items={items} className="mb-4 max-lg:hidden" />
    </>
  );
}

/** /settings: the user, appearance (theme, app identity), Info and Agents. New-task defaults live with each connection (Connections). */
export function SettingsGeneralPage() {
  const shared = useSharedAccount();
  return (
    <>
      <SettingsHeader tab="general" />
      <div className="panel-stack lg:max-w-[720px]">
        {shared === null ? <UserCard /> : null}
        <ThemeCard />
        <AppIconCard />
        <ServersCard />
        <InfoPanel />
        <AgentsPanel />
      </div>
    </>
  );
}

export function SettingsAccountPage() {
  const shared = useSharedAccount();
  const accountOnly = useAccountOnly();
  if (shared === null) return <NotFoundPage />;
  // Without a team the settings tabs (team work) stay closed: only the account.
  if (accountOnly) {
    return (
      <>
        <PageHeader title="Account" />
        <AccountSettings />
      </>
    );
  }
  return (
    <>
      <SettingsHeader tab="account" />
      <AccountSettings />
    </>
  );
}

/** /settings/connections: every machine with its harness connections; Sync now and Add machine. */
export function SettingsConnectionsPage() {
  const api = useApi();
  const qc = useQueryClient();
  const harnesses = useHarnesses();
  const { machines, data, isPending } = useMachines();
  const fold = useMachineFold();
  const [adding, setAdding] = useState(false);
  const sync = useMutation({
    mutationFn: api.sync,
    onSuccess: async () => {
      // Every harness's status: a sync may change what it reports (a harness's first full sync).
      const statuses = harnessStatusKeys(harnesses.descriptors.map((d) => d.kind)).map((queryKey) => qc.invalidateQueries({ queryKey }));
      await Promise.all([invalidateWork(qc), qc.invalidateQueries({ queryKey: keys.projects }), ...statuses]);
    },
  });
  const { broken: attention } = useConnectionAvailability();
  const updateAll = useUpdateMachines();
  // Retries stay one by one: that update already failed there.
  const updatable = machines.filter((m) => ownsMachine(m) && rowUpdateAction(m) === "update");
  const rows = machines.flatMap((m) => connectionRows(m, harnesses.connection));
  const connections = connectedRows(rows).length;
  const firstAttention = attention[0];
  // A link (a picker's Fix in Settings, the summary's attention count) outlines its row until the page is used.
  const targetId = useTargetConnection();
  const [, setParams] = useSearchParams();
  useEffect(() => {
    if (targetId === null) return;
    const clear = () => setParams((params) => {
      params.delete("connection");
      return params;
    }, { replace: true });
    window.addEventListener("pointerdown", clear, { once: true });
    window.addEventListener("keydown", clear, { once: true });
    return () => {
      window.removeEventListener("pointerdown", clear);
      window.removeEventListener("keydown", clear);
    };
  }, [targetId, setParams]);
  // A failed read shows its error in place of the panels below.
  const summary = data === undefined ? (isPending ? <SkeletonLine className="w-64" /> : null) : (
    <>
      {count(machines.length, "machine")} · {count(connections, "connection")}
      {firstAttention === undefined ? null : (
        <>
          {" · "}
          <TextLink to={connectionSettingsPath(firstAttention)} variant="rest" className="text-need-fg">
            {attention.length} {attention.length === 1 ? "needs" : "need"} attention
          </TextLink>
        </>
      )}
      <span className="whitespace-nowrap max-md:hidden"> · synced every 5 min</span>
    </>
  );
  return (
    <>
      <SettingsHeader tab="connections" />
      <div className="flex flex-col gap-3.5">
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
          <p className="min-w-0 font-mono text-detail text-muted">{summary}</p>
          <div className="flex flex-wrap items-center gap-2">
            {updatable.length > 1 || updateAll.isPending ? (
              <Button small className="hit-y" busy={updateAll.isPending} onClick={() => updateAll.mutate(updatable.map((m) => m.id))}
                title={`Update ${updatable.map((m) => m.label).join(", ")}. Running sessions keep going.`}>
                Update {updatable.length} workers
              </Button>
            ) : null}
            {fold.foldable ? (
              <Button small variant="ghost" className="max-md:-mr-2 max-md:h-11" onClick={fold.toggleAll}>{fold.allOpen ? "Collapse all" : "Expand all"}</Button>
            ) : null}
            <PhoneActionBar>
              <Button busy={sync.isPending} onClick={() => sync.mutate()} title="Refresh workspace inventory and tracked sessions (also every 5 minutes)">
                Sync now
              </Button>
              <Button variant="primary" onClick={() => setAdding(true)}>
                Add machine
              </Button>
            </PhoneActionBar>
          </div>
        </div>
        {sync.data === undefined ? null : (
          <Alert tone="plain">
            Synced <span className="tabular font-mono">{sync.data.projects}</span> projects,{" "}
            <span className="tabular font-mono">{sync.data.sessions}</span> sessions at <span className="font-mono">{dateTime(sync.data.finishedAt)}</span>.
            {sync.data.unavailableConnections?.map((id) => <p key={id}>{harnesses.name(id)} could not finish syncing. Check its connection below.</p>)}
          </Alert>
        )}
        <ErrorText error={sync.error} />
        {updateAll.data === undefined || updateAll.data.length === 0 ? null : (
          <Alert tone="bad">
            {updateAll.data.map((f) => <p key={f.id}>{machines.find((m) => m.id === f.id)?.label ?? `Machine ${f.id}`} did not update: {f.error}</p>)}
          </Alert>
        )}
        <MachinePanels fold={fold} />
        <PreviousConnections machines={machines} />
        <EnrollmentKeysPanel />
      </div>
      {adding ? <AddMachineDrawer onClose={() => setAdding(false)} /> : null}
    </>
  );
}

/** /settings/notifications: the global event filter and this device's delivery. */
export function SettingsNotificationsPage() {
  return (
    <>
      <SettingsHeader tab="notifications" />
      <div className="panel-stack lg:max-w-[720px]">
        <NotificationsCard />
      </div>
    </>
  );
}

const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? "" : "s"}`;

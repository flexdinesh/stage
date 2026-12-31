// Service worker: shows Web Push notifications (docs/api.md "Push payload") and opens their url on click.
// While an app window is focused (Chromium only) the in-app toast replaces the system notification.
// Teams v1 (#903): a redeemed payload names its team; focus suppression, clearing, badges and clicks stay in that
// team, and a device moved to another team discards the old team's in-flight deliveries.
// No offline caching. Built as a standalone entry at /sw.js; must import nothing.

// tsconfig.sw.json forces module detection, so this shadows the lib's global `self` without an export.
declare const self: ServiceWorkerGlobalScope;

const ICON = "/icons/icon-192.png";
/** Monochrome silhouette: Android masks the badge, so the full-color icon would read as a white square. */
const BADGE = "/icons/badge-96.png";

/** How loudly to alert (docs/api.md "Push payload"). null (an older server) alerts like `normal`. */
type Tier = "loud" | "normal" | "quiet";

interface Payload {
  title: string;
  body: string;
  url: string;
  tag: string | null;
  badge: number | null;
  timestamp: number | null;
  tier: Tier | null;
  /** Teams v1: the team the push belongs to (its url carries `/t/<team>`); null on personal and pre-Teams servers. */
  team: number | null;
  /** The one project the event is about; null for several, none or an older server. */
  project: number | null;
}

interface DeliveryRef {
  binding: string;
  eventId: number;
}

const FALLBACK: Payload = { title: "stage", body: "Something changed. Open stage to see it.", url: "/", tag: null, badge: null, timestamp: null, tier: null, team: null, project: null };
const PRIVATE_REQUEST: RequestInit = { credentials: "same-origin", cache: "no-store", redirect: "error" };
let sessionGeneration = 0;
/** The team this device last bound push to (the app tells the worker); null when unknown. */
let boundTeam: number | null = null;

/** A positive database id (a team, a project). */
function rowId(raw: unknown): number | null {
  return typeof raw === "number" && Number.isSafeInteger(raw) && raw > 0 ? raw : null;
}

/** The team of an app path (`/t/<team>/...`); null for an unscoped path. */
function pathTeam(path: string): number | null {
  const match = /^\/t\/([1-9][0-9]{0,15})(?=\/|$|\?|#)/.exec(path);
  return match === null ? null : Number(match[1]);
}

/** The team of a window client's location. */
function windowTeam(client: { url: string }): number | null {
  try {
    return pathTeam(new URL(client.url).pathname);
  } catch {
    return null;
  }
}

/** Same-origin path for `raw`. Never return a scheme-relative URL. */
function safeUrl(raw: unknown): string | null {
  if (typeof raw !== "string") return null;
  try {
    const url = new URL(raw, self.location.origin);
    if (url.origin !== self.location.origin || !url.pathname.startsWith("/") || url.pathname.startsWith("//")) return null;
    return `${url.pathname}${url.search}${url.hash}`;
  } catch {
    return null;
  }
}

function parsePayload(raw: unknown, shared: boolean): Payload | null {
  if (typeof raw !== "object" || raw === null) return null;
  const { title, body, url, tag, badge, timestamp, tier, teamId: team, projectId }: Record<string, unknown> = Object.fromEntries(Object.entries(raw));
  if (typeof title !== "string" || title === "") return null;
  const path = safeUrl(url);
  const count = typeof badge === "number" && Number.isFinite(badge) && badge >= 0 ? Math.floor(badge) : null;
  if (shared && (typeof body !== "string" || path === null || typeof tag !== "string" || !Number.isSafeInteger(badge) || count === null)) return null;
  return {
    title,
    body: typeof body === "string" ? body : "",
    url: path ?? "/",
    tag: typeof tag === "string" && tag !== "" ? tag : null,
    badge: count,
    timestamp: typeof timestamp === "number" && Number.isSafeInteger(timestamp) && timestamp > 0 ? timestamp : null,
    tier: tier === "loud" || tier === "normal" || tier === "quiet" ? tier : null,
    team: rowId(team),
    project: rowId(projectId),
  };
}

// The DOM lib's NotificationOptions lacks renotify (a replaced, same-tag notification alerts again) and timestamp.
type ShowOptions = NotificationOptions & { renotify?: boolean; timestamp?: number };

/**
 * Options per tier: loud alerts again and stays on screen (desktop Chromium; others ignore it), normal alerts again,
 * quiet replaces silently. `renotify` needs a tag.
 */
function tierOptions(p: Payload): ShowOptions {
  const options: ShowOptions = {};
  if (p.tag !== null) {
    options.tag = p.tag;
    options.renotify = p.tier !== "quiet";
  }
  if (p.tier === "quiet") options.silent = true;
  if (p.tier === "loud") options.requireInteraction = true;
  if (p.timestamp !== null) options.timestamp = p.timestamp;
  return options;
}

function hasDeliveryRef(raw: unknown): raw is { binding?: unknown; eventId?: unknown } {
  return typeof raw === "object" && raw !== null && ("binding" in raw || "eventId" in raw);
}

function deliveryRef({ binding, eventId }: { binding?: unknown; eventId?: unknown }): DeliveryRef | null {
  if (typeof binding !== "string" || binding === "" || typeof eventId !== "number" || !Number.isSafeInteger(eventId) || eventId < 0) return null;
  return { binding, eventId };
}

async function isPersonal(): Promise<boolean> {
  try {
    const response = await fetch("/api/auth/status", PRIVATE_REQUEST);
    if (!response.ok) return false;
    const status: unknown = await response.json();
    return typeof status === "object" && status !== null && "mode" in status && status.mode === "personal";
  } catch {
    return false;
  }
}

async function redeem(ref: DeliveryRef, generation: number): Promise<Payload | null> {
  try {
    const response = await fetch("/api/push/delivery", {
      ...PRIVATE_REQUEST,
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(ref),
    });
    if (response.status === 401 && generation === sessionGeneration) await clearNotificationSession();
    const payload = response.status === 200 ? parsePayload(await response.json(), true) : null;
    // A delivery for a team this device no longer binds to is stale: never shown, never counted.
    if (payload === null || payload.team !== null && boundTeam !== null && payload.team !== boundTeam) return null;
    if (payload.team !== null && payload.url !== "/" && pathTeam(payload.url) !== payload.team) return null;
    return payload;
  } catch {
    return null;
  }
}

async function updateBadge(count: number | null): Promise<void> {
  if (count === null || !("setAppBadge" in self.navigator)) return;
  try {
    await (count > 0 ? self.navigator.setAppBadge(count) : self.navigator.clearAppBadge());
  } catch {
    // Badging is best effort.
  }
}

async function clearNotificationSession(): Promise<void> {
  sessionGeneration++;
  await Promise.all([updateBadge(0), closeAllShown()]);
}

async function closeAllShown(): Promise<void> {
  try {
    for (const notification of await self.registration.getNotifications()) notification.close();
  } catch {
    // Notifications may already be unavailable or closed.
  }
}

/** The team a shown notification belongs to (stored in its data); null when it has none. */
function shownTeam(n: Notification): number | null {
  const data: unknown = n.data;
  return typeof data === "object" && data !== null && "team" in data ? rowId(data.team) : null;
}

/**
 * The app moved this device's push to `team`: in-flight deliveries of the old binding are discarded, its alerts
 * closed and its badge cleared. Another team's tabs and the account's session are untouched.
 */
async function changeScope(team: number | null): Promise<void> {
  // Re-announcing the bound team changes nothing.
  if (team !== null && team === boundTeam) return;
  sessionGeneration++;
  boundTeam = team;
  try {
    for (const n of await self.registration.getNotifications()) if (shownTeam(n) !== team) n.close();
  } catch {
    // Best effort.
  }
  await updateBadge(0);
}

self.addEventListener("install", (event) => {
  event.waitUntil(self.skipWaiting());
});

self.addEventListener("activate", (event) => {
  event.waitUntil(self.clients.claim());
});

self.addEventListener("message", (event) => {
  const data: unknown = event.data;
  if (typeof data === "object" && data !== null && "type" in data && data.type === "notification-session-changed") {
    event.waitUntil(clearNotificationSession());
  }
  if (typeof data === "object" && data !== null && "type" in data && data.type === "notification-scope-changed") {
    event.waitUntil(changeScope("teamId" in data ? rowId(data.teamId) : null));
  }
});

/**
 * Chromium lets a push skip the notification while a window is focused. Safari
 * and Firefox may revoke the subscription for silent pushes, so they always show it.
 */
function maySkipNotification(): boolean {
  const ua = self.navigator.userAgent;
  return /Chrome\/|Chromium\/|Edg\//.test(ua) && !/Firefox\//.test(ua);
}

/** Windows a push of `team` belongs to: every window without Teams, else that team's windows only. */
function inTeam<T extends { url: string }>(windows: readonly T[], team: number | null): T[] {
  return team === null ? [...windows] : windows.filter((w) => windowTeam(w) === team);
}

/**
 * The project's icon as a data URL, for Android only: there `icon` is art beside the text, with the app named by the
 * badge and header. Elsewhere it is the alert's only Stage mark, so it stays Stage. Null (the Stage icon) when it is
 * missing or slow: a push must show promptly.
 */
async function projectIcon(p: Payload): Promise<string | null> {
  if (p.project === null || !/Android/.test(self.navigator.userAgent)) return null;
  try {
    const response = await fetch(`/api/projects/${p.project}/icon.png`, {
      ...PRIVATE_REQUEST,
      ...(p.team === null ? {} : { headers: { "Stage-Team-Id": String(p.team) } }),
      signal: AbortSignal.timeout(3000),
    });
    if (!response.ok || response.headers.get("Content-Type") !== "image/png") return null;
    const bytes = new Uint8Array(await response.arrayBuffer());
    return `data:image/png;base64,${btoa(Array.from(bytes, (b) => String.fromCharCode(b)).join(""))}`;
  } catch {
    return null;
  }
}

async function showPush(p: Payload, ref: DeliveryRef | null, generation: number): Promise<void> {
  const windows = inTeam(await self.clients.matchAll({ type: "window", includeUncontrolled: true }), p.team);
  if (generation !== sessionGeneration) return;
  // Client.postMessage takes no targetOrigin (same-origin clients only).
  // oxlint-disable-next-line unicorn/require-post-message-target-origin
  for (const w of windows) w.postMessage({ type: "push" });
  // Only a focused window of the push's own team shows its toast instead.
  const focused = windows.some((w) => w.focused && w.visibilityState === "visible");
  const tasks: Promise<void>[] = [updateBadge(p.badge)];
  if (!(focused && maySkipNotification())) {
    const icon = await projectIcon(p);
    const options: ShowOptions = {
      ...tierOptions(p),
      body: p.body,
      icon: icon ?? ICON,
      badge: BADGE,
      data: ref === null ? { url: p.url, tag: p.tag } : p.team === null ? { ...ref, tag: p.tag } : { ...ref, tag: p.tag, team: p.team },
    };
    tasks.push(showReplacing(p.title, options, p.tag, p.team, generation));
  }
  await Promise.all(tasks);
  // Only after showing: iOS revokes the subscription unless a push shows a notification promptly.
  if (generation === sessionGeneration) await closeViewed(generation, p.team);
}

/**
 * Cross-device clear (docs/api.md "Clear on view"): closes task/thread
 * notifications whose group has no unread entry, i.e. was viewed on any device.
 * Same rule as staleTags in the browser adapter. Best effort; WebKit ignores close() on
 * notifications younger than ~30s, so a later push or app open retries.
 */
async function closeViewed(generation: number, team: number | null): Promise<void> {
  try {
    // A team's unread tags only ever close that team's alerts.
    const shown = (await self.registration.getNotifications()).filter((n) => shownTeam(n) === team);
    if (shown.length === 0) return;
    const res = await fetch("/api/notifications/unread-tags", team === null ? PRIVATE_REQUEST : { ...PRIVATE_REQUEST, headers: { "Stage-Team-Id": String(team) } });
    if (res.status === 401 && generation === sessionGeneration) await clearNotificationSession();
    if (!res.ok || generation !== sessionGeneration) return;
    const raw: unknown = await res.json();
    if (generation !== sessionGeneration) return;
    if (typeof raw !== "object" || raw === null || !("tags" in raw) || !Array.isArray(raw.tags)) return;
    const unread = new Set(raw.tags.filter((t: unknown): t is string => typeof t === "string"));
    for (const n of shown) {
      const tag = tagOf(n);
      if (tag !== null && /^(task|tree|schedule|machine|session)-/.test(tag) && !unread.has(tag)) n.close();
    }
  } catch {
    // Offline or unsupported; the next sync retries.
  }
}

/** Tag of a notification: its own, else the copy in data (iOS drops tag). */
function tagOf(n: Notification): string | null {
  if (n.tag !== "") return n.tag;
  const data: unknown = n.data;
  if (typeof data !== "object" || data === null || !("tag" in data)) return null;
  return typeof data.tag === "string" ? data.tag : null;
}

/** iOS ignores tag replacement (WebKit bug 258922): close same-tag notifications first. */
async function showReplacing(title: string, options: NotificationOptions, tag: string | null, team: number | null, generation: number): Promise<void> {
  if (tag !== null) {
    try {
      const shown = await self.registration.getNotifications();
      if (generation !== sessionGeneration) return;
      for (const n of shown) if (tagOf(n) === tag && shownTeam(n) === team) n.close();
    } catch {
      // Best effort; tag replacement still applies where supported.
    }
  }
  if (generation === sessionGeneration) await self.registration.showNotification(title, options);
}

async function onPush(data: PushMessageData | null): Promise<void> {
  const generation = sessionGeneration;
  let raw: unknown = null;
  try {
    raw = data?.json();
  } catch {
    // Only a verified personal server may show a generic legacy notification.
  }
  let ref: DeliveryRef | null = null;
  if (hasDeliveryRef(raw)) {
    ref = deliveryRef(raw);
    if (ref === null) return;
  }
  const payload = ref === null
    ? (await isPersonal() ? parsePayload(raw, false) ?? FALLBACK : null)
    : await redeem(ref, generation);
  if (payload !== null && generation === sessionGeneration) await showPush(payload, ref, generation);
}

self.addEventListener("push", (event) => {
  event.waitUntil(onPush(event.data));
});

/** Where a click goes, and the team whose window may open it (null: any window, as before Teams). */
async function clickTarget(data: unknown, generation: number): Promise<{ url: string; team: number | null }> {
  if (hasDeliveryRef(data)) {
    const ref = deliveryRef(data);
    const stored = typeof data === "object" && data !== null && "team" in data ? rowId(data.team) : null;
    const payload = ref === null ? null : await redeem(ref, generation);
    // An unredeemable alert opens home, and still never in another team's window.
    return payload === null ? { url: "/", team: stored } : { url: payload.url, team: payload.team };
  }
  if (typeof data !== "object" || data === null || !("url" in data)) return { url: "/", team: null };
  return { url: await isPersonal() ? safeUrl(data.url) ?? "/" : "/", team: null };
}

async function openNotification(data: unknown): Promise<void> {
  const generation = sessionGeneration;
  const { url, team } = await clickTarget(data, generation);
  const windows = inTeam(await self.clients.matchAll({ type: "window", includeUncontrolled: true }), team);
  const existing = windows.find((c) => new URL(c.url).origin === self.location.origin);
  if (existing !== undefined) {
    const focused = await existing.focus();
    try {
      await focused.navigate(generation === sessionGeneration ? url : "/");
      return;
    } catch {
      // Not controlled by this worker; fall through to a new window.
    }
  }
  await self.clients.openWindow(generation === sessionGeneration ? url : "/");
}

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const data: unknown = event.notification.data;
  event.waitUntil(openNotification(data));
});

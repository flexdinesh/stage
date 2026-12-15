import { QueryClient } from "@tanstack/react-query";
import type { Platform, Subscription, Transport } from "../platform/index.ts";
import { SIDEBAR_WIDTH_KEY } from "./sidebarWidth.ts";
import { teamLink } from "./teamScope.ts";

// Device chrome preferences carry no account or team data.
const DEVICE_PREFERENCES = new Set(["stage-theme", SIDEBAR_WIDTH_KEY]);

/** The verified team a session is bound to for its whole life (Teams v1). */
export interface SessionTeam {
  id: number;
  /** A scoped request was refused with 403 team_forbidden: recheck the membership. */
  onDenied: () => void;
}

/** Routes whose path names the team (team administration): the header must be absent or equal, so it is left off. */
const PATH_TEAM = /^\/(?:admin\/)?teams(?:\/|$|\?)/;
/** The scoped GETs a browser issues without custom headers (native event streams, images, downloads). */
const QUERY_TEAM = /^\/(?:projects\/[^/?#]+\/events|notifications\/stream|attachments\/[^/?#]+)(?:$|\?)/;

/** Appends `key=value` to a URL that may already carry a query or fragment. */
export function withQuery(url: string, key: string, value: string): string {
  const hash = url.indexOf("#");
  const base = hash < 0 ? url : url.slice(0, hash);
  const fragment = hash < 0 ? "" : url.slice(hash);
  const pair = `${encodeURIComponent(key)}=${encodeURIComponent(value)}`;
  return `${base}${base.includes("?") ? "&" : "?"}${pair}${fragment}`;
}

async function errorCodeOf(response: Response): Promise<string | null> {
  const error: unknown = await response.clone().json().catch(() => null);
  return typeof error === "object" && error !== null && "code" in error && typeof error.code === "string" ? error.code : null;
}

/** Account and instance routes an account-only view may reach: none of them reads or honors a team. */
const ACCOUNT_ONLY = /^\/(?:auth\/|me(?:$|\?)|account(?:\/|$|\?)|admin\/(?:accounts|invitations|teams)(?:\/|$|\?)|teams(?:$|\?))/;

/**
 * One authenticated view owns all of its requests, streams, query data and private view preferences. `scope` binds
 * it to one verified team (Teams v1), or to account routes only while no team is selected; without it the view is
 * the pre-Teams one.
 */
export function createSharedSession(platform: Platform, onUnauthorized: () => void, recheck: () => void, scope?: SessionTeam | "account") {
  const team = typeof scope === "object" ? scope : undefined;
  const accountOnly = scope === "account";
  const abort = new AbortController();
  const streams = new Set<Subscription>();
  const preferences = new Map<string, string>();
  const client = new QueryClient({
    defaultOptions: {
      queries: {
        retry: (count, error) =>
          count < 3 && !(typeof error === "object" && error !== null && "status" in error &&
            (error.status === 401 || error.status === 403)),
      },
    },
  });
  const upstream = platform.transport;
  const teamId = team === undefined ? null : String(team.id);
  const transport: Transport = {
    async request(path, init) {
      abort.signal.throwIfAborted();
      if (accountOnly && !ACCOUNT_ONLY.test(path)) {
        return Response.json({ error: "Choose a team first.", code: "team_required" }, { status: 400 });
      }
      const signal = init.signal == null ? abort.signal : AbortSignal.any([abort.signal, init.signal]);
      const sent: RequestInit = { ...init, signal, cache: "no-store" };
      if (teamId !== null && !PATH_TEAM.test(path)) {
        const headers = new Headers(init.headers);
        headers.set("Stage-Team-Id", teamId);
        sent.headers = headers;
      }
      const response = await upstream.request(path, sent);
      abort.signal.throwIfAborted();
      if (response.status === 401 || response.status === 403 && path.startsWith("/admin/")) {
        const code = await errorCodeOf(response);
        abort.signal.throwIfAborted();
        if (code === "authentication_required" || code === "principal_forbidden") onUnauthorized();
      } else if (response.status === 403 && team !== undefined && !PATH_TEAM.test(path)) {
        const code = await errorCodeOf(response);
        abort.signal.throwIfAborted();
        if (code === "team_forbidden") team.onDenied();
      }
      return response;
    },
    assetUrl: (path) => {
      if (accountOnly) return "about:blank";
      const url = upstream.assetUrl(path);
      return teamId !== null && QUERY_TEAM.test(path) ? withQuery(url, "teamId", teamId) : url;
    },
    subscribe(path, handlers) {
      if (abort.signal.aborted || accountOnly) return { close() {} };
      const stream = upstream.subscribe(teamId !== null && QUERY_TEAM.test(path) ? withQuery(path, "teamId", teamId) : path, {
        open: () => {
          if (!abort.signal.aborted) handlers.open?.();
        },
        // A late event from a retired view never reaches the next one.
        events: Object.fromEntries(Object.entries(handlers.events).map(([name, handle]) => [name, (data: string) => {
          if (!abort.signal.aborted) handle(data);
        }])),
        error(closed) {
          if (abort.signal.aborted) return;
          if (closed) recheck();
          handlers.error?.(closed);
        },
      });
      const tracked = {
        close() {
          if (streams.delete(tracked)) stream.close();
        },
      };
      streams.add(tracked);
      return tracked;
    },
  };
  const notifications = team === undefined ? platform.notifications : platform.notifications?.forTeam?.(team.id, transport) ?? platform.notifications;
  const scoped: Platform = {
    ...platform,
    transport,
    // A retired view's late writes never reach the host badge (a newer view or team owns it).
    attention: {
      setNeedsInput(count) {
        if (!abort.signal.aborted) platform.attention.setNeedsInput(count);
      },
    },
    ...(notifications === undefined ? {} : { notifications }),
    links: team === undefined ? platform.links : { ...platform.links, stageLink: (path) => platform.links.stageLink(teamLink(team.id, path)) },
    storage: {
      get: (key) => DEVICE_PREFERENCES.has(key) ? platform.storage.get(key) : preferences.get(key) ?? null,
      set(key, value) {
        if (abort.signal.aborted) return;
        if (DEVICE_PREFERENCES.has(key)) platform.storage.set(key, value);
        else if (value === null) preferences.delete(key);
        else preferences.set(key, value);
      },
    },
  };
  /** Local teardown: this view's requests, streams, cache, preferences and badge. Other tabs and the host keep theirs. */
  function retire() {
    abort.abort();
    for (const stream of streams) stream.close();
    preferences.clear();
    client.clear();
    platform.attention.setNeedsInput(0);
  }
  return {
    platform: scoped,
    client,
    team: team?.id ?? null,
    retire,
    /** The identity changed: also clear host-wide private state (shown notifications, push session). */
    close() {
      retire();
      if (platform.sessionLifecycle !== undefined) platform.sessionLifecycle.clearPrivateState();
      else void platform.notifications?.closeShown();
    },
  };
}

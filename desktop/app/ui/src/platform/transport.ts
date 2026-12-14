import type { HostState, StreamHandlers, Subscription, Transport } from "@stage/app/platform";

/** Minimal EventSource surface the transport uses (the webview's, or a test fake). */
export interface EventSourceLike {
  readonly readyState: number;
  addEventListener(type: string, listener: (e: Event) => void): void;
  close(): void;
}

export interface TransportDeps {
  fetch: (input: string, init: RequestInit) => Promise<Response>;
  eventSource: (url: string) => EventSourceLike;
}

/** EventSource.CLOSED: the webview gave up (the server refused the stream). */
const CLOSED = 2;

const apiUrl = (path: string) => `/api${path}`;

/**
 * Relative `/api` on the page's own scheme (mygo://localhost): the app's bridge forwards it to the Stage
 * server's Unix socket (docs/adr/0001-desktop-shell.md, bridge B), so fetch, EventSource and `<img>` work as in
 * a browser. A dropped server aborts streams as network errors, so EventSource keeps retrying.
 */
export function desktopTransport(
  deps: TransportDeps = {
    fetch: (input, init) => fetch(input, init),
    eventSource: (url) => new EventSource(url),
  },
  current?: () => HostState,
  view: () => number = () => 0,
): Transport {
  return {
    // Each request, stream and asset URL carries the team view generation it was made in (Teams v1); the bridge
    // refuses scoped ones of any other view. None before a selection: personal and pre-Teams requests are unchanged.
    request(path, init) {
      const generation = view();
      if (generation === 0) return deps.fetch(apiUrl(path), init);
      const headers = new Headers(init.headers);
      headers.set("Stage-View", String(generation));
      return deps.fetch(apiUrl(path), { ...init, headers });
    },
    assetUrl(path) {
      const state = current?.();
      if (state === undefined) return apiUrl(path);
      const query = new URLSearchParams({ "stage-target": `${state.target.id}|${state.target.url}|${state.accountEpoch ?? 0}|${view()}` });
      return `${apiUrl(path)}${path.includes("?") ? "&" : "?"}${query.toString()}`;
    },
    subscribe(path: string, handlers: StreamHandlers): Subscription {
      const generation = view();
      const url = generation === 0 ? apiUrl(path) : `${apiUrl(path)}${path.includes("?") ? "&" : "?"}stage-view=${generation}`;
      const es = deps.eventSource(url);
      let closed = false;
      es.addEventListener("open", () => {
        if (!closed) handlers.open?.();
      });
      es.addEventListener("error", () => {
        if (!closed) handlers.error?.(es.readyState === CLOSED);
      });
      for (const [name, handle] of Object.entries(handlers.events)) {
        es.addEventListener(name, (e) => {
          if (closed || !(e instanceof MessageEvent) || typeof e.data !== "string") return;
          handle(e.data);
        });
      }
      return {
        close() {
          closed = true;
          es.close();
        },
      };
    },
  };
}

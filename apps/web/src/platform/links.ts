import type { Links } from "@stage/app/platform";

export interface LinksDeps {
  origin: () => string;
  hostname: () => string;
  open: (url: string) => void;
  assign: (url: string) => void;
}

/** A page opened at a loopback address is served by this machine (or a tunnel to it, which a browser can't tell). */
const isLoopback = (hostname: string) =>
  hostname === "localhost" || hostname.endsWith(".localhost") || hostname === "[::1]" || /^127(\.\d{1,3}){3}$/.test(hostname);

/** Copied links use the address this page was opened on; app links (t3code://) navigate in place so the OS hands them over. */
export function browserLinks(
  deps: LinksDeps = {
    origin: () => window.location.origin,
    hostname: () => window.location.hostname,
    open: (url) => void window.open(url, "_blank", "noopener,noreferrer"),
    assign: (url) => window.location.assign(url),
  },
): Links {
  return {
    onServerMachine: () => isLoopback(deps.hostname()),
    stageLink: (path) => deps.origin() + path,
    openExternal: (url) => deps.open(url),
    openApp: (url) => deps.assign(url),
  };
}

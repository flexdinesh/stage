// "Open in desktop app" on record pages, the toasts that answer it, and links that go to the app by themselves
// (DESIGN.md "Open in desktop app"). Logic: lib/desktopOpen.ts.
import { useQuery } from "@tanstack/react-query";
import { createContext, useContext, useEffect, useState, useSyncExternalStore, type ReactNode } from "react";
import { useLocation } from "react-router";
import { ApiError } from "../api/client.ts";
import { desktopOpener, isRecordPath, opensByItself, type DesktopOpenCard, type DesktopOpener } from "../lib/desktopOpen.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import { IconAppWindow } from "./icons.tsx";
import { Button, IconButton, Meta } from "./ui.tsx";

interface DesktopOpenValue {
  opener: DesktopOpener;
  /** This account used a desktop app with this server, or this browser opened one. */
  known: boolean;
}

const DesktopOpenContext = createContext<DesktopOpenValue | null>(null);

/** Shares one opener per view; without a desktop app to open (that app, phones) it provides none. */
export function DesktopOpenProvider({ children }: { children: ReactNode }) {
  const api = useApi();
  const { desktopApp, links, storage } = usePlatform();
  const [opener] = useState(() =>
    desktopOpener({
      storage,
      create: api.openInDesktop,
      opened: (code) =>
        api.desktopOpened(code).then(
          (r) => r.opened,
          (err: unknown) => {
            if (err instanceof ApiError && err.status === 404) return null;
            throw err;
          },
        ),
      openApp: links.openApp,
      wait: (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
    }),
  );
  const { stored } = useSyncExternalStore(opener.subscribe, opener.state, opener.state);
  const app = useQuery({ queryKey: ["desktop"], queryFn: api.desktop, enabled: desktopApp !== undefined, staleTime: 60_000, refetchInterval: false }).data;
  const recent = app?.recent;

  // The link this page was opened with, once it is known whether links go to the app.
  useEffect(() => {
    if (desktopApp === undefined || (stored === null && recent === undefined)) return;
    const path = desktopApp.takeArrival();
    if (path !== null && isRecordPath(path) && opensByItself(stored, recent === true)) void opener.open(path, true);
  }, [desktopApp, opener, stored, recent]);

  // A toast is about the page it opened from.
  const { pathname } = useLocation();
  useEffect(() => opener.visit(pathname), [opener, pathname]);

  const value = desktopApp === undefined ? null : { opener, known: app?.seen === true || stored === "on" };
  return <DesktopOpenContext.Provider value={value}>{children}</DesktopOpenContext.Provider>;
}

const idle = { stored: null, card: null, busy: false } as const;
const noChange = () => () => {};
const useOpenerState = (opener: DesktopOpener | undefined) =>
  useSyncExternalStore(opener?.subscribe ?? noChange, opener?.state ?? (() => idle), opener?.state ?? (() => idle));

/** Beside Copy link: opens this page in the desktop app. `url` is the page's copied link. */
export function OpenInAppButton({ url, name }: { url: string; name: string }) {
  const value = useContext(DesktopOpenContext);
  const { busy } = useOpenerState(value?.opener);
  if (value === null || !value.known) return null;
  return (
    <IconButton
      small
      label={`Open ${name} in desktop app`}
      title="Open in desktop app"
      icon={IconAppWindow}
      busy={busy}
      className="max-md:hidden"
      onClick={() => {
        const { pathname, search } = new URL(url);
        void value.opener.open(pathname + search, false);
      }}
    />
  );
}

const CARD: Record<DesktopOpenCard, { title: string; note: string | null }> = {
  first: { title: "Opened in the Stage app", note: "Links you open in this browser will go there too." },
  opened: { title: "Opened in the Stage app", note: null },
  missed: { title: "The app didn’t open", note: "You can keep working here." },
  kept: { title: "Links will stay in this browser", note: "Click the app button any time to switch." },
};

/** The toast after a link went to the app, or nothing. */
export function DesktopOpenCard() {
  const value = useContext(DesktopOpenContext);
  const { card } = useOpenerState(value?.opener);
  const { pathname, search } = useLocation();
  const { links } = usePlatform();
  if (value === null || card === null) return null;
  const { title, note } = CARD[card];
  const { opener } = value;
  return (
    <div role="group" aria-label="Stage app" className="toast-in pointer-events-auto flex flex-wrap items-center justify-between gap-x-2.5 gap-y-1.5 rounded-panel border border-line-strong bg-surface py-2 pr-2 pl-3">
      <div className="min-w-0">
        <p className="text-body font-medium">{title}</p>
        {note === null ? null : <Meta>{note}</Meta>}
      </div>
      {card === "kept" ? null : (
        <Button
          small
          className="ml-auto"
          onClick={() => {
            if (card !== "missed") {
              opener.keep();
              return;
            }
            const url = new URL(links.stageLink(pathname + search));
            void opener.open(url.pathname + url.search, false);
          }}
        >
          {card === "missed" ? "Try again" : "Keep in browser"}
        </Button>
      )}
    </div>
  );
}

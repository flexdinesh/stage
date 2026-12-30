// The one screen between opening Stage and its first real view. Every startup step (the desktop host connecting, the
// account check, opening a team, a router swap) renders it, so they read as one wait. index.html holds the same markup
// prerendered (packages/app/boot), which React replaces in place.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { RouterProvider, createMemoryRouter } from "react-router";
import { BOOT_KEY, bootKind, parseBoot, type BootKind } from "../../lib/boot.ts";
import { splitTeamPath } from "../../lib/teamScope.ts";
import { bootPlatform } from "../../platform/bootPlatform.ts";
import { PlatformProvider, usePlatform } from "../../platform/context.tsx";
import { homeRequestPending, workRoutes } from "../../router.tsx";
import { AccessFrame } from "../access/AccessScreens.tsx";
import { BrandFrame, DesktopAccessFrame } from "../access/BrandFrames.tsx";
import { Field, Panel, SkeletonBar, SkeletonReveal, pendingSince, useSkeletonJoin } from "../ui.tsx";
import { BootContext } from "./BootContext.ts";

/** A start this slow says what it waits for. */
const SLOW_MS = 2000;

/** The app itself as a skeleton: the real layout and pages over a platform that never answers. */
export function BootApp({ path, team, note, prerender = false }: { path: string; team: boolean; note: string | null; prerender?: boolean }) {
  const platform = usePlatform();
  const [app] = useState(() => ({
    platform: bootPlatform(platform),
    client: new QueryClient(),
    router: createMemoryRouter(workRoutes({ boot: true }), { initialEntries: [path] }),
  }));
  const boot = useMemo(() => ({ team, note, prerender }), [team, note, prerender]);
  return (
    <div inert aria-busy="true">
      <BootContext value={boot}>
        <PlatformProvider platform={app.platform}>
          <QueryClientProvider client={app.client}>
            <RouterProvider router={app.router} />
          </QueryClientProvider>
        </PlatformProvider>
      </BootContext>
    </div>
  );
}

const fieldBar = () => <SkeletonReveal className="block"><SkeletonBar className="h-control w-full" /></SkeletonReveal>;

/** The sign-in form before its server answers: labels in place, bars for what can be typed in. */
export function BootLogin({ desktop }: { desktop: boolean }) {
  const fields = (
    <>
      <Field label="Email">{fieldBar}</Field>
      <Field label="Password">{fieldBar}</Field>
    </>
  );
  if (desktop) {
    const line = <SkeletonReveal className="inline-block align-middle"><SkeletonBar className="h-3 w-24" /></SkeletonReveal>;
    return (
      <DesktopAccessFrame title="Sign in to Stage" meta={line} url={line}>
        <Panel>
          <div className="flex flex-col gap-3">
            {fields}
            <SkeletonReveal className="block"><SkeletonBar className="h-control w-20" /></SkeletonReveal>
          </div>
        </Panel>
      </DesktopAccessFrame>
    );
  }
  return (
    <AccessFrame title="Sign in to Stage">
      <div className="flex flex-col gap-3.5 rounded-panel border border-line bg-surface p-4">
        {fields}
        {fieldBar()}
      </div>
    </AccessFrame>
  );
}

/** The path the app opens at, as its layout sees it. */
const openingPath = () => (homeRequestPending() ? "/" : splitTeamPath(window.location.pathname).rest);

export function BootScreen({ kind, path: givenPath, waitingFor = "waiting for the server" }: {
  /** Known already (opening a team needs no guess); else how this device last settled. */
  kind?: BootKind;
  path?: string;
  /** The note a slow start shows. */
  waitingFor?: string;
}) {
  const { host, storage } = usePlatform();
  const [path] = useState(() => givenPath ?? openingPath());
  const [record] = useState(() => parseBoot(storage.get(BOOT_KEY)));
  useSkeletonJoin();
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    const now = performance.now();
    const timer = setTimeout(() => setSlow(true), Math.max(0, SLOW_MS - (now - pendingSince(now))));
    return () => clearTimeout(timer);
  }, []);
  const shown = kind ?? bootKind(record, path);
  const note = slow ? waitingFor : null;
  return (
    <>
      <p role="status" className="sr-only">{note === null ? "Opening Stage" : `Opening Stage, ${note}`}</p>
      {shown === "app" ? <BootApp path={path} team={record.team} note={note} />
        : shown === "login" ? <div inert aria-busy="true"><BootLogin desktop={host !== undefined} /></div>
        : <BrandFrame>{note === null ? null : <p className="font-mono text-detail text-muted"><span className="font-bold text-fg">{"//"}</span> {note}</p>}</BrandFrame>}
    </>
  );
}

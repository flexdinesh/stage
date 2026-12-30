import { useQuery } from "@tanstack/react-query";
import { useState, type FormEvent, type ReactNode } from "react";
import { ApiError } from "../api/client.ts";
import { BOOT_KEY, formatBoot } from "../lib/boot.ts";
import { useApi, usePlatform } from "../platform/context.tsx";
import type { HostState } from "../platform/index.ts";
import { DesktopAccessFrame } from "./access/BrandFrames.tsx";
import { BootScreen } from "./boot/BootScreen.tsx";
import { useBootRecord } from "./boot/useBootRecord.ts";
import { ServerSwitchButton } from "./Servers.tsx";
import { Button, ErrorText, ExternalButton, Field, Input, Muted, Panel } from "./ui.tsx";

export function DesktopAccessGate({ state, children }: { state: HostState; children: ReactNode }) {
  const api = useApi();
  const key = ["desktop-access", state.target.id, state.target.url, state.accountEpoch];
  const access = useQuery({ queryKey: [...key, "status"], queryFn: api.accessStatus, retry: false });
  const me = useQuery({
    queryKey: [...key, "me"],
    queryFn: api.me,
    enabled: access.data?.mode === "claimed",
    retry: false,
    staleTime: Infinity,
  });
  const signingIn = me.error instanceof ApiError && me.error.status === 401;
  if (me.data !== undefined && me.error === null) return children;

  const pending = access.data?.mode === "setup_pending";
  const url = access.data?.canonicalUrl;
  const addressMatches = state.target.kind === "local" || url === state.target.url;
  const addressMismatch = url !== undefined && !addressMatches;
  const error = access.error ?? (signingIn ? null : me.error);
  // Not known yet: the startup skeleton goes on.
  if (!pending && !addressMismatch && !signingIn && error === null) return <BootScreen />;
  const title = pending ? "Waiting for server setup"
    : addressMismatch ? "Use the server’s sign-in URL"
    : signingIn ? "Sign in to Stage" : "Couldn’t check account access";
  return (
    <DesktopAccessFrame title={title} meta={state.target.name} {...(url === undefined ? {} : { url })}>
      {signingIn && addressMatches ? <DesktopSignIn /> : null}
      {pending ? <Muted>Ask the server owner to finish setup using their link in a browser.</Muted> : null}
      {addressMismatch ? <Muted>Switch to another server, then update this server’s URL in Settings → General.</Muted> : null}
      <ErrorText error={error} />
      {error !== null || pending || addressMismatch ? (
        <div className="flex flex-wrap gap-2">
          {error !== null || pending ? (
            <Button busy={access.isFetching || me.isFetching} onClick={() => { void access.refetch(); if (access.data?.mode === "claimed") void me.refetch(); }}>Retry</Button>
          ) : null}
          {url !== undefined && (pending || addressMismatch) ? <ExternalButton href={url}>Open in browser</ExternalButton> : null}
        </div>
      ) : null}
      <ServerSwitchButton />
    </DesktopAccessFrame>
  );
}

function DesktopSignIn() {
  const api = useApi();
  const { storage } = usePlatform();
  useBootRecord("login");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const data = new FormData(form);
    const email = data.get("email");
    const password = data.get("password");
    if (typeof email !== "string" || typeof password !== "string") return;
    setBusy(true);
    setError(null);
    try {
      await api.desktopSignIn(email, password);
      storage.set(BOOT_KEY, formatBoot({ kind: "app" }));
      form.reset();
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Panel>
      <form className="flex flex-col gap-3" onSubmit={(event) => void submit(event)}>
        <Field label="Email">{(id) => <Input id={id} name="email" type="email" autoComplete="username" required autoFocus disabled={busy} />}</Field>
        <Field label="Password">{(id) => <Input id={id} name="password" type="password" autoComplete="current-password" required disabled={busy} />}</Field>
        <ErrorText error={error} />
        <div><Button type="submit" variant="primary" busy={busy}>Sign in</Button></div>
      </form>
    </Panel>
  );
}

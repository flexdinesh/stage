import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import { ApiError } from "../../api/client.ts";
import type { GrantInfo, GrantKind, TeamRole } from "../../api/types.ts";
import { LOGIN_PATH } from "../../lib/accessPaths.ts";
import { dateTime } from "../../lib/format.ts";
import { parseMembership } from "../../lib/teamScope.ts";
import { GRANT_GUIDANCE, grantFailure, inviteStage, linkTeam, TEAM_ROLE_LABEL, type RedeemMode } from "../../lib/invitation.ts";
import { useApi } from "../../platform/context.tsx";
import { Alert, Button, CommandBox, Detail, Details, Field, Input, Muted, PageHeader, SkeletonRows } from "../ui.tsx";
import { useAccess, useGrantHold, type HeldGrant } from "./SessionContext.ts";

export function AccessFrame({ title, children }: { title: string; children: ReactNode }) {
  useEffect(() => {
    document.title = `${title} · Stage`;
  }, [title]);
  return (
    <main className="mx-auto flex min-h-dvh w-full max-w-[432px] flex-col px-4 pt-[clamp(36px,14vh,144px)] pb-8 sm:px-6">
      <div className="mb-6 flex items-center gap-2 font-bold tracking-[-0.02em]">
        <svg width={16} height={16} viewBox="0 0 16 16" aria-hidden className="fill-current">
          <rect x={1} y={11} width={14} height={3} />
          <rect x={3} y={7} width={10} height={3} opacity={0.72} />
          <rect x={5} y={3} width={6} height={3} opacity={0.44} />
        </svg>
        stage
      </div>
      <PageHeader title={title} />
      <div className="flex flex-col gap-3.5">{children}</div>
    </main>
  );
}

export function FormProblem({ error }: { error: unknown }) {
  const summary = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (error != null) summary.current?.focus();
  }, [error]);
  if (error == null) return null;
  const message = error instanceof ApiError ? error.message : "Stage could not complete the request. Try again.";
  return <div ref={summary} tabIndex={-1}><Alert tone="bad">{message}</Alert></div>;
}

export function formText(fields: FormData, name: string): string {
  const value = fields.get(name);
  return typeof value === "string" ? value : "";
}

/** Keep passwords in native fields so browser and third-party password managers can fill them. */
export function PasswordField({ label = "Password", name = "password", fresh = false }: {
  label?: string;
  name?: string;
  fresh?: boolean;
}) {
  const hintId = useId();
  return (
    <Field label={label} hint={fresh ? <span id={hintId}>Use 15 to 128 characters.</span> : undefined}>
      {(id) => <Input id={id} name={name} type="password" autoComplete={fresh ? "new-password" : "current-password"}
        aria-describedby={fresh ? hintId : undefined} required />}
    </Field>
  );
}

export function EmailField({ email, recipient = false }: { email?: string; recipient?: boolean }) {
  if (email !== undefined) {
    return (
      <div className="flex min-w-0 flex-col gap-1.5">
        <p className="label-caps">Email</p>
        <p className="text-body [overflow-wrap:anywhere]">{email}</p>
        <Input hidden type="email" name="email" autoComplete="username" defaultValue={email} />
      </div>
    );
  }
  return (
    <Field label="Email">
      {(id) => <Input id={id} name="email" type="email" autoComplete={recipient ? "email" : "username"} autoCapitalize="none"
        spellCheck={false} required />}
    </Field>
  );
}

export function NameField({ name }: { name?: string }) {
  return (
    <Field label="Display name">
      {(id) => <Input id={id} name="name" type="text" autoComplete="name" required defaultValue={name} />}
    </Field>
  );
}

export function useFormAction(action: (fields: FormData, stillHere: () => boolean) => Promise<void>) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const busy = useRef(false);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy.current) return;
    const form = e.currentTarget;
    const fields = new FormData(form);
    busy.current = true;
    setPending(true);
    setError(null);
    try {
      await action(fields, () => mounted.current);
    } catch (failure) {
      setError(failure);
    } finally {
      for (const input of form.querySelectorAll<HTMLInputElement>('input[type="password"]')) input.value = "";
      busy.current = false;
      setPending(false);
    }
  }
  return { pending, error, submit };
}

export function LoginScreen({ passwordReset, onComplete }: { passwordReset: boolean; onComplete: (stillHere: boolean) => void }) {
  const api = useApi();
  const form = useFormAction(async (fields, stillHere) => {
    await api.login(formText(fields, "email"), formText(fields, "password"));
    onComplete(stillHere());
  });
  return (
    <AccessFrame title="Sign in to Stage">
      {passwordReset ? <Alert tone="plain">Password updated. Sign in with your new password.</Alert> : null}
      <form onSubmit={form.submit} aria-busy={form.pending} className="flex flex-col gap-3.5 border border-line bg-surface p-4">
        <EmailField />
        <PasswordField />
        <FormProblem error={form.error} />
        <Button type="submit" variant="primary" busy={form.pending}>Sign in</Button>
      </form>
    </AccessFrame>
  );
}

const GRANT_TEXT = {
  setup: { title: "Set up Stage", action: "Create admin account" },
  invite: { title: "Accept invitation", action: "Create account" },
  reset: { title: "Reset password", action: "Set new password" },
};

type Inspection = { kind: "loading" } | { kind: "unavailable" } | { kind: "error"; error: unknown } | { kind: "valid"; info: GrantInfo };

/**
 * A single-use link. The gate holds its secret above the routers (the fragment never reaches history or a team path),
 * so the screen survives inline sign-in and the router swap that follows. Inspecting never consumes the link.
 */
export function GrantScreen({ kind, signedIn, onComplete, sessionChanged }: {
  kind: GrantKind;
  /** The signed-in account's login address; null when signed out. */
  signedIn: string | null;
  onComplete: (stillHere: boolean) => void;
  sessionChanged: () => void;
}) {
  const location = useLocation();
  const { held } = useGrantHold();
  const own = held?.kind === kind ? held : null;
  const token = own === null ? null : own.token;
  // Leaving after a release: nothing to show while the route changes.
  if (own?.released === true) return <div aria-busy="true" className="min-h-dvh bg-bg" />;
  // The gate is still moving the fragment into the hold.
  if (token === null && location.hash !== "") return <AccessFrame title={GRANT_TEXT[kind].title}><SkeletonRows /></AccessFrame>;
  if (own !== null && own.joined !== null) return <JoinedScreen joined={own.joined} />;
  return <GrantFlow key={token ?? ""} kind={kind} token={token ?? ""} signedIn={signedIn} onComplete={onComplete}
    sessionChanged={sessionChanged} />;
}

/** Leave a link's screen for the app: forget the secret and resolve the Dashboard as the current view would. */
function useLeaveGrant() {
  const navigate = useNavigate();
  const { controls } = useAccess();
  const { release } = useGrantHold();
  return () => {
    void navigate("/", { replace: true });
    release();
    controls.locate("/");
  };
}

function GrantFlow({ kind, token, signedIn, onComplete, sessionChanged }: {
  kind: GrantKind;
  token: string;
  signedIn: string | null;
  onComplete: (stillHere: boolean) => void;
  sessionChanged: () => void;
}) {
  const api = useApi();
  const { release } = useGrantHold();
  const [inspection, setInspection] = useState<Inspection>(token === "" ? { kind: "unavailable" } : { kind: "loading" });
  // A new object per attempt: Try again re-inspects the same link.
  const [attempt, setAttempt] = useState(() => ({ token }));
  const copy = GRANT_TEXT[kind];

  useEffect(() => {
    if (attempt.token === "") return;
    let active = true;
    void api.inspectGrant(kind, attempt.token).then(
      (info) => { if (active) setInspection({ kind: "valid", info }); },
      (error: unknown) => {
        if (active) setInspection(grantFailure(error) === "unavailable" ? { kind: "unavailable" } : { kind: "error", error });
      },
    );
    return () => { active = false; };
  }, [api, attempt, kind]);

  const team = inspection.kind === "valid" ? linkTeam(inspection.info) : null;
  const form = useFormAction(async (fields, stillHere) => {
    const password = formText(fields, "password");
    try {
      if (kind === "setup") await api.setupAccount(token, formText(fields, "email"), formText(fields, "name"), password);
      else if (kind === "invite") await api.acceptInvite(token, formText(fields, "name"), password);
      else await api.resetPassword(token, password);
    } catch (error) {
      if (grantFailure(error) === "unavailable") setInspection({ kind: "unavailable" });
      else throw error;
      return;
    }
    release();
    onComplete(stillHere());
  });

  if (inspection.kind === "unavailable") return <UnavailableLink kind={kind} signedIn={signedIn} />;
  if (inspection.kind === "valid" && kind === "invite" && team !== null) {
    return <TeamInvite token={token} info={inspection.info} team={team} signedIn={signedIn} sessionChanged={sessionChanged}
      onUnavailable={() => setInspection({ kind: "unavailable" })} />;
  }
  return (
    <AccessFrame title={copy.title}>
      {inspection.kind === "loading" ? (
        <SkeletonRows />
      ) : inspection.kind === "error" ? (
        <>
          <FormProblem error={inspection.error} />
          <div><Button onClick={() => { setInspection({ kind: "loading" }); setAttempt({ token }); }}>Try again</Button></div>
        </>
      ) : (
        <>
          {kind === "setup" && team !== null ? (
            <Muted>
              You'll become the Instance Admin of this Stage installation and the Team Admin of{" "}
              <span className="font-medium text-fg [overflow-wrap:anywhere]">{team.teamName}</span>, its default team.
            </Muted>
          ) : null}
          <form onSubmit={form.submit} aria-busy={form.pending} className="flex flex-col gap-3.5 border border-line bg-surface p-4">
            {kind === "setup" ? <EmailField /> : inspection.info.email === null ? null : <EmailField email={inspection.info.email} />}
            {kind === "reset" ? null : <NameField />}
            <PasswordField fresh label="New password" />
            <Muted>Link expires {dateTime(inspection.info.expiresAt)}.</Muted>
            <FormProblem error={form.error} />
            <Button type="submit" variant="primary" busy={form.pending}>{copy.action}</Button>
          </form>
        </>
      )}
    </AccessFrame>
  );
}

function UnavailableLink({ kind, signedIn }: { kind: GrantKind; signedIn: string | null }) {
  const { release } = useGrantHold();
  const leave = useLeaveGrant();
  const guidance = GRANT_GUIDANCE[kind];
  return (
    <AccessFrame title="Link unavailable">
      <Alert tone="bad">This link is invalid, expired, replaced, or already used.</Alert>
      <Muted>{guidance.text}</Muted>
      {guidance.command === null ? null : <CommandBox command={guidance.command} />}
      {signedIn === null ? (
        <Link to={LOGIN_PATH} replace onClick={release} className="self-start text-body underline underline-offset-4">Go to sign-in</Link>
      ) : (
        <div><Button onClick={leave}>Go to Stage</Button></div>
      )}
    </AccessFrame>
  );
}

/** The verified facts of a team invitation, before anything is redeemed. */
function InviteSummary({ team, email, expiresAt }: { team: { teamName: string; role: TeamRole }; email: string | null; expiresAt: string }) {
  return (
    <div className="border border-line bg-surface p-4">
      <Details>
        <Detail label="Team"><span className="font-sans text-small font-medium">{team.teamName}</span></Detail>
        <Detail label="Role">{TEAM_ROLE_LABEL[team.role]}</Detail>
        {email === null ? null : <Detail label="For">{email}</Detail>}
        <Detail label="Expires">{dateTime(expiresAt)}</Detail>
      </Details>
    </div>
  );
}

/**
 * A Teams v1 invitation: one team and one role. A new address creates its account and membership together; an
 * existing account signs in, then accepts explicitly, and only as the invited account.
 */
function TeamInvite({ token, info, team, signedIn, sessionChanged, onUnavailable }: {
  token: string;
  info: GrantInfo;
  team: { teamName: string; role: TeamRole };
  signedIn: string | null;
  sessionChanged: () => void;
  onUnavailable: () => void;
}) {
  const api = useApi();
  const { controls } = useAccess();
  const { markJoined } = useGrantHold();
  const leave = useLeaveGrant();
  const [mode, setMode] = useState<RedeemMode>("register");
  const stage = inviteStage(info.email, signedIn, mode);
  // Switching between creating an account and signing in replaces the form: move focus to its first stop.
  const body = useRef<HTMLDivElement>(null);
  const refocus = useRef(false);
  useEffect(() => {
    if (!refocus.current) return;
    refocus.current = false;
    body.current?.querySelector<HTMLElement>("[data-focus-first], input:not([type=hidden]):not([hidden])")?.focus();
  });
  const switchMode = (next: RedeemMode) => {
    refocus.current = true;
    setMode(next);
  };
  const joined = (teamId: number | null) => markJoined({ teamId, teamName: team.teamName, role: team.role });

  const register = useFormAction(async (fields) => {
    try {
      await api.acceptInvite(token, formText(fields, "name"), formText(fields, "password"));
    } catch (error) {
      const failure = grantFailure(error);
      if (failure === "unavailable") onUnavailable();
      else if (failure === "sign_in") switchMode("existing");
      else throw error;
      return;
    }
    joined(null);
    sessionChanged();
  });
  const signIn = useFormAction(async (fields) => {
    await api.login(formText(fields, "email"), formText(fields, "password"));
    sessionChanged();
  });
  const accept = useFormAction(async () => {
    try {
      // An unreadable answer still joined: entry then follows the usual team choice.
      joined(parseMembership(await api.acceptTeamInvite(token))?.id ?? null);
    } catch (error) {
      if (grantFailure(error) === "unavailable") onUnavailable();
      else throw error;
      return;
    }
    // Refresh the memberships (the switcher, a team-less view) before entry is offered.
    controls.check();
  });
  const signOut = useFormAction(async () => {
    await api.logout();
    sessionChanged();
  });

  return (
    <AccessFrame title={`Join ${team.teamName}`}>
      <InviteSummary team={team} email={info.email} expiresAt={info.expiresAt} />
      <div ref={body} className="contents">
        {stage.kind === "register" ? (
          <>
            <form onSubmit={register.submit} aria-busy={register.pending} className="flex flex-col gap-3.5 border border-line bg-surface p-4">
              <Muted>New to Stage? Create your account to join.</Muted>
              {info.email === null ? null : <Input hidden type="email" name="email" autoComplete="username" defaultValue={info.email} />}
              <NameField />
              <PasswordField fresh label="New password" />
              <FormProblem error={register.error} />
              <Button type="submit" variant="primary" busy={register.pending}>Create account and join</Button>
            </form>
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <Muted>Already have a Stage account?</Muted>
              <Button variant="ghost" onClick={() => switchMode("sign_in")}>Sign in to accept</Button>
            </div>
          </>
        ) : stage.kind === "sign_in" ? (
          <>
            {stage.existing ? (
              <div data-focus-first tabIndex={-1}>
                <Alert tone="plain">This address already has a Stage account. Sign in to accept the invitation.</Alert>
              </div>
            ) : null}
            <form onSubmit={signIn.submit} aria-busy={signIn.pending} className="flex flex-col gap-3.5 border border-line bg-surface p-4">
              {info.email === null ? <EmailField /> : <EmailField email={info.email} />}
              <PasswordField />
              <FormProblem error={signIn.error} />
              <Button type="submit" variant="primary" busy={signIn.pending}>Sign in</Button>
            </form>
            {stage.existing ? null : (
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <Muted>New to Stage?</Muted>
                <Button variant="ghost" onClick={() => switchMode("register")}>Create an account instead</Button>
              </div>
            )}
          </>
        ) : stage.kind === "accept" ? (
          <form onSubmit={accept.submit} aria-busy={accept.pending} className="flex flex-col gap-3.5 border border-line bg-surface p-4">
            <Muted>Signed in as <span className="text-fg [overflow-wrap:anywhere]">{signedIn}</span>. Your other teams stay as they are.</Muted>
            <FormProblem error={accept.error} />
            <div className="flex flex-wrap gap-2">
              <Button type="submit" variant="primary" busy={accept.pending}>Accept invitation</Button>
              <Button variant="ghost" disabled={accept.pending} onClick={leave}>Not now</Button>
            </div>
          </form>
        ) : (
          <form onSubmit={signOut.submit} aria-busy={signOut.pending} className="flex flex-col gap-3.5">
            <Alert tone="need">
              This invitation is for <span className="[overflow-wrap:anywhere]">{stage.invited}</span>. You're signed in as{" "}
              <span className="[overflow-wrap:anywhere]">{stage.signedIn}</span>. Sign out, then sign in or create an account with the invited address.
            </Alert>
            <FormProblem error={signOut.error} />
            <div className="flex flex-wrap gap-2">
              <Button type="submit" variant="primary" busy={signOut.pending}>Sign out and continue</Button>
              <Button variant="ghost" disabled={signOut.pending} onClick={leave}>Not now</Button>
            </div>
          </form>
        )}
      </div>
    </AccessFrame>
  );
}

/** An accepted invitation: entry is offered once the memberships are refreshed. */
function JoinedScreen({ joined }: { joined: NonNullable<HeldGrant["joined"]> }) {
  const { view, controls } = useAccess();
  const navigate = useNavigate();
  const leave = useLeaveGrant();
  const open = useRef<HTMLButtonElement>(null);
  useEffect(() => open.current?.focus(), []);
  // The spent link's hold is dropped by the gate once the Dashboard opens.
  const mounted = view.kind === "signed_in" && view.team !== null && (joined.teamId === null || view.team.id === joined.teamId);
  const enter = () => {
    if (mounted) void navigate("/", { replace: true });
    else controls.join(joined.teamId);
  };
  return (
    <AccessFrame title={`You joined ${joined.teamName}`}>
      <p role="status" className="text-body">
        You're now {joined.role === "admin" ? "a Team Admin" : "a Member"} of{" "}
        <span className="font-medium [overflow-wrap:anywhere]">{joined.teamName}</span>. Any other teams you belong to are unchanged.
      </p>
      <div className="flex flex-wrap gap-2">
        <Button ref={open} variant="primary" onClick={enter}>Open {joined.teamName}</Button>
        <Button variant="ghost" onClick={leave}>Not now</Button>
      </div>
    </AccessFrame>
  );
}

// Parts shared by instance and team administration (pages/AdminPage.tsx, pages/TeamAdminPage.tsx,
// pages/InstanceTeamsPage.tsx).
import { useMutation } from "@tanstack/react-query";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Link } from "react-router";
import type { IssuedTeamInvite, TeamInvitation } from "../../api/types.ts";
import { changeFailure } from "../../lib/adminAccess.ts";
import { dateTime } from "../../lib/format.ts";
import { INVITE_STATUS_LABEL, inviteActions, TEAM_ROLE_LABEL } from "../../lib/invitation.ts";
import { Alert, Button, Chip, ConfirmDialog, ConfirmInline, Meta, PageHeader, Row, buttonClass, type ChipTone } from "../ui.tsx";
import { FormProblem } from "./AccessScreens.tsx";
import type { IssuedSecret } from "./OneTimeSecret.tsx";
import { useActiveTeam } from "./SessionContext.ts";

export const PAGE_SIZE = 30;

export function nextPage(rows: readonly { id: number }[]): number | undefined {
  return rows.length === PAGE_SIZE ? rows.at(-1)?.id : undefined;
}

export function LoadMore({ more, pending, load }: { more: boolean; pending: boolean; load: () => void }) {
  return more ? (
    <div className="border-t border-line p-3">
      <Button busy={pending} onClick={load}>Load more</Button>
    </div>
  ) : null;
}

/** A direct route this account may not open: nothing behind it was fetched. */
export function AccessUnavailable({ children }: { children: ReactNode }) {
  const inTeam = useActiveTeam() !== null;
  return (
    <>
      <PageHeader title="Access unavailable" />
      <div className="flex max-w-[640px] flex-col gap-3">
        <Alert tone="bad">{children}</Alert>
        <div><Link to="/" replace className={buttonClass("secondary")}>{inTeam ? "Go to Dashboard" : "Back to Stage"}</Link></div>
      </div>
    </>
  );
}

/** The outcome of a refused change, announced and focused (the confirmation that held focus is gone). */
export function FocusedNotice({ text }: { text: string | null }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (text !== null) ref.current?.focus();
  }, [text]);
  if (text === null) return null;
  return <div ref={ref} tabIndex={-1} role="status"><Alert tone="need">{text}</Alert></div>;
}

export function issuedInvite(link: IssuedTeamInvite): IssuedSecret {
  return { value: link.url, expiresAt: link.expiresAt, label: "Invitation link" };
}

const STATUS_TONE: Record<TeamInvitation["status"], ChipTone> = { pending: "idle", used: "ok", revoked: "idle", expired: "idle" };

/**
 * One team invitation in a history list: recipient, role, status, dates, and Replace or Revoke behind a
 * confirmation. `changed` refreshes the list (also after a refusal: the server decided on newer facts).
 */
export function TeamInviteRow({ invite, replace, revoke, onIssued, changed }: {
  invite: TeamInvitation;
  replace: () => Promise<IssuedTeamInvite>;
  revoke: () => Promise<void>;
  onIssued: (secret: IssuedSecret) => void;
  changed: () => Promise<void>;
}) {
  const [pending, setPending] = useState<"replace" | "revoke" | null>(null);
  const change = useMutation({
    mutationFn: async (action: "replace" | "revoke") => {
      try {
        if (action === "replace") onIssued(issuedInvite(await replace()));
        else await revoke();
      } catch (error) {
        if (changeFailure(error) !== null) await changed();
        throw error;
      }
      setPending(null);
      await changed();
    },
  });
  const actions = inviteActions(invite.status);
  const [dateLabel, date] = invite.status === "pending" || invite.status === "expired"
    ? [invite.status === "pending" ? "Expires" : "Expired", invite.expiresAt] : ["Invited", invite.createdAt];
  function ask(action: "replace" | "revoke") {
    change.reset();
    setPending(action);
  }
  function cancel() {
    change.reset();
    setPending(null);
  }
  return (
    <Row className="flex flex-col gap-2">
      <div className="flex flex-col gap-2 md:flex-row md:items-start md:justify-between">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <p className="min-w-0 text-small font-medium [overflow-wrap:anywhere]">{invite.email}</p>
            <Chip tone={STATUS_TONE[invite.status]}>{INVITE_STATUS_LABEL[invite.status]}</Chip>
          </div>
          <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1 [overflow-wrap:anywhere]">
            <Meta>{TEAM_ROLE_LABEL[invite.role]}</Meta>
            {dateLabel === "Invited" ? null : <Meta>Invited {dateTime(invite.createdAt)}</Meta>}
            <Meta>{dateLabel} {dateTime(date)}</Meta>
          </div>
        </div>
        {pending !== "replace" && (actions.replace || actions.revoke) ? (
          <div className="flex flex-wrap gap-2 md:justify-end">
            {actions.replace ? <Button small onClick={() => ask("replace")}>Replace link</Button> : null}
            {actions.revoke ? <Button small onClick={() => ask("revoke")}>Revoke link</Button> : null}
          </div>
        ) : null}
      </div>
      {pending === "replace" ? (
        <ConfirmInline confirmLabel="Replace link" onConfirm={() => change.mutate(pending)} onCancel={cancel} busy={change.isPending} stackActionsOnPhone>
          A new link replaces it: the current link for <span className="[overflow-wrap:anywhere]">{invite.email}</span> will stop working.
        </ConfirmInline>
      ) : null}
      {pending === "revoke" ? (
        <ConfirmDialog title="Revoke this link?" confirmLabel="Revoke link" onConfirm={() => change.mutate(pending)} onCancel={cancel} busy={change.isPending}>
          <p>The current link for {invite.email} will stop working.</p>
          <FormProblem error={change.error} />
        </ConfirmDialog>
      ) : <FormProblem error={change.error} />}
    </Row>
  );
}

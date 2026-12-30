import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { ApiError } from "../../api/client.ts";
import type { Account } from "../../api/types.ts";
import { agentCredentialCopy, agentCredentialScope, type AgentCredentialScope } from "../../lib/agentCredential.ts";
import { BOOT_KEY, formatBoot } from "../../lib/boot.ts";
import { useApi, usePlatform } from "../../platform/context.tsx";
import { Button, ConfirmDialog, ConfirmInline, Meta, Muted, Panel } from "../ui.tsx";
import { EmailField, FormProblem, NameField, PasswordField, formText, useFormAction } from "./AccessScreens.tsx";
import { OneTimeSecret, type IssuedSecret } from "./OneTimeSecret.tsx";
import { useActiveTeam, useSharedAccount } from "./SessionContext.ts";

function Profile({ account, onSave }: { account: Account; onSave: () => void }) {
  const api = useApi();
  const [saved, setSaved] = useState(false);
  const form = useFormAction(async (fields) => {
    setSaved(false);
    await api.updateName(formText(fields, "name"));
    setSaved(true);
    onSave();
  });
  return (
    <Panel title="Profile" meta={account.role === "admin" ? "Admin" : "Member"}>
      <form onSubmit={form.submit} aria-busy={form.pending} className="flex max-w-sm flex-col gap-3">
        <p className="text-body [overflow-wrap:anywhere]">{account.email}</p>
        <NameField name={account.displayName} />
        <FormProblem error={form.error} />
        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" variant="primary" busy={form.pending}>Save name</Button>
          {saved ? <span role="status"><Meta>Name saved.</Meta></span> : null}
        </div>
      </form>
    </Panel>
  );
}

function Security({ account, sessionChanged }: { account: Account; sessionChanged: () => void }) {
  const api = useApi();
  const { storage } = usePlatform();
  const form = useFormAction(async (fields) => {
    await api.changePassword(formText(fields, "currentPassword"), formText(fields, "password"));
    sessionChanged();
  });
  const logout = useMutation({
    mutationFn: async () => {
      try {
        await api.logout();
      } catch (error) {
        if (!(error instanceof ApiError && error.code === "authentication_required")) throw error;
      }
      storage.set(BOOT_KEY, formatBoot({ kind: "login" }));
      sessionChanged();
    },
  });
  return (
    <Panel title="Sign-in and password">
      <div className="flex max-w-sm flex-col gap-4">
        <form onSubmit={form.submit} aria-busy={form.pending} className="flex flex-col gap-3">
          {account.email === null ? null : <EmailField email={account.email} />}
          <PasswordField label="Current password" name="currentPassword" />
          <PasswordField label="New password" fresh />
          <Muted>Changing your password signs you out on every device.</Muted>
          <FormProblem error={form.error} />
          <div><Button type="submit" busy={form.pending} disabled={logout.isPending}>Change password</Button></div>
        </form>
        <div className="flex flex-col items-start gap-2 border-t border-line pt-3">
          <Button busy={logout.isPending} disabled={form.pending} onClick={() => logout.mutate()}>Sign out</Button>
          <FormProblem error={logout.error} />
        </div>
      </div>
    </Panel>
  );
}

function AgentCredentials({ scope }: { scope: AgentCredentialScope }) {
  const api = useApi();
  const copy = agentCredentialCopy(scope);
  const teamId = scope.kind === "team" ? scope.teamId : undefined;
  const [secret, setSecret] = useState<IssuedSecret | null>(null);
  const [confirmed, setConfirmed] = useState<"issue" | "revoke" | null>(null);
  const change = useMutation({
    mutationFn: async (action: "issue" | "revoke") => {
      if (action === "issue") {
        const result = await api.issueAgentCredential(teamId);
        setSecret({ value: result.token, expiresAt: result.expiresAt, label: "Agent credential" });
      } else {
        await api.revokeAgentCredential(teamId);
        setSecret(null);
      }
      setConfirmed(null);
    },
  });
  function ask(action: "issue" | "revoke") {
    change.reset();
    setConfirmed(action);
  }
  function cancelRevoke() {
    change.reset();
    setConfirmed(null);
  }
  if (scope.kind === "choose") {
    return (
      <Panel title="Agent credential">
        <Muted>{copy.description}</Muted>
      </Panel>
    );
  }
  return (
    <Panel title="Agent credential" meta={scope.kind === "team" ? scope.teamName : undefined}>
      <div className="flex flex-col gap-3">
        <Muted>{copy.description}</Muted>
        <OneTimeSecret secret={secret} onClear={() => setSecret(null)} hint="Copy this credential now. Stage shows it once." />
        {secret !== null ? null : confirmed !== "issue" ? (
          <div className="flex flex-wrap gap-2">
            <Button onClick={() => ask("issue")}>Issue credential</Button>
            <Button onClick={() => ask("revoke")}>Revoke credential</Button>
          </div>
        ) : (
          <ConfirmInline confirmLabel="Issue credential" onConfirm={() => change.mutate(confirmed)} onCancel={() => setConfirmed(null)}
            busy={change.isPending} stackActionsOnPhone>
            {copy.issueConfirm}
          </ConfirmInline>
        )}
        {confirmed === "revoke" ? (
          <ConfirmDialog title="Revoke this credential?" confirmLabel="Revoke credential" onConfirm={() => change.mutate(confirmed)}
            onCancel={cancelRevoke} busy={change.isPending}>
            <p>{copy.revokeConfirm}</p>
            <FormProblem error={change.error} />
          </ConfirmDialog>
        ) : <FormProblem error={change.error} />}
        {change.isSuccess && change.variables === "revoke" ? <p role="status" className="text-small">Credential revoked.</p> : null}
      </div>
    </Panel>
  );
}

export function AccountSettings() {
  const shared = useSharedAccount();
  const active = useActiveTeam();
  if (shared === null) return null;
  return (
    <div className="flex flex-col gap-3.5 lg:max-w-[720px]">
      <Profile account={shared.account} onSave={shared.refresh} />
      <Security account={shared.account} sessionChanged={shared.sessionChanged} />
      {/* A team change remounts the panel, so a shown secret never outlives its team. */}
      <AgentCredentials key={active === null ? "account" : `team-${active.generation}`}
        scope={agentCredentialScope({ instanceAdmin: shared.instanceAdmin, team: active?.team ?? null })} />
    </div>
  );
}

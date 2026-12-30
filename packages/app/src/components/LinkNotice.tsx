// What the desktop app says about a link to another server (platform.host.links): the switch it made, or the drawer
// that offers to add a server it does not know (DESIGN.md "Links to other servers").
import { useCallback, useId, useState, useSyncExternalStore, type FormEvent } from "react";
import { parseStageRef, refName } from "../lib/refs.ts";
import { usePlatform } from "../platform/context.tsx";
import type { HostLinkNotice, HostLinks } from "../platform/index.ts";
import { Button, Drawer, ErrorText, Field, InlineError, Input, Muted, errorText } from "./ui.tsx";

const noNotice = () => null;
const noChange = () => () => {};

function useLinkNotice(links: HostLinks | undefined): HostLinkNotice | null {
  const current = links?.current ?? noNotice;
  return useSyncExternalStore(links?.subscribe ?? noChange, current, current);
}

/** Toast after a link switched servers, with the way back. */
export function ServerSwitchedCard() {
  const { host } = usePlatform();
  const notice = useLinkNotice(host?.links);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const servers = host?.servers;
  const links = host?.links;
  if (servers === undefined || links === undefined || notice?.kind !== "switched") return null;
  const failed = errorText(error);
  const back = () => {
    setBusy(true);
    setError(null);
    servers.switch(notice.from.id).catch((err: unknown) => {
      setError(err);
      setBusy(false);
    });
  };
  return (
    <div role="group" aria-label="Server" className="toast-in pointer-events-auto flex flex-wrap items-center justify-between gap-x-2.5 gap-y-1.5 rounded-panel border border-line-strong bg-surface py-2 pr-2 pl-3">
      <p className="min-w-0 truncate text-body font-medium">Switched to {notice.to}</p>
      <div className="ml-auto flex items-center gap-1.5">
        <Button small variant="ghost" onClick={links.dismiss}>Dismiss</Button>
        <Button small busy={busy} title={`Back to ${notice.from.name}`} onClick={back}>Switch back</Button>
      </div>
      {failed === null ? null : <InlineError>{failed}</InlineError>}
    </div>
  );
}

/** Drawer for a link to a server that is not saved; nothing contacts it before the person adds it. */
export function LinkServerDrawer() {
  const links = usePlatform().host?.links;
  const notice = useLinkNotice(links);
  if (links === undefined || notice?.kind !== "unknown") return null;
  return <AddLinkedServer key={`${notice.installation} ${notice.path}`} links={links} notice={notice} />;
}

const hostOf = (url: string) => (URL.canParse(url) ? new URL(url).hostname : "");

function AddLinkedServer({ links, notice }: { links: HostLinks; notice: Extract<HostLinkNotice, { kind: "unknown" }> }) {
  const formId = useId();
  const [name, setName] = useState(hostOf(notice.url));
  const [url, setUrl] = useState(notice.url);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const close = useCallback(() => links.dismiss(), [links]);
  const ref = parseStageRef(`http://stage${notice.path}`);
  const what = ref === null ? "a page" : refName(ref);
  const valid = name.trim() !== "" && url.trim() !== "";
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!valid || saving) return;
    setSaving(true);
    setError(null);
    // The host clears the notice once it added the server, which closes the drawer.
    links.addServer({ name: name.trim(), url: url.trim(), installation: notice.installation, path: notice.path }).catch((err: unknown) => {
      setError(err);
      setSaving(false);
    });
  };
  return (
    <Drawer
      title="Add this server?"
      onClose={close}
      footer={
        <>
          <Button type="submit" form={formId} variant="primary" busy={saving} disabled={!valid}>Add and open</Button>
          <Button onClick={close}>Cancel</Button>
        </>
      }
    >
      <form id={formId} onSubmit={submit} className="flex flex-col gap-3.5">
        <Muted>
          {`This link opens ${what} on a server you haven’t saved. Stage connects only after you add it.`}
          {notice.url === "" ? " The link doesn’t say where the server is, so enter its URL." : null}
        </Muted>
        <Field label="Name">
          {(id) => <Input id={id} value={name} maxLength={60} onChange={(e) => setName(e.target.value)} placeholder="Studio" autoComplete="off" />}
        </Field>
        <Field label="URL" hint="http(s)://host[:port], no path">
          {(id) => (
            <Input
              id={id}
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              placeholder="https://stage.example.com"
              inputMode="url"
              autoComplete="off"
              autoCapitalize="off"
              spellCheck={false}
              className="font-mono"
            />
          )}
        </Field>
        <ErrorText error={error} />
      </form>
    </Drawer>
  );
}

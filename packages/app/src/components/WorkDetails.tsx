// Work details (ADR 0039, DESIGN.md "Work"): where a task's work went, as its agent or a person recorded it. The ruled
// panel on the Task tab, the tree side panel's section and the drawer that edits them. Never in task lists. Logic:
// lib/workDetails.ts.
import { useMutation } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { useInvalidateWork } from "../api/queries.ts";
import type { PullRequest, Task, WorkDetails } from "../api/types.ts";
import { prLabel } from "../lib/result.ts";
import { NO_WORK, PULL_REQUEST_STATES, isPullRequestState, workDraft, workRequest, workView, type WorkDraft } from "../lib/workDetails.ts";
import { useApi } from "../platform/context.tsx";
import { useActiveTeam } from "./access/SessionContext.ts";
import { PullRequestIcon } from "./PullRequestIcon.tsx";
import { IconCheck, IconClose, IconCopy, IconPlus } from "./icons.tsx";
import {
  Button, Combobox, Detail, Details, Drawer, EmptyState, ErrorText, ExternalLink, Field, FieldGroup, IconButton, Input, Panel, RelTime, SubHeading, copyStatusText, cx, useCopy,
} from "./ui.tsx";

/** One pull request: its state's icon, `owner/repo#9`, and the state in words (icon and word, no colour). */
function PullRequestLine({ pr }: { pr: PullRequest }) {
  return (
    <li className="flex min-w-0 items-center gap-2 font-mono text-detail">
      <PullRequestIcon state={pr.state} />
      <ExternalLink href={pr.url} title={pr.url} className="min-w-0 truncate">{prLabel(pr.url)}</ExternalLink>
      {pr.state === undefined ? null : <span className="ml-auto shrink-0 text-muted">{pr.state}</span>}
    </li>
  );
}

/** A value to read or copy: truncated to one line, whole in its tooltip and the clipboard. */
function CopyValue({ name, value, text = value }: { name: string; value: string; text?: string }) {
  const [status, copy] = useCopy();
  const label = copyStatusText(status, `Copy ${name}`);
  return (
    <span className="flex min-w-0 items-center gap-1">
      <span title={value} className="min-w-0 truncate">{text}</span>
      {/* The button's margin is taken back so the value stays on its label's line. */}
      <IconButton small label={label} icon={status === "copied" ? IconCheck : IconCopy} className="-my-2 shrink-0" onClick={() => copy(value)} />
      <span className="sr-only" aria-live="polite">{status === "idle" ? "" : label}</span>
    </span>
  );
}

function WorkBody({ work }: { work: WorkDetails | null }) {
  if (work === null) return <EmptyState>{NO_WORK}</EmptyState>;
  const { pullRequests, branch, commit, worktree, links } = work;
  const rows = branch !== undefined || commit !== undefined || worktree !== undefined || links.length > 0;
  return (
    <div className="flex min-w-0 flex-col gap-3">
      {pullRequests.length === 0 ? null : (
        <ul aria-label="Pull requests" className="flex min-w-0 flex-col gap-1.5">
          {pullRequests.map((pr) => <PullRequestLine key={pr.url} pr={pr} />)}
        </ul>
      )}
      {rows ? (
        <div className={cx(pullRequests.length > 0 && "border-t border-line pt-3")}>
          <Details>
            {branch === undefined ? null : <Detail label="Branch"><CopyValue name="branch" value={branch} /></Detail>}
            {commit === undefined ? null : <Detail label="Commit"><CopyValue name="commit" value={commit} text={commit.slice(0, 7)} /></Detail>}
            {links.length === 0 ? null : (
              <Detail label={links.length === 1 ? "Link" : "Links"}>
                <ul aria-label="Links" className="flex flex-col gap-1">
                  {links.map((link) => (
                    <li key={link.label} className="break-words">
                      <ExternalLink href={link.url} title={link.url}>{link.label}</ExternalLink>
                    </li>
                  ))}
                </ul>
              </Detail>
            )}
            {worktree === undefined ? null : <Detail label="Worktree"><CopyValue name="worktree" value={worktree} /></Detail>}
          </Details>
        </div>
      ) : null}
    </div>
  );
}

/** "2h ago · agent": when they last changed and who did it; a teammate's edit reads "edited", never "you". */
function WorkMeta({ work }: { work: WorkDetails }) {
  const teams = useActiveTeam() !== null;
  const who = work.updatedBy === null ? null : work.updatedBy === "agent" ? "agent" : teams ? "edited" : "you";
  return (
    <>
      <RelTime at={work.updatedAt} />
      {who === null ? null : ` · ${who}`}
    </>
  );
}

function EditWork({ task, empty }: { task: Pick<Task, "id" | "work">; empty: boolean }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button small variant="ghost" aria-label={empty ? "Add work details" : "Edit work details"} onClick={() => setOpen(true)}>
        {empty ? "Add" : "Edit"}
      </Button>
      {open ? <WorkDetailsDrawer task={task} onClose={() => setOpen(false)} /> : null}
    </>
  );
}

/** The Task tab's Work panel, under State. */
export function WorkPanel({ task, className }: { task: Pick<Task, "id" | "work">; className?: string }) {
  const work = workView(task.work);
  return (
    <Panel title="Work" meta={work === null ? undefined : <WorkMeta work={work} />} actions={<EditWork task={task} empty={work === null} />} className={className}>
      <WorkBody work={work} />
    </Panel>
  );
}

/** The tree side panel's Work section: the same details under a sub heading. */
export function WorkSection({ task }: { task: Pick<Task, "id" | "work"> }) {
  const work = workView(task.work);
  return (
    <>
      <SubHeading title="Work" {...(work === null ? {} : { meta: <WorkMeta work={work} /> })} actions={<EditWork task={task} empty={work === null} />} />
      <WorkBody work={work} />
    </>
  );
}

const NO_STATE = "none";
const STATE_OPTIONS = [{ value: NO_STATE, label: "no state" }, ...PULL_REQUEST_STATES.map((s) => ({ value: s, label: s }))];

/** Edits everything but the worktree, which only the agent working there knows. Saves the changed fields. */
export function WorkDetailsDrawer({ task, onClose }: { task: Pick<Task, "id" | "work">; onClose: () => void }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  // What the form started from: a refresh while it is open must not read as the person's change.
  const [before] = useState(task.work);
  const [draft, setDraft] = useState<WorkDraft>(() => {
    const d = workDraft(task.work);
    return workView(task.work) === null ? { ...d, pullRequests: [{ key: 0, url: "", state: "" }] } : d;
  });
  const nextKey = useRef(1000);
  const [added, setAdded] = useState<number | null>(null);
  const addPr = useRef<HTMLButtonElement>(null);
  const addLink = useRef<HTMLButtonElement>(null);
  const save = useMutation({
    mutationFn: async () => {
      const body = workRequest(before, draft);
      if (body !== null) await api.setWorkDetails(task.id, body);
    },
    onSuccess: async () => {
      await invalidate();
      onClose();
    },
  });
  const change = (patch: Partial<WorkDraft>) => setDraft((d) => ({ ...d, ...patch }));
  const setPr = (key: number, patch: Partial<WorkDraft["pullRequests"][number]>) =>
    change({ pullRequests: draft.pullRequests.map((p) => (p.key === key ? { ...p, ...patch } : p)) });
  const setLink = (key: number, patch: Partial<WorkDraft["links"][number]>) =>
    change({ links: draft.links.map((l) => (l.key === key ? { ...l, ...patch } : l)) });
  const newKey = () => {
    const key = nextKey.current++;
    setAdded(key);
    return key;
  };

  return (
    <Drawer
      title="Edit work details"
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={save.isPending}>Cancel</Button>
          <Button variant="primary" busy={save.isPending} onClick={() => save.mutate()}>Save</Button>
        </>
      }
    >
      <div className="flex flex-col gap-5">
        <FieldGroup label="Pull requests">
          {draft.pullRequests.map((pr, i) => (
            <div key={pr.key} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 max-sm:mb-2 sm:grid-cols-[minmax(0,1fr)_6.75rem_auto]">
              <Input
                type="url" inputMode="url" placeholder="https://" className="font-mono max-sm:col-span-2" autoFocus={pr.key === added}
                aria-label={`Pull request ${i + 1} URL`} value={pr.url} onChange={(e) => setPr(pr.key, { url: e.target.value })}
              />
              <Combobox
                listLabel="Pull request state" aria-label={`Pull request ${i + 1} state`} options={STATE_OPTIONS} value={pr.state === "" ? NO_STATE : pr.state}
                onChange={(value) => setPr(pr.key, { state: isPullRequestState(value) ? value : "" })}
              />
              <IconButton
                label={`Remove pull request ${i + 1}`} icon={IconClose}
                onClick={() => {
                  change({ pullRequests: draft.pullRequests.filter((p) => p.key !== pr.key) });
                  addPr.current?.focus();
                }}
              />
            </div>
          ))}
          <div>
            <Button ref={addPr} small onClick={() => change({ pullRequests: [...draft.pullRequests, { key: newKey(), url: "", state: "" }] })}>
              <IconPlus size={12} />
              Add pull request
            </Button>
          </div>
        </FieldGroup>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Branch">
            {(id) => <Input id={id} value={draft.branch} onChange={(e) => change({ branch: e.target.value })} autoComplete="off" autoCapitalize="none" spellCheck={false} className="font-mono" />}
          </Field>
          <Field label="Commit">
            {(id) => <Input id={id} value={draft.commit} onChange={(e) => change({ commit: e.target.value })} autoComplete="off" autoCapitalize="none" spellCheck={false} className="font-mono" />}
          </Field>
        </div>
        <FieldGroup label="Links">
          {draft.links.map((link, i) => (
            <div key={link.key} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 max-sm:mb-2 sm:grid-cols-[9rem_minmax(0,1fr)_auto]">
              <Input
                placeholder="Label" className="max-sm:col-span-2" autoFocus={link.key === added}
                aria-label={`Link ${i + 1} label`} value={link.label} onChange={(e) => setLink(link.key, { label: e.target.value })}
              />
              <Input
                type="url" inputMode="url" placeholder="https://" className="font-mono"
                aria-label={`Link ${i + 1} URL`} value={link.url} onChange={(e) => setLink(link.key, { url: e.target.value })}
              />
              <IconButton
                label={`Remove link ${i + 1}`} icon={IconClose}
                onClick={() => {
                  change({ links: draft.links.filter((l) => l.key !== link.key) });
                  addLink.current?.focus();
                }}
              />
            </div>
          ))}
          <div>
            <Button ref={addLink} small onClick={() => change({ links: [...draft.links, { key: newKey(), label: "", url: "" }] })}>
              <IconPlus size={12} />
              Add link
            </Button>
          </div>
        </FieldGroup>
        <ErrorText error={save.error} />
      </div>
    </Drawer>
  );
}

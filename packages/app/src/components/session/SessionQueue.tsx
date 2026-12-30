import { useId, useRef, useState } from "react";
import { useChangeTaskQueue, useTaskQueue } from "../../api/queries.ts";
import { queueView, type QueueSession } from "../../lib/sessionQueue.ts";
import type { SessionPush } from "../../api/types.ts";
import { tooLong } from "../../lib/sessionComposer.ts";
import { IconChevronDown, IconChevronUp } from "../icons.tsx";
import { Button, ConfirmDialog, ErrorText, IconButton, InlineError, MetaLine, Panel, RelTime, Row, Textarea } from "../ui.tsx";

/** `canEdit` and `canReorder` are the session's declared queueEdit and queueReorder. */
export function SessionQueue({ taskId, session, live, canEdit, canReorder, push }: {
  taskId: number;
  session: QueueSession;
  live: boolean;
  canEdit: boolean;
  canReorder: boolean;
  push?: SessionPush | undefined;
}) {
  const queue = useTaskQueue(taskId, session, live, push);
  const change = useChangeTaskQueue(taskId, session);
  const [confirming, setConfirming] = useState<string | null>(null);
  const [editing, setEditing] = useState<string | null>(null);
  if (!queue.data?.length) return null;
  const rows = queueView(queue.data);
  // An edit whose message left the queue loses its row; keep the reason visible.
  const orphanError = change.error !== null && change.variables !== undefined &&
    !rows.some((row) => row.id === change.variables?.id) ? change.error : null;
  return (
    <Panel title="Queued messages" meta={queue.data.length} flush>
      {queue.isError ? <div className="border-b border-line px-3 py-row"><ErrorText error={queue.error} /></div> : null}
      {orphanError === null ? null : <div className="border-b border-line px-3 py-row"><ErrorText error={orphanError} /></div>}
      <ol aria-label="Queued messages">
        {rows.map((message) => (
          <QueuedMessageRow
            key={message.id}
            message={message}
            change={change}
            canEdit={canEdit}
            canReorder={canReorder}
            confirming={confirming === message.id}
            editing={editing === message.id}
            onConfirming={(id) => { setEditing(null); setConfirming(id); }}
            onEditing={(id) => { setConfirming(null); setEditing(id); }}
          />
        ))}
      </ol>
    </Panel>
  );
}

function QueuedMessageRow({
  message, change, canEdit, canReorder, confirming, editing, onConfirming, onEditing,
}: {
  message: ReturnType<typeof queueView>[number];
  change: ReturnType<typeof useChangeTaskQueue>;
  canEdit: boolean;
  canReorder: boolean;
  confirming: boolean;
  editing: boolean;
  onConfirming: (id: string | null) => void;
  onEditing: (id: string | null) => void;
}) {
  const previewId = useId();
  const trigger = useRef<HTMLButtonElement>(null);
  const editTrigger = useRef<HTMLButtonElement>(null);
  const { id, preview, at, source, canSteer, editable, moveUp, moveDown } = message;
  const selected = change.variables?.id === id;
  const action = selected ? change.variables?.action : undefined;
  const error = selected ? change.error : null;
  const busy = (kind: string) => action === kind && change.isPending;
  const closeEdit = () => {
    change.reset();
    onEditing(null);
    editTrigger.current?.focus();
  };
  return (
    <Row>
      {editing ? (
        <QueuedMessageEditor
          text={message.text}
          busy={busy("edit")}
          error={action === "edit" ? error : null}
          onSave={(text) => change.mutate({ id, action: "edit", text }, { onSuccess: () => onEditing(null) })}
          onCancel={closeEdit}
        />
      ) : (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <div className="min-w-0 flex-1 basis-52 max-sm:basis-full">
            <p id={previewId} className="line-clamp-2 text-small wrap-anywhere" title={preview}>{preview}</p>
            {at === null && source === null && canSteer ? null : (
              <MetaLine>
                {canSteer ? null : "Steering"}
                {at === null ? null : <RelTime at={at} />}
                {source}
              </MetaLine>
            )}
          </div>
          <div className="ml-auto flex flex-wrap items-center gap-1.5">
            {canReorder ? (
              <>
                <IconButton
                  small
                  label="Move queued message up"
                  icon={IconChevronUp}
                  className="max-md:size-control"
                  aria-describedby={previewId}
                  busy={busy("move") && change.variables?.action === "move" && change.variables.before === moveUp}
                  disabled={moveUp === undefined || confirming || change.isPending}
                  onClick={() => moveUp === undefined ? undefined : change.mutate({ id, action: "move", before: moveUp })}
                />
                <IconButton
                  small
                  label="Move queued message down"
                  icon={IconChevronDown}
                  className="max-md:size-control"
                  aria-describedby={previewId}
                  busy={busy("move") && change.variables?.action === "move" && change.variables.before === moveDown}
                  disabled={moveDown === undefined || confirming || change.isPending}
                  onClick={() => moveDown === undefined ? undefined : change.mutate({ id, action: "move", before: moveDown })}
                />
              </>
            ) : null}
            {canSteer ? (
              <Button
                small
                className="max-md:min-h-control"
                aria-describedby={previewId}
                busy={busy("steer")}
                disabled={confirming || change.isPending}
                onClick={() => change.mutate({ id, action: "steer" })}
              >
                Steer now
              </Button>
            ) : null}
            {canEdit ? (
              <Button
                ref={editTrigger}
                small
                variant="ghost"
                className="max-md:min-h-control"
                aria-label="Edit queued message"
                aria-describedby={previewId}
                title={editable ? undefined : "This preview is shortened. Edit the message in the harness."}
                disabled={!editable || confirming || change.isPending}
                onClick={() => {
                  change.reset();
                  onEditing(id);
                }}
              >
                Edit
              </Button>
            ) : null}
            <Button
              ref={trigger}
              small
              variant="ghost"
              className="max-md:min-h-control"
              aria-label="Cancel queued message"
              aria-describedby={previewId}
              aria-expanded={confirming}
              disabled={change.isPending}
              onClick={() => {
                change.reset();
                onConfirming(confirming ? null : id);
              }}
            >
              Cancel
            </Button>
          </div>
        </div>
      )}
      {confirming ? (
        <ConfirmDialog
          title="Cancel this queued message?"
          subject={<span className="line-clamp-3 min-w-0">{preview}</span>}
          confirmLabel="Cancel message"
          cancelLabel="Keep message"
          busy={busy("cancel")}
          disabled={!selected && change.isPending}
          error={action === "cancel" ? error : null}
          onConfirm={() => change.mutate({ id, action: "cancel" }, { onSuccess: () => onConfirming(null) })}
          onCancel={() => {
            change.reset();
            onConfirming(null);
            trigger.current?.focus();
          }}
        />
      ) : (action === "steer" || action === "move") && error !== null ? (
        <div className="mt-2"><ErrorText error={error} /></div>
      ) : null}
    </Row>
  );
}

function QueuedMessageEditor({ text, busy, error, onSave, onCancel }: {
  text: string;
  busy: boolean;
  error: unknown;
  onSave: (text: string) => void;
  onCancel: () => void;
}) {
  const id = useId();
  const [draft, setDraft] = useState(text);
  const long = tooLong(draft);
  const ready = draft.trim() !== "" && !long && draft !== text;
  return (
    <form className="flex flex-col gap-2" onSubmit={(event) => {
      event.preventDefault();
      if (ready) onSave(draft);
    }}>
      <label htmlFor={id} className="sr-only">Queued message</label>
      <Textarea
        id={id}
        rows={3}
        value={draft}
        autoFocus
        onChange={(event) => setDraft(event.target.value)}
        onKeyDown={(event) => {
          if (event.key === "Escape") {
            event.preventDefault();
            onCancel();
          }
        }}
        aria-invalid={long || undefined}
        className="min-h-20 resize-y"
      />
      {long ? <InlineError inline>Message exceeds 32 KiB.</InlineError> : null}
      {error === null ? null : <ErrorText error={error} />}
      <div className="flex flex-wrap items-center justify-end gap-1.5">
        <Button small variant="ghost" className="max-md:min-h-control" disabled={busy} onClick={onCancel}>Discard</Button>
        <Button small type="submit" className="max-md:min-h-control" busy={busy} disabled={!ready}>Save</Button>
      </div>
    </form>
  );
}

import { useMutation } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { useInvalidateWork } from "../../api/queries.ts";
import type { TreeDetail } from "../../api/types.ts";
import type { NoteRequest } from "../../lib/journal.ts";
import { closeBlocker, closedWithTree } from "../../lib/trees.ts";
import { useApi } from "../../platform/context.tsx";
import { finishBody, ReasonField } from "../CloseTask.tsx";
import { Alert, Button, Drawer, ErrorText } from "../ui.tsx";

export type TreeOutcome = "complete" | "close";

const COPY: Record<TreeOutcome, { title: string; reads: string; placeholder: string }> = {
  complete: { title: "Complete tree", reads: "The tree reads completed.", placeholder: "What it delivered" },
  close: { title: "Close tree", reads: "The tree reads closed: a decision not to finish it.", placeholder: "Why it stops here" },
};

/**
 * Confirm drawer for Complete tree and Close tree (ADR 0031): sets the tree's outcome and closes every member not
 * completed or closed with it. Refused while a member is launching, running or needs input. An optional reason is
 * recorded with the outcome.
 */
export function FinishTreeDrawer({ tree, outcome, onClose }: { tree: TreeDetail; outcome: TreeOutcome; onClose: () => void }) {
  const api = useApi();
  const invalidate = useInvalidateWork();
  const [reason, setReason] = useState("");
  const last = useRef<NoteRequest | null>(null);
  const finish = useMutation({
    mutationFn: () => {
      const body = finishBody(last, reason);
      return outcome === "complete" ? api.completeTree(tree.id, body) : api.closeTree(tree.id, body);
    },
    onSuccess: async () => {
      await invalidate();
      onClose();
    },
  });
  const copy = COPY[outcome];
  const blocker = closeBlocker(tree.tasks);
  const closing = closedWithTree(tree.tasks);
  const ids = closing.map((t) => `#${t.id}`).join(", ");
  return (
    <Drawer
      title={copy.title}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={finish.isPending}>
            Cancel
          </Button>
          <Button variant="primary" busy={finish.isPending} disabled={blocker !== null} onClick={() => finish.mutate()}>
            {copy.title}
          </Button>
        </>
      }
    >
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (!finish.isPending && blocker === null) finish.mutate();
        }}
      >
        <p className="text-body font-medium break-words">{tree.title}</p>
        <p className="text-body">
          {copy.reads}{" "}
          {closing.length === 0
            ? "Every member is already completed or closed."
            : `Unfinished members are closed with the tree: ${ids}. Their journals and execution state stay.`}
        </p>
        <p className="text-small">A finished tree accepts no changes to it or its members; journals are kept. Reopen tree reopens the members closed with it.</p>
        {blocker === null ? null : <Alert>{blocker}. Stop it or answer it first.</Alert>}
        <ReasonField value={reason} onChange={setReason} disabled={finish.isPending} placeholder={copy.placeholder} />
        <ErrorText error={finish.error} />
      </form>
    </Drawer>
  );
}

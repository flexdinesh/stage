// Asks before a page change that would lose typed text. One per page: the router blocks for one at a time.
import { useBlocker } from "react-router";
import { ConfirmDialog } from "./ui.tsx";

export function UnsavedGuard({ dirty, text }: { dirty: boolean; /** What is lost. */ text: string }) {
  const blocker = useBlocker(({ currentLocation, nextLocation }) => dirty && currentLocation.pathname !== nextLocation.pathname);
  if (blocker.state !== "blocked") return null;
  return (
    <ConfirmDialog title="Discard your changes?" confirmLabel="Discard" cancelLabel="Keep editing" onConfirm={() => blocker.proceed()} onCancel={() => blocker.reset()}>
      <p>{text}</p>
    </ConfirmDialog>
  );
}

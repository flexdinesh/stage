// The "new version" card in the toast stack (DESIGN.md "Update ready").

import { useState, useSyncExternalStore } from "react";
import { usePlatform } from "../platform/context.tsx";
import { Button } from "./ui.tsx";

const noUpdates = () => () => {};
/** The startup skeleton is drawn at build time: nothing is newer yet. */
const never = () => false;

/** The card, or nothing: the server has a newer build of the app than this page runs, and Later has not hidden it. */
export function UpdateReadyCard() {
  const { appUpdates } = usePlatform();
  const ready = useSyncExternalStore(appUpdates?.subscribe ?? noUpdates, () => appUpdates?.ready() ?? false, never);
  const [reloading, setReloading] = useState(false);
  if (appUpdates === undefined || !ready) return null;
  return (
    <div role="group" aria-label="Stage update" className="toast-in pointer-events-auto flex flex-wrap items-center justify-between gap-x-2.5 gap-y-1.5 rounded-panel border border-line-strong bg-surface py-2 pr-2 pl-3">
      <p className="text-body font-medium">A new version of Stage is ready</p>
      <div className="ml-auto flex items-center gap-1.5">
        <Button small variant="ghost" onClick={appUpdates.dismiss}>
          Later
        </Button>
        <Button
          small
          variant="primary"
          busy={reloading}
          onClick={() => {
            setReloading(true);
            window.location.reload();
          }}
        >
          Reload
        </Button>
      </div>
    </div>
  );
}

// The one-time "Get notified" ask in the toast stack (DESIGN.md "Notification ask"), and the launch hook that arms it.

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { keys } from "../api/queries.ts";
import { NOTIFY_ASK_KEY, afterLaunch, notifyAskVariant, parseNotifyAsk, type NotifyAskStored } from "../lib/notifyAsk.ts";
import { usePlatform } from "../platform/context.tsx";
import { Button, InlineError, Meta, errorText } from "./ui.tsx";

function useNotifyAskStored() {
  const { storage } = usePlatform();
  const qc = useQueryClient();
  const stored = useQuery({
    queryKey: keys.device.notifyAsk,
    queryFn: () => parseNotifyAsk(storage.get(NOTIFY_ASK_KEY)),
    staleTime: Infinity,
  }).data;
  const write = useCallback(
    (next: NotifyAskStored) => {
      storage.set(NOTIFY_ASK_KEY, next);
      qc.setQueryData(keys.device.notifyAsk, next);
    },
    [storage, qc],
  );
  return { stored, write };
}

/** Call after a task launches from this device: the first launch arms the ask. */
export function useArmNotifyAsk(): () => void {
  const { storage } = usePlatform();
  const qc = useQueryClient();
  return useCallback(() => {
    const current = parseNotifyAsk(storage.get(NOTIFY_ASK_KEY));
    const next = afterLaunch(current);
    if (next === current) return;
    storage.set(NOTIFY_ASK_KEY, next);
    qc.setQueryData(keys.device.notifyAsk, next);
  }, [storage, qc]);
}

/** The ask card, or nothing: armed, and this device's notifications are off (or iOS needs the Home Screen app). */
export function NotifyAskCard() {
  const { notifications } = usePlatform();
  const qc = useQueryClient();
  const { stored, write } = useNotifyAskStored();
  const armed = stored === "pending" && notifications !== undefined;
  const state = useQuery({
    queryKey: keys.device.push,
    queryFn: async () => {
      if (notifications === undefined) throw new Error("This device has no system notifications.");
      return notifications.state();
    },
    enabled: armed,
    refetchInterval: false,
  }).data;
  const enable = useMutation({
    // Same click-to-prompt path as Settings: Safari shows the permission prompt only from a user gesture.
    mutationFn: async () => {
      if (notifications === undefined) throw new Error("This device has no system notifications.");
      await notifications.enable();
    },
    onSuccess: () => write("done"),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.device.push }),
  });
  const variant = notifyAskVariant(stored ?? null, state, notifications?.channel);
  if (variant === null) return null;
  const error = errorText(enable.error);
  return (
    <div role="group" aria-label="Notifications for this device" className="toast-in pointer-events-auto flex flex-col gap-1 rounded-panel border border-line-strong bg-surface px-3 py-2">
      <p className="text-body font-medium">{variant === "enable" ? "Get notified when a task needs input" : "Add Stage to your Home Screen to get notified"}</p>
      <Meta>
        {variant === "enable"
          ? "This device only. Change it any time in Settings."
          : "iOS shows notifications only from the Home Screen app: Share, then Add to Home Screen."}
      </Meta>
      {error === null ? null : <InlineError>{error}</InlineError>}
      <div className="mt-1 flex flex-wrap items-center justify-end gap-1.5">
        <Button small variant="ghost" onClick={() => write("done")}>
          Not now
        </Button>
        {variant === "enable" ? (
          <Button small variant="primary" busy={enable.isPending} onClick={() => enable.mutate()}>
            Turn on
          </Button>
        ) : null}
      </div>
    </div>
  );
}

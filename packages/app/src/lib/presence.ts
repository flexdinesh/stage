// Presence heartbeat (docs/api.md "Presence"): while this client is visible and focused it reports active every
// PRESENCE_BEAT_MS, so the server holds or skips pushes to the account's other devices; leaving reports inactive.

/** Heartbeat interval; the server forgets an active report after 45s. */
export const PRESENCE_BEAT_MS = 20_000;

export interface PresenceDeps {
  /** Sends one report. Fire and forget: failures are the next beat's to fix. */
  report(active: boolean): void;
  /** Visible and focused right now. */
  isActive(): boolean;
  /** Runs `fn` every `ms`; returns a cancel. */
  every(fn: () => void, ms: number): () => void;
}

export interface PresenceReporter {
  /** Re-reads activity: call on focus, blur and visibility changes. */
  update(): void;
  /** Stops beating and reports inactive if it last reported active. */
  stop(): void;
}

export function presenceReporter(deps: PresenceDeps): PresenceReporter {
  let reported: boolean | null = null;
  let cancel: (() => void) | null = null;

  function send(active: boolean) {
    reported = active;
    deps.report(active);
  }

  function halt() {
    cancel?.();
    cancel = null;
  }

  function update() {
    if (deps.isActive()) {
      // Every activation reports at once (a focus after the TTL lapsed must not wait for the next beat).
      send(true);
      cancel ??= deps.every(() => (deps.isActive() ? send(true) : update()), PRESENCE_BEAT_MS);
      return;
    }
    halt();
    if (reported !== false) send(false);
  }

  return {
    update,
    stop() {
      halt();
      if (reported === true) send(false);
    },
  };
}

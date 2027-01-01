import { useEffect, useState } from "react";
import type { Api } from "../api/client.ts";
import type { VaultList } from "../api/types.ts";
import { changed, vaultFailure } from "../lib/vault.ts";

// The caller keys the view by run and owner. No query cache or automatic retry.
export function useVault(api: Api, id: number, attempt: number, enabled = true) {
  const [view, setView] = useState<VaultList | string | null>(null);
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    const { signal } = controller;
    window.addEventListener("pagehide", () => {
      controller.abort();
      setView(changed);
    }, { signal });
    void api.secretVault(id, attempt, signal).then(
      (list) => { if (!signal.aborted) setView(list ?? changed); },
      (error: unknown) => { if (!signal.aborted) setView(vaultFailure(error)); },
    );
    return () => controller.abort();
  }, [api, id, attempt, enabled]);
  return { view, setView };
}

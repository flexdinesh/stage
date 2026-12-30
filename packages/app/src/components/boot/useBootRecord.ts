import { useEffect } from "react";
import { BOOT_KEY, formatBoot, type BootKind } from "../../lib/boot.ts";
import { usePlatform } from "../../platform/context.tsx";
import { useBoot } from "./BootContext.ts";

/** Remembers on this device what the view is, so the next start shows its frame from the first paint. */
export function useBootRecord(kind: BootKind, team = false, scoped = false) {
  const { storage } = usePlatform();
  const booting = useBoot() !== null;
  const value = formatBoot({ kind, team, scoped });
  useEffect(() => {
    if (!booting) storage.set(BOOT_KEY, value);
  }, [booting, storage, value]);
}

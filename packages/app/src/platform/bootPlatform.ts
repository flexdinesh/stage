import type { Platform } from "./index.ts";

const never = <T>() => new Promise<T>(() => {});

/**
 * The platform behind the startup skeleton: preferences read through, so the frame has the person's sidebar width and
 * filter, but no request answers, nothing is stored and the host hears nothing.
 */
export function bootPlatform({ storage, links, hostHistoryControls }: Pick<Platform, "storage" | "links" | "hostHistoryControls">): Platform {
  return {
    transport: { request: () => never<Response>(), assetUrl: (path) => path, subscribe: () => ({ close() {} }) },
    clipboard: { writeText: () => never<void>() },
    links,
    attention: { setNeedsInput() {} },
    storage: { get: (key) => storage.get(key), set() {} },
    ...(hostHistoryControls === undefined ? {} : { hostHistoryControls }),
  };
}

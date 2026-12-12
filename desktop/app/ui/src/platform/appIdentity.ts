import type { AppIdentity } from "@stage/app/platform";
import type { NativeAppIdentity } from "./native.ts";

/**
 * The server's app identity in the shell's chrome: the Go process sets the window title and fetches the active
 * server's icon for the Dock (docs/desktop.md#app-icon). Cosmetic: a failure changes nothing on the page.
 */
export function desktopAppIdentity(native: NativeAppIdentity): AppIdentity {
  return {
    set: ({ iconVersion, name }) => {
      native.setAppIdentity(iconVersion, name).catch(() => {});
    },
  };
}

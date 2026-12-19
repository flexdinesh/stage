// Navigation destinations shared by the shell (components/SettingsMenu.tsx).

import { adminLinks, type AdminLink, type AdminScope } from "../lib/adminAccess.ts";
import { IconAdmin, IconInstance, IconSettings, IconSnippets } from "./icons.tsx";
import type { IconComponent } from "./ui.tsx";

export interface Destination {
  to: string;
  label: string;
  icon: IconComponent;
}

/** The settings menu's links, in order. */
const SETTINGS_DESTINATIONS: readonly Destination[] = [
  { to: "/settings", label: "Settings", icon: IconSettings },
  { to: "/snippets", label: "Snippets", icon: IconSnippets },
];

/** Administration links, each shown only to someone who may open it (lib/adminAccess.ts). */
const ADMIN_DESTINATIONS: Record<AdminLink, Destination> = {
  team: { to: "/team", label: "Manage team", icon: IconAdmin },
  instance: { to: "/admin", label: "Instance Admin", icon: IconInstance },
  admin: { to: "/admin", label: "Admin", icon: IconAdmin },
};

export function settingsDestinations(scope: AdminScope): readonly Destination[] {
  return [...SETTINGS_DESTINATIONS, ...adminLinks(scope).map((link) => ADMIN_DESTINATIONS[link])];
}

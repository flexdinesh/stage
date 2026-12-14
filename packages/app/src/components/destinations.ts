// Navigation destinations shared by the shell (components/Layout.tsx, components/SettingsMenu.tsx) and the pages that list them.

import { adminLinks, type AdminLink, type AdminScope } from "../lib/adminAccess.ts";
import { IconAdmin, IconFolder, IconInstance, IconSettings, IconSnippets } from "./icons.tsx";
import type { IconComponent } from "./ui.tsx";

export interface Destination {
  to: string;
  label: string;
  icon: IconComponent;
}

/** The settings menu's links (laptop sidebar cog), in order. */
const SETTINGS_DESTINATIONS: readonly Destination[] = [
  { to: "/settings", label: "Settings", icon: IconSettings },
  { to: "/snippets", label: "Snippets", icon: IconSnippets },
];

/** Pages behind the phone tab bar's More tab; More stays highlighted on each. Projects leads: the phone has no sidebar list. */
const MORE_DESTINATIONS: readonly Destination[] = [{ to: "/projects", label: "Projects", icon: IconFolder }, ...SETTINGS_DESTINATIONS];

/** Administration links, each shown only to someone who may open it (lib/adminAccess.ts). */
const ADMIN_DESTINATIONS: Record<AdminLink, Destination> = {
  team: { to: "/team", label: "Manage team", icon: IconAdmin },
  instance: { to: "/admin", label: "Instance Admin", icon: IconInstance },
  admin: { to: "/admin", label: "Admin", icon: IconAdmin },
};

const withAdmin = (base: readonly Destination[], scope: AdminScope): readonly Destination[] =>
  [...base, ...adminLinks(scope).map((link) => ADMIN_DESTINATIONS[link])];

export function settingsDestinations(scope: AdminScope): readonly Destination[] {
  return withAdmin(SETTINGS_DESTINATIONS, scope);
}

export function moreDestinations(scope: AdminScope): readonly Destination[] {
  return withAdmin(MORE_DESTINATIONS, scope);
}

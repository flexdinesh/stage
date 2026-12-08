// Navigation destinations shared by the shell (components/Layout.tsx, components/SettingsMenu.tsx) and the pages that list them.

import { IconAdmin, IconFolder, IconSettings, IconSnippets } from "./icons.tsx";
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

const ADMIN_DESTINATION: Destination = { to: "/admin", label: "Admin", icon: IconAdmin };

export function settingsDestinations(admin: boolean): readonly Destination[] {
  return admin ? [...SETTINGS_DESTINATIONS, ADMIN_DESTINATION] : SETTINGS_DESTINATIONS;
}

export function moreDestinations(admin: boolean): readonly Destination[] {
  return admin ? [...MORE_DESTINATIONS, ADMIN_DESTINATION] : MORE_DESTINATIONS;
}

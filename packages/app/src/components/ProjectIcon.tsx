import { useQuery } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import type { ProjectIconData } from "../api/types.ts";
import { useApi } from "../platform/context.tsx";
import { useCatalogProject } from "./Scope.tsx";

export const projectColors = Object.entries({
  Slate: "#475569", Cobalt: "#1d4ed8", Violet: "#6d28d9", Rose: "#be123c",
  Ember: "#c2410c", Moss: "#3f6212", Teal: "#0f766e",
}).map(([name, fill]) => ({ value: name.toLowerCase(), name, fill, fg: "#fff" }));

export function defaultIcon(id: number, title: string) {
  const initial = Array.from(title.trim())[0] ?? "?";
  return { initials: Array.from(initial.toUpperCase())[0] ?? initial, color: projectColors[id % projectColors.length]?.value ?? "slate" };
}

// Each distinct image loads once through the host's authenticated transport.
// An unsupported or unreadable image leaves the project initial in place.
function CatalogImage({ id, imageKey, fallback }: { id: number; imageKey: string; fallback: ReactNode }) {
  const api = useApi();
  const image = useQuery({
    queryKey: ["project-icon", id, imageKey],
    queryFn: ({ signal }) => api.projectIconImage(id, imageKey, signal),
    staleTime: Infinity,
    retry: false,
  });
  const [failed, setFailed] = useState(false);
  return image.data === undefined || failed ? fallback : (
    <img src={image.data.image} alt="" className="size-full bg-white object-contain" onError={() => setFailed(true)} />
  );
}

/** Decorative: the visible project name always accompanies this mark. */
export function ProjectIcon({ id, title, size = 16, preview, upload }: {
  id: number;
  title: string;
  size?: 16 | 24 | 48;
  /** null previews the generated initial, undefined follows the saved choice. */
  preview?: ProjectIconData | null;
  upload?: string | undefined;
}) {
  const group = useCatalogProject(id);
  const icon = preview === undefined ? group?.icon ?? group?.automaticIcon : preview;
  const base = defaultIcon(id, title);
  const letters = icon?.initials ?? base.initials;
  const background = projectColors.find((c) => c.value === (icon?.color ?? base.color))?.fill;
  const count = Array.from(letters).length;
  const fontSize = Math.round(size * (count === 1 ? 0.58 : count === 2 ? 0.45 : 0.34));
  return (
    <span aria-hidden="true" className="inline-grid shrink-0 place-items-center overflow-hidden align-middle font-sans leading-none font-semibold tracking-normal text-white outline -outline-offset-1 outline-line"
      style={{ width: size, height: size, background, fontSize, borderRadius: size > 24 ? 6 : 4 }}>
      {upload !== undefined ? <img src={upload} alt="" className="size-full bg-white object-contain" /> :
        icon?.imageKey === undefined ? letters : <CatalogImage key={icon.imageKey} id={id} imageKey={icon.imageKey} fallback={letters} />}
    </span>
  );
}

import { useQuery } from "@tanstack/react-query";
import type { HostServerEntry } from "../platform/index.ts";
import { useApi } from "../platform/context.tsx";
import { useHostServers } from "./hostState.ts";
import { HERE, linkHome, type LinkHome, type StageRef } from "./refs.ts";

const NONE: readonly HostServerEntry[] = [];

/** `linkHome` for this page; a link naming an installation is not `here` until this server said its own. */
export function useLinkHome(link: { ref: StageRef; href: string } | null): LinkHome {
  const api = useApi();
  const { servers } = useHostServers();
  const status = useQuery({
    queryKey: ["installation"],
    queryFn: api.accessStatus,
    enabled: link?.ref.server !== undefined,
    staleTime: Infinity,
    refetchInterval: false,
  });
  return link === null ? HERE : linkHome(link.ref, link.href, status.data?.installationId ?? null, servers ?? NONE);
}

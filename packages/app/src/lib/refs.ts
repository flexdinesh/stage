/**
 * Stage links: copyable task, tree, schedule, note, project and journal-entry references and recognition of those and
 * historical session links. Agents resolve the same links with `context_read` (server/internal/refs); the host is ignored
 * there and here, because one stage is reached at several addresses (loopback, tailnet, phone). The desktop's deep
 * links (`stage://tasks/12`, one scheme per installation identity) read the same.
 *
 * A link may name its team (Teams v1): `/t/<team id>/` directly before the kind (`/t/5/tasks/12`,
 * `stage://t/5/tasks/12`). It parses as `team`; a malformed qualifier is not a stage link. A qualified link only
 * resolves in that team (`inLinkTeam`); an unqualified one resolves in the current team.
 */
import type { HostServerEntry } from "../platform/index.ts";

/** `server`: the installation id a deep link names (`?server=`); the record is on that server only. */
type Qualified = { team?: number; server?: string };

export type StageRef = Qualified &
  (
    | { kind: "task"; id: number }
    | { kind: "tree"; id: number }
    | { kind: "schedule"; id: number }
    | { kind: "note"; id: number }
    | { kind: "project"; id: number }
    | { kind: "journal"; owner: "task" | "tree"; ownerId: number; entryId: number }
    | { kind: "session"; id: string; connectionId?: number }
  );

/**
 * Whether ref may resolve against the current team's data (`null`: no team, as on personal and pre-Teams servers).
 * A link qualified for another team, or any qualified link without a current team, must not read cached records
 * keyed by ID alone.
 */
export function inLinkTeam(ref: StageRef, team: number | null): boolean {
  return ref.team === undefined || ref.team === team;
}

/** Turns an app path into the copyable link (the platform's `links.stageLink`). */
export type StageLink = (path: string) => string;

export const taskUrl = (link: StageLink, id: number) => link(`/tasks/${id}`);

export const treeUrl = (link: StageLink, id: number) => link(`/trees/${id}`);

export const scheduleUrl = (link: StageLink, id: number) => link(`/schedules/${id}`);

export const noteUrl = (link: StageLink, id: number) => link(`/notes/${id}`);

export const projectUrl = (link: StageLink, id: number) => link(`/projects/${id}`);

/** A journal entry on its owner's page: `/tasks/12?entry=45` or `/trees/4?entry=45`. */
export const journalEntryUrl = (link: StageLink, owner: "task" | "tree", ownerId: number, entryId: number) =>
  link(`/${owner}s/${ownerId}?entry=${entryId}`);

/** Desktop deep-link schemes: `stage:` and developer identities' `stage-<suffix>:`. */
const DEEP_LINK = /^stage(-[a-z0-9-]+)?:$/;

const ID = /^[1-9]\d{0,15}$/;

/** A numbered kind's path segment (`tasks`), or null. */
function numbered(seg: string): "task" | "tree" | "schedule" | "note" | "project" | null {
  switch (seg) {
    case "tasks":
      return "task";
    case "trees":
      return "tree";
    case "schedules":
      return "schedule";
    // Notes were goals (ADR 0043): an old link is the note with its number.
    case "notes":
    case "goals":
      return "note";
    case "projects":
      return "project";
  }
  return null;
}

/**
 * An http(s) URL whose path ends in tasks/<n>, trees/<n> or sessions/<id>, or is exactly schedules/<n>,
 * notes/<n> or projects/<n>, on any host, or a desktop deep link (`stage://tasks/<n>`, where the host is the kind, or `stage://localhost/tasks/<n>`); else
 * null. A task or tree link with `?entry=<n>` names that journal entry. `t/<team id>/` before the kind names the
 * link's team (a malformed one: null).
 */
export function parseStageRef(href: string): StageRef | null {
  let u: URL;
  try {
    u = new URL(href);
  } catch {
    return null;
  }
  let segs = u.pathname.split("/").filter((s) => s !== "");
  const deep = DEEP_LINK.test(u.protocol);
  if (deep) {
    const host = u.hostname.toLowerCase();
    if (host !== "" && host !== "localhost") segs = [host, ...segs];
  } else if (u.protocol !== "http:" && u.protocol !== "https:") return null;
  if (segs.length < 2) return null;
  // k: the kind segment's index (sessions under connections/<id>/ start two earlier).
  const last = segs.length - 2;
  const seg = segs[last] ?? "";
  const raw = segs[last + 1] ?? "";
  const underConnection = seg === "sessions" && segs.at(-4) === "connections";
  const k = underConnection ? last - 2 : last;
  let team: number | undefined;
  if (k >= 2 && segs[k - 2] === "t") {
    const id = segs[k - 1] ?? "";
    if (!ID.test(id)) return null;
    team = Number(id);
  }
  // Deep links are the whole path (after a qualifier); web links may sit under a proxy sub-path.
  const whole = k === (team === undefined ? 0 : 2);
  if (deep && !whole) return null;
  const server = deep ? u.searchParams.get("server") : null;
  const q: Qualified = { ...(team === undefined ? {} : { team }), ...(server === null || server === "" ? {} : { server }) };
  const kind = numbered(seg);
  if (kind !== null) {
    // Schedule, note and project links are the whole path, so other sites' `/orgs/x/projects/3` stay plain.
    if (!ID.test(raw) || ((kind === "schedule" || kind === "note" || kind === "project") && !whole)) return null;
    const id = Number(raw);
    const entry = u.searchParams.get("entry");
    if ((kind === "task" || kind === "tree") && entry !== null && ID.test(entry))
      return { kind: "journal", owner: kind, ownerId: id, entryId: Number(entry), ...q };
    return { kind, id, ...q };
  }
  if (seg === "sessions") {
    try {
      const id = decodeURIComponent(raw);
      if (!id) return null;
      if (underConnection) {
        const connectionId = Number(segs.at(-3));
        return Number.isSafeInteger(connectionId) && connectionId > 0 ? { kind: "session", id, connectionId, ...q } : null;
      }
      return { kind: "session", id, ...q };
    } catch {
      return null;
    }
  }
  return null;
}

/** A pasted link: a bare URL or the Markdown link "Copy link" and agents write. */
export function parsePastedLink(text: string): { ref: StageRef; href: string } | null {
  const [part, ...rest] = splitStageRefs(text.trim());
  return part?.kind === "ref" && rest.length === 0 ? { ref: part.ref, href: part.href } : null;
}

/** The app path a link opens; null for a session that names no connection. */
export function refPath(ref: StageRef): string | null {
  const team = ref.team === undefined ? "" : `/t/${ref.team}`;
  switch (ref.kind) {
    case "journal":
      return `${team}/${ref.owner}s/${ref.ownerId}?entry=${ref.entryId}`;
    case "session":
      return ref.connectionId === undefined ? null : `${team}/connections/${ref.connectionId}/sessions/${encodeURIComponent(ref.id)}`;
    default:
      return `${team}/${ref.kind}s/${ref.id}`;
  }
}

/** What a link names, in words: "task #12". */
export function refName(ref: StageRef): string {
  switch (ref.kind) {
    case "journal":
      return `journal entry #${ref.entryId}`;
    case "session":
      return "session";
    default:
      return `${ref.kind} #${ref.id}`;
  }
}

export type TextPart = { kind: "text"; text: string } | { kind: "ref"; ref: StageRef; text: string; href: string };

// A markdown link (label may hold escaped brackets) or a bare http(s) or stage deep-link URL.
const LINK =
  /\[((?:\\.|[^\]\\\n])*)\]\(((?:https?|stage(?:-[a-z0-9-]+)?):\/\/[^\s)]+)\)|(?:https?|stage(?:-[a-z0-9-]+)?):\/\/[^\s<>()[\]"'`]+/gi;
const TRAILING = /[.,;:!?]+$/;

/** Split plain text (a prompt, a handoff block) into text and stage-link parts; other links stay text. */
export function splitStageRefs(text: string): TextPart[] {
  const out: TextPart[] = [];
  let last = 0;
  const push = (t: string) => {
    if (t === "") return;
    const prev = out[out.length - 1];
    if (prev?.kind === "text") prev.text += t;
    else out.push({ kind: "text", text: t });
  };
  for (const m of text.matchAll(LINK)) {
    const start = m.index;
    let raw = m[0];
    const mdHref = m[2];
    let href = mdHref ?? raw;
    if (mdHref === undefined) {
      const trail = TRAILING.exec(raw)?.[0] ?? "";
      raw = raw.slice(0, raw.length - trail.length);
      href = raw;
    }
    const ref = parseStageRef(href);
    if (ref === null) continue;
    push(text.slice(last, start));
    out.push({ kind: "ref", ref, text: raw, href });
    last = start + raw.length;
  }
  push(text.slice(last));
  return out;
}

/** `here`: the link may resolve on this server. Otherwise `name` is the saved server it belongs to, null when unknown. */
export type LinkHome = { here: true } | { here: false; name: string | null };

export const HERE: LinkHome = { here: true };

/**
 * A link that names an installation belongs to that server only. A web link names none: it is another server's only
 * when a saved server answers at its address, because one server is reached at several.
 */
export function linkHome(ref: StageRef, href: string, installation: string | null, servers: readonly HostServerEntry[]): LinkHome {
  if (ref.server !== undefined) {
    if (ref.server === installation) return HERE;
    const saved = servers.find((s) => s.installation === ref.server);
    return saved?.active === true ? HERE : { here: false, name: saved?.name ?? null };
  }
  const origin = /^https?:/i.test(href) ? new URL(href).origin : null;
  const saved = origin === null ? [] : servers.filter((s) => s.url === origin || s.publicUrl === origin);
  const [first] = saved;
  return first === undefined || saved.some((s) => s.active) ? HERE : { here: false, name: first.name };
}

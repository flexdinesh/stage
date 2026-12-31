// A project named anywhere (DESIGN.md "The Project Glyph Rule"): the project glyph, then the name in Ink Text, kept on
// one line. The glyph marks it as its own target, so a linked name underlines on hover only, inside rows too.
import { Fragment } from "react";
import { IconProject } from "./icons.tsx";
import { ProjectIcon } from "./ProjectIcon.tsx";
import { TextLink, cx } from "./ui.tsx";

/** A project to name; `id` null names it without a link or icon (several projects, a deleted one, or an older server). */
export interface ProjectRefLike {
  id: number | null;
  title: string;
}

/**
 * The project glyph, then each project's name (several joined by a Slate comma), linked to the project page unless
 * `link` is false or a project has no id. Like MachineName its baseline is the name's, so it sits on the line's
 * baseline with no vertical-align nudge. `linkClassName` lifts the links above a row's target (`rowLiftClass`).
 * `wrap` lets long names wrap anywhere instead of cutting with an ellipsis. `compact` counts several projects
 * (`2 projects`, unlinked, the names in its title) where a line has no room for them. `title` false leaves the
 * tooltip to an enclosing element. `onNavigate` runs when a link is followed (a drawer closes itself). Nothing for no
 * projects.
 */
export function ProjectLabel({
  projects,
  link = true,
  linkClassName,
  onNavigate,
  wrap = false,
  compact = false,
  title = true,
  className,
}: {
  projects: readonly ProjectRefLike[];
  link?: boolean;
  linkClassName?: string | undefined;
  onNavigate?: (() => void) | undefined;
  wrap?: boolean;
  compact?: boolean;
  title?: boolean;
  className?: string | undefined;
}) {
  if (projects.length === 0) return null;
  const all = projects.map((p) => p.title).join(", ");
  const counted = compact && projects.length > 1;
  return (
    <span title={title ? all : undefined} className={cx("inline-flex max-w-full items-center gap-1 text-fg", !wrap && "whitespace-nowrap", className)}>
      {counted ? <IconProject /> : null}
      <span className="sr-only">{projects.length === 1 ? "Project:" : "Projects:"} </span>
      <span className={cx("min-w-0 self-baseline", wrap ? "[overflow-wrap:anywhere]" : "truncate")}>
        {counted ? (
          <>
            <span aria-hidden>{projects.length} projects</span>
            <span className="sr-only">{all}</span>
          </>
        ) : projects.map((p, i) => (
          <Fragment key={p.id ?? `title:${p.title}`}>
            {i === 0 ? null : <span className="text-muted">, </span>}
            <span className="relative -top-px mr-1 inline-flex align-middle">
              {p.id === null ? <IconProject /> : <ProjectIcon id={p.id} title={p.title} />}
            </span>
            {link && p.id !== null ? (
              <TextLink to={`/projects/${p.id}`} onClick={onNavigate} {...(linkClassName === undefined ? {} : { className: linkClassName })}>
                {p.title}
              </TextLink>
            ) : (
              p.title
            )}
          </Fragment>
        ))}
      </span>
    </span>
  );
}

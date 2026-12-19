import { Fragment, useContext, useEffect, type ReactNode } from "react";
import { Link, NavLink } from "react-router";
import { scopedPageName } from "../../lib/history.ts";
import { useBoot } from "../boot/BootContext.ts";
import { IconFilter } from "../icons.tsx";
import { NavLabelContext, type TrailSegment } from "../navContext.ts";
import { PhoneActionBar } from "./phone.tsx";
import { PhonePagesContext } from "./phonePages.ts";
import { cx } from "./cx.ts";

/** Bordered panel with an uppercase mono header bar. `flush` drops body padding (for row lists). */
export function Panel({
  title,
  meta,
  actions,
  flush = false,
  fill = false,
  collapsed = false,
  scroll = false,
  className,
  children,
}: {
  title?: ReactNode;
  meta?: ReactNode;
  actions?: ReactNode;
  flush?: boolean;
  /** Body stretches to the panel height (e.g. a grid row set by a taller sibling). */
  fill?: boolean;
  /** Header only; the body is not rendered. */
  collapsed?: boolean;
  /** Under a max height (set via `className`), the header stays and the body scrolls. */
  scroll?: boolean;
  className?: string | undefined;
  children: ReactNode;
}) {
  const hasHeader = title !== undefined || actions !== undefined || meta !== undefined;
  return (
    <section className={cx("page-panel min-w-0 overflow-clip rounded-panel border border-line bg-surface", (fill || scroll) && "flex flex-col", className)}>
      {hasHeader ? <PanelHeader title={title} meta={meta} actions={actions} ruled={!collapsed} {...(scroll ? { className: "shrink-0" } : {})} /> : null}
      {collapsed ? null : (
        <div className={cx(!flush && "p-3", fill && "flex flex-1 flex-col", scroll && "min-h-0 overflow-y-auto overscroll-contain")}>{children}</div>
      )}
    </section>
  );
}

/**
 * The Bench Gray header bar of a Panel (or of a panel-like surface: a popover, a drawer section): uppercase mono
 * title in Ink, mono meta beside it, actions right. `ruled` draws the hairline under it.
 */
export function PanelHeader({
  title,
  meta,
  actions,
  ruled = true,
  as: Heading = "h2",
  className,
}: {
  title?: ReactNode;
  meta?: ReactNode;
  actions?: ReactNode;
  ruled?: boolean;
  as?: "h2" | "h3";
  className?: string;
}) {
  return (
    <div className={cx("relative flex min-h-8 flex-wrap items-center gap-x-2 gap-y-1 bg-panel px-3 py-1", ruled && "border-b border-line", className)}>
      {title === undefined ? null : <Heading className="label-caps text-label-head text-fg [text-box:trim-both_cap_alphabetic]">{title}</Heading>}
      {meta === undefined ? null : <span className="block font-mono text-meta-sm text-muted [text-box:trim-both_cap_alphabetic]">{meta}</span>}
      {actions === undefined ? null : <div className="relative ml-auto flex flex-wrap items-center gap-1.5">{actions}</div>}
    </div>
  );
}

export interface TabNavItem {
  to: string;
  label: string;
  /** Match the path exactly (the index tab), not as a prefix. */
  end?: boolean;
  /** A square after the label (a tab whose content needs attention). */
  marker?: ReactNode;
  /** Art before the label (the Session tab's harness mark). */
  icon?: ReactNode;
}

/**
 * A page's sub-navigation as links (Settings: General, Connections, Notifications): boxed mono caps cells, the current
 * one with Ink text and a 2px Ink underline. Phone: equal cells across the full width.
 */
export function TabNav({ label, items, sheet = false, className }: {
  label: string;
  items: readonly TabNavItem[];
  /** Below 1024px, under a stacked page's header: the cells run to the sheet's sides on one rule, with no box. */
  sheet?: boolean;
  className?: string;
}) {
  return (
    <nav aria-label={label} className={cx("flex", sheet ? "-mx-3 -mt-4 mb-4 border-b border-line-strong md:-mx-5 md:-mt-6" : "max-w-full rounded-control border border-line-strong bg-surface md:w-fit", className)}>
      {items.map((t) => (
        <NavLink
          key={t.to}
          to={t.to}
          end={t.end === true}
          className={({ isActive }) =>
            cx(
              "flex h-11 min-w-0 flex-1 items-center justify-center gap-2 px-1 font-mono text-meta-sm tracking-[0.04em] whitespace-nowrap uppercase transition-colors duration-150 focus-visible:z-10",
              sheet ? "focus-visible:-outline-offset-2" : "border-r border-line-strong first:rounded-l-control-inner last:rounded-r-control-inner last:border-r-0 md:h-[calc(var(--control-h)+2px)] md:flex-none md:px-4 md:tracking-[0.1em]",
              isActive ? "bg-bg text-fg shadow-[inset_0_-2px_var(--fg)]" : "text-muted hover:bg-panel hover:text-fg",
            )
          }
        >
          {t.icon}
          <span className="min-w-0 truncate">{t.label}</span>
          {t.marker}
        </NavLink>
      ))}
    </nav>
  );
}

/** A page section's heading outside a Panel (Dashboard "In flight"): title size, mono meta beside it, actions right. */
export function SectionHeading({
  id,
  title,
  meta,
  actions,
  className,
}: {
  /** For `aria-labelledby` on the section. */
  id?: string;
  title: ReactNode;
  meta?: ReactNode;
  actions?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cx("mb-2 flex flex-wrap items-baseline gap-x-3 gap-y-1", className)}>
      <h2 id={id} className="text-title font-semibold">
        {title}
      </h2>
      {meta === undefined ? null : <span className="font-mono text-meta text-muted">{meta}</span>}
      {actions === undefined ? null : <div className="ml-auto flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}

/** A group's label inside a panel body or drawer ("Needs", "Add note", "This device"): uppercase mono Slate. */
export function SubHeading({
  id,
  title,
  meta,
  actions,
  className,
}: {
  /** For `aria-labelledby` on the group. */
  id?: string;
  title: ReactNode;
  meta?: ReactNode;
  actions?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cx("flex min-h-6 flex-wrap items-center gap-x-2 gap-y-1", className)}>
      <h3 id={id} className="label-caps">
        {title}
      </h3>
      {meta === undefined ? null : <span className="font-mono text-meta-sm text-muted">{meta}</span>}
      {actions === undefined ? null : <div className="ml-auto flex flex-wrap items-center gap-1.5">{actions}</div>}
    </div>
  );
}

/** A page's location as links ("stage / nav-history / task 12"); the last step is the current page. */
export function Trail({ segments, linkClass }: { segments: readonly TrailSegment[]; linkClass: string }) {
  return segments.map((s, i) => (
    <Fragment key={`${i}:${s.label}`}>
      {i === 0 ? null : <span aria-hidden> / </span>}
      {s.to === undefined ? (
        <span className={i === segments.length - 1 ? "text-fg" : undefined}>
          <TrailLabel segment={s} />
        </span>
      ) : (
        <Link to={s.to} className={linkClass}>
          <TrailLabel segment={s} />
        </Link>
      )}
    </Fragment>
  ));
}

/**
 * A step's glyph (when it has one) and its label, the glyph 4px before the label, centred on the line. The glyph stays
 * on one line with the label's first word; a long label (a tree title) still wraps after it.
 */
function TrailLabel({ segment }: { segment: TrailSegment }) {
  if (segment.icon === undefined) return segment.label;
  const space = segment.label.indexOf(" ");
  const first = space === -1 ? segment.label : segment.label.slice(0, space);
  return (
    <>
      <span className="whitespace-nowrap">
        <span className="mr-1 inline-flex h-lh items-center align-top">{segment.icon}</span>
        {first}
      </span>
      {space === -1 ? null : segment.label.slice(space)}
    </>
  );
}

/**
 * A stacked page's title, laid over its sheet's header (PhoneShell draws the bar and Close): up to two lines, clear of
 * the page menu and Close.
 */
export const SHEET_TITLE =
  "max-lg:fixed max-lg:top-(--phone-strip) max-lg:right-24 max-lg:left-4 max-lg:z-[43] max-lg:flex max-lg:h-[3.25rem] max-lg:items-center max-lg:gap-2 max-lg:text-body max-lg:leading-[1.2] max-lg:font-semibold max-lg:tracking-normal md:max-lg:left-6";

const metaLinkClass = "text-fg underline-offset-2 hover:underline";

/**
 * Page title, meta line and actions. `trail` is the page's location, at the start of the meta line. `name` names the
 * page in the history list and the tab title; it defaults to the title when that is a string, else the trail's last
 * step. `subtitle` is accepted as an alias of `meta`.
 */
export function PageHeader({
  title,
  name: givenName,
  projectTitle,
  meta,
  subtitle,
  actions,
  trail,
  titleAction,
  tools,
  metaOnPhone = true,
  tabRoot = false,
  glyph,
  number,
  tabs,
}: {
  title: ReactNode;
  /** The page's kind glyph (16px) and record number, before the title in a stacked page's header. */
  glyph?: ReactNode;
  number?: number;
  /** The page's tabs, right under a stacked page's header; the page places its own `TabNav` for laptop. */
  tabs?: { label: string; items: readonly TabNavItem[] };
  /**
   * A bottom-tab page (Dashboard, Tasks, Trees, Schedules): below 1024px the top strip names it and the sheet's first row
   * names the project, so the header takes no space there. The H1 and meta stay for screen readers; actions hide.
   */
  tabRoot?: boolean;
  /** Active filter on a list page. Keep the heading fixed and name the project in its summary and history. */
  projectTitle?: string | undefined;
  /** False hides the `//` meta line below 768px (a static page description that only costs phone space). */
  metaOnPhone?: boolean;
  /**
   * Controls beside the heading, outside it (a rename pencil, copy link, flag chips), so the heading's name stays the
   * title. They follow the heading's last word when it wraps. Laptop only: a stacked page has them in its menu.
   */
  titleAction?: ReactNode;
  /** Small page-level controls pinned top right of the title block (a More icon); they never wrap under it. */
  tools?: ReactNode;
  name?: string;
  meta?: ReactNode;
  subtitle?: ReactNode;
  actions?: ReactNode;
  trail?: readonly TrailSegment[];
}) {
  const note = useBoot()?.note ?? null;
  // A slow start says what it waits for in the meta line of the tab pages (Layout shows it elsewhere).
  const line = (tabRoot ? note : null) ?? meta ?? subtitle;
  const nameEntry = useContext(NavLabelContext);
  const name = givenName ?? (typeof title === "string" ? scopedPageName(title, projectTitle ?? null) : trail?.at(-1)?.label);
  useEffect(() => {
    if (name !== undefined) nameEntry?.(name);
  }, [name, nameEntry]);
  // Below 1024px every page off the tabs is a stacked sheet (PhoneShell) and its title is the sheet's header.
  const stacked = useContext(PhonePagesContext) && !tabRoot;
  const bare = line === undefined && trail === undefined;
  const headingType = "min-w-0 text-headline leading-tight font-bold tracking-[-0.025em] break-words text-balance";
  const block = (
    <div className={cx(tools === undefined && !tabRoot ? "min-w-0" : "min-w-0 flex-1", tabRoot && "max-lg:sr-only")}>
      {titleAction === undefined && !stacked ? <h1 className={headingType}>{title}</h1> : (
        // Inline, so the actions follow the title's last word when it wraps instead of the heading box's edge.
        <div className={cx(headingType, stacked && SHEET_TITLE)}>
          {stacked && glyph !== undefined ? <span className="flex shrink-0 lg:hidden">{glyph}</span> : null}
          {stacked && number !== undefined ? <span aria-hidden className="shrink-0 font-mono text-meta font-normal tracking-normal text-muted lg:hidden">#{number}</span> : null}
          <h1 className={cx("inline", stacked && "max-lg:line-clamp-2 max-lg:min-w-0")}>{title}</h1>
          <span className={cx("ml-1.5 items-center gap-1 align-middle text-base leading-none font-normal tracking-normal whitespace-nowrap", stacked ? "hidden lg:inline-flex" : "inline-flex")}>
            {titleAction}
          </span>
        </div>
      )}
      {tabRoot && (line !== undefined || projectTitle !== undefined) ? (
        <div className="mt-1 flex h-lh items-center gap-1.5 font-mono text-detail text-muted">
          {projectTitle === undefined ? <span className="font-bold text-fg">{"//"}</span> : (
            <>
              <IconFilter />
              <span className="flex min-w-0 max-w-[55%] shrink-0 gap-1.5 font-semibold text-fg" title={projectTitle}>
                <span className="truncate">{projectTitle}</span> only
              </span>
              {line === undefined ? null : "·"}
            </>
          )}
          <span className="truncate" title={typeof line === "string" ? line : undefined}>{line}</span>
        </div>
      ) : bare ? null : (
        <div className={cx("mt-1 font-mono text-detail text-muted", stacked && "max-lg:mt-0", !metaOnPhone && "max-md:hidden")}>
          <span className="font-bold text-fg">{"//"}</span>{" "}
          {trail === undefined ? null : (
            <span>
              <Trail segments={trail} linkClass={metaLinkClass} />
              {line === undefined ? null : " · "}
            </span>
          )}
          {line}
        </div>
      )}
    </div>
  );
  return (
    <>
    {stacked && tabs !== undefined ? <TabNav {...tabs} sheet className="lg:hidden" /> : null}
    <div className={cx("mb-4 flex flex-wrap items-end justify-between gap-3", (tabRoot || (stacked && bare)) && "max-lg:mb-0")}>
      {tools === undefined ? block : (
        <div className="flex min-w-0 flex-[1_1_20rem] items-start gap-3">
          {block}
          <div className={cx("flex shrink-0 items-center gap-1.5 pt-0.5", stacked && "max-lg:hidden")}>{tools}</div>
        </div>
      )}
      {actions === undefined ? null : (
        <div className={cx("flex flex-wrap items-center gap-2", tabRoot && "max-lg:hidden")}>{stacked ? <PhoneActionBar>{actions}</PhoneActionBar> : actions}</div>
      )}
    </div>
    </>
  );
}

/** Definition list grid; children are `<Detail>` rows. */
export function Details({ children }: { children: ReactNode }) {
  return <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1.5 text-small">{children}</dl>;
}

export function Detail({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-muted">{label}</dt>
      <dd className="min-w-0 font-mono text-detail break-words">{children}</dd>
    </>
  );
}

import { useCallback, useId, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { SEARCH_THRESHOLD, edgeIndex, filterOptions, pageIndex, stepIndex, typeaheadIndex, type ComboboxOption } from "../../lib/combobox.ts";
import { LIST_MAX_HEIGHT, LIST_MIN_HEIGHT, chooseSide, placeList, scrollForRoom, visibleArea, type ListSpace } from "../../lib/list-placement.ts";
import { scrollParent } from "../../lib/scroll-parent.ts";
import { IconCheck, IconChevronDown, IconSearch } from "../icons.tsx";
import { cx } from "./cx.ts";
import { controlClass } from "./form.tsx";
import { activeRowClass } from "./list.tsx";
import { SkeletonLine } from "./loading.tsx";
import { Highlight, KeyHints, surfaceClass } from "./overlay.tsx";
import { Chip } from "./tone.tsx";

export type { ComboboxOption };

/** Type-ahead keys within this long build one prefix. */
const TYPEAHEAD_MS = 500;
/** Height of the search field at the top of a list. */
const SEARCH_HEIGHT = 44;
/** Before a list has a place: laid out unseen, so its height can pick one. */
const MEASURING: CSSProperties = { visibility: "hidden", top: 0, left: 0, width: 280, maxHeight: LIST_MAX_HEIGHT };

const COARSE = "(pointer: coarse)";
function watchPointer(changed: () => void): () => void {
  const query = window.matchMedia(COARSE);
  query.addEventListener("change", changed);
  return () => query.removeEventListener("change", changed);
}
/** Whether a finger is the main pointer (phones, and tablets of any width), so focusing a text field calls up a keyboard. */
const useTouch = () => useSyncExternalStore(watchPointer, () => window.matchMedia(COARSE).matches);

function measure(anchor: HTMLElement): ListSpace {
  const rect = anchor.getBoundingClientRect();
  const { clientWidth: layoutWidth, clientHeight: layoutHeight } = document.documentElement;
  const vv = window.visualViewport;
  const focused = document.activeElement;
  const view = visibleArea({
    layoutHeight,
    visual: vv === null ? null : { top: vv.offsetTop, height: vv.height, scale: vv.scale },
    textFocused: focused instanceof HTMLInputElement || focused instanceof HTMLTextAreaElement || (focused instanceof HTMLElement && focused.isContentEditable),
  });
  return {
    anchorLeft: rect.left, anchorRight: rect.right, anchorTop: rect.top, anchorBottom: rect.bottom,
    viewTop: view.top, viewBottom: view.bottom, layoutWidth, layoutHeight,
  };
}

/** The part of the window a control's scroller shows it in. */
function scrollerBox(scroller: Element | null): { top: number; bottom: number } {
  if (scroller === null || scroller === document.scrollingElement) return { top: 0, bottom: document.documentElement.clientHeight };
  return scroller.getBoundingClientRect();
}

/** How far the form can still scroll up with the control in view. */
function scrollable(scroller: Element | null, space: ListSpace): number {
  if (scroller === null) return 0;
  const page = scroller === document.scrollingElement;
  // The page behind a drawer stays put.
  if (page && getComputedStyle(document.body).overflowY === "hidden") return 0;
  // A page's fixed top strip covers its upper edge, so the control stops well short of it.
  const top = page ? space.viewTop + (space.viewBottom - space.viewTop) / 5 : scrollerBox(scroller).top + 8;
  return Math.min(scroller.scrollHeight - scroller.clientHeight - scroller.scrollTop, space.anchorTop - top);
}

/**
 * The one dropdown (ARIA 1.2 combobox). Select-only (short lists): a button where Enter/Space/↓ open, typing jumps to
 * a match, Enter/Space commit. Searchable, with a mouse: an input where focus or click opens the list with the text
 * selected and typing filters. Searchable by touch, or inline: a button whose list has the search field on top, so a
 * keyboard comes up only for a tap on it; hardware keys typed on the button land there too. ↑↓ and Page Up/Down move,
 * Esc/Tab/blur restore the selection. Only listed, enabled values can be chosen.
 *
 * The list opens under the control and keeps its side until it closes (see `lib/list-placement.ts`).
 */
export function Combobox({
  id,
  value,
  onChange,
  options,
  pinned = [],
  searchable,
  placeholder,
  loading,
  emptyText = "No matches",
  listLabel,
  disabled = false,
  small = false,
  className,
  size,
  autoFocus = false,
  leading,
  showTag = false,
  renderDetail,
  footer,
  inline,
  need = false,
  display,
  "aria-label": ariaLabel,
}: {
  id?: string | undefined;
  value: string;
  onChange: (value: string) => void;
  /** The options in order (filtered with `filterOptions`), or a function ranking those matching `query` (`""` lists all). */
  options: readonly ComboboxOption[] | ((query: string) => ComboboxOption[]);
  /** Listed first while the query is empty (e.g. "All projects"). */
  pinned?: readonly ComboboxOption[] | undefined;
  /** Type to filter; defaults to lists longer than `SEARCH_THRESHOLD`. */
  searchable?: boolean | undefined;
  /** Shown when `value` matches no option. */
  placeholder?: string | undefined;
  /** What is still being read (for screen readers), while there is no selection to show: a bar fills the control. */
  loading?: string | undefined;
  emptyText?: ReactNode;
  listLabel: string;
  disabled?: boolean | undefined;
  /** Compact control for dense panels. */
  small?: boolean | undefined;
  className?: string | undefined;
  /** Intrinsic width in characters (where the layout does not stretch the input). */
  size?: number | undefined;
  /** Marks the control `data-autofocus` so an enclosing Drawer focuses it first. */
  autoFocus?: boolean | undefined;
  /** Shown before the selected label in a select-only trigger (e.g. a state marker). */
  leading?: ReactNode;
  /** A select-only trigger also shows the selected option's tag (e.g. a connection's machine). */
  showTag?: boolean | undefined;
  renderDetail?: (option: ComboboxOption) => ReactNode;
  /** A line under the options, above the key hints, e.g. a link to manage what the list offers. */
  footer?: ReactNode;
  /**
   * A box inside a mono meta line (a row's run line): `hover` reads as plain text until its row
   * (`group/row`) is hovered or it has focus, then shows a hairline box and chevron; `boxed` always shows them.
   */
  inline?: "hover" | "boxed" | undefined;
  /** An inline box that needs the user's input: dashed Waiting Yellow border, `need-fg` label and a square marker. */
  need?: boolean | undefined;
  /** An inline box's content in place of the selected label (e.g. a harness mark alone). */
  display?: ReactNode;
  "aria-label"?: string | undefined;
}) {
  const listId = useId();
  const panelId = `${listId}panel`;
  const inputRef = useRef<HTMLInputElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const buttonRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const footerRef = useRef<HTMLDivElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  /** Set on a pointer press that focuses the input, so its mouseup does not clear the text selection. */
  const focusingClick = useRef(false);
  /** Set when a key opened the list, so its search field takes focus once the list is placed. */
  const typing = useRef(false);
  /** Where the pointer last was over the open list. */
  const pointer = useRef<{ x: number; y: number } | null>(null);
  const typeahead = useRef({ text: "", at: 0 });
  const [open, setOpen] = useState(false);
  /** Typed text; null shows the selected option's label. */
  const [query, setQuery] = useState<string | null>(null);
  const [active, setActive] = useState(0);
  const [style, setStyle] = useState<CSSProperties | null>(null);

  const match = useMemo(
    () => (typeof options === "function" ? options : (q: string) => filterOptions(options, q)),
    [options],
  );
  const all = useMemo(() => [...pinned, ...match("")], [pinned, match]);
  const touch = useTouch();
  const search = searchable ?? all.length > SEARCH_THRESHOLD;
  /** Where typing goes: the control itself, or a field on top of the list. */
  const inField = search && !touch && inline === undefined;
  const inList = search && !inField;
  const selected = all.find((o) => o.value === value);
  const lead = leading ?? selected?.icon;
  const control = () => (inField ? inputRef.current : buttonRef.current);
  const typed = search ? (query ?? "") : "";
  const items = useMemo(() => (typed.trim() === "" ? all : match(typed)), [typed, all, match]);
  const index = Math.min(active, items.length - 1);
  const current = items[index];
  const optionId = (i: number) => `${listId}-${i}`;

  const openList = () => {
    setOpen(true);
    const at = all.findIndex((o) => o.value === value);
    setActive(at >= 0 ? at : Math.max(0, edgeIndex(all, "first")));
  };
  const close = useCallback(() => {
    setOpen(false);
    setQuery(null);
  }, []);
  const commit = (o: ComboboxOption) => {
    if (o.disabled === true) return;
    if (o.value !== value) onChange(o.value);
    leave();
  };
  /** Closes, giving focus back to the control when the list has it. */
  const leave = () => {
    if (panelRef.current?.contains(document.activeElement)) control()?.focus({ preventScroll: true });
    close();
  };
  /** Sends typed text to the list's search field. */
  const searchFor = (text: string) => {
    if (open) searchRef.current?.focus({ preventScroll: true });
    else {
      typing.current = true;
      setOpen(true);
    }
    setQuery(text);
    setActive(0);
  };

  useLayoutEffect(() => {
    const anchor = inField ? inputRef.current : buttonRef.current;
    const panel = panelRef.current;
    if (!open || anchor === null || panel === null) {
      setStyle(null);
      return;
    }
    pointer.current = null;
    const scroller = scrollParent(anchor);
    const want = panel.offsetHeight;
    /** Touch: scroll the form by the missing room, so the list stays under its control. A mouse's form never moves. */
    const makeRoom = (fixed: boolean): ListSpace => {
      const space = measure(anchor);
      const by = touch ? scrollForRoom(space, want, scrollable(scroller, space), fixed) : 0;
      if (by <= 0) return space;
      scroller?.scrollBy({ top: by, behavior: "instant" });
      // WebKit still reports the old position here; the scroll event measures again.
      return { ...space, anchorTop: space.anchorTop - by, anchorBottom: space.anchorBottom - by };
    };
    const opened = makeRoom(false);
    const side = chooseSide(opened, want);
    const place = (space: ListSpace) => {
      const box = placeList(space, side, inList ? LIST_MIN_HEIGHT + SEARCH_HEIGHT : LIST_MIN_HEIGHT);
      // Above the control, a list that shrank while filtering would pull its search field down.
      setStyle(side === "up" && inList ? { ...box, height: Math.min(want, box.maxHeight) } : box);
    };
    const update = () => place(measure(anchor));
    // Scrolling the list itself must not re-place it. A control scrolled out of sight takes its list along.
    const onScroll = (e: Event) => {
      if (e.target instanceof Node && panelRef.current?.contains(e.target)) return;
      const rect = anchor.getBoundingClientRect();
      const shown = scrollerBox(scroller);
      if (rect.bottom < shown.top || rect.top > shown.bottom) close();
      else update();
    };
    // The keyboard came up for the list's search field, or left.
    const onViewport = () => {
      if (side === "down" && document.activeElement === searchRef.current) place(makeRoom(true));
      else update();
    };
    // Safari can open a button by tap without focusing it, so blur alone cannot dismiss the list.
    const onOutside = (e: Event) => {
      const target = e.target;
      if (!(target instanceof Node) || anchor.contains(target) || panelRef.current?.contains(target)) return;
      close();
    };
    place(opened);
    const vv = window.visualViewport;
    document.addEventListener("pointerdown", onOutside, true);
    document.addEventListener("focusin", onOutside, true);
    window.addEventListener("scroll", onScroll, true);
    window.addEventListener("resize", update);
    vv?.addEventListener("resize", onViewport);
    vv?.addEventListener("scroll", update);
    return () => {
      document.removeEventListener("pointerdown", onOutside, true);
      document.removeEventListener("focusin", onOutside, true);
      window.removeEventListener("scroll", onScroll, true);
      window.removeEventListener("resize", update);
      vv?.removeEventListener("resize", onViewport);
      vv?.removeEventListener("scroll", update);
    };
  }, [open, close, inField, inList, touch]);

  const placed = style !== null;
  // With a mouse the list's search field takes focus on opening; by touch only a tap or a typed key brings it.
  useLayoutEffect(() => {
    if (!placed) return;
    if (inList && (!touch || typing.current)) searchRef.current?.focus({ preventScroll: true });
    typing.current = false;
  }, [placed, inList, touch]);

  // Keep the active row in view when it changes, without touching the list's scroll otherwise. Opening centers it.
  const shown = useRef(false);
  useLayoutEffect(() => {
    const box = listRef.current;
    const row = box?.children[index];
    const opening = !shown.current;
    shown.current = placed;
    if (!placed || box === null || !(row instanceof HTMLElement)) return;
    const end = row.offsetTop + row.offsetHeight;
    if (opening && end > box.clientHeight) box.scrollTop = row.offsetTop - (box.clientHeight - row.offsetHeight) / 2;
    else if (row.offsetTop < box.scrollTop) box.scrollTop = row.offsetTop;
    else if (end > box.scrollTop + box.clientHeight) box.scrollTop = end - box.clientHeight;
  }, [index, placed]);

  /** Keys both modes share; true when handled. */
  const navigate = (e: KeyboardEvent<HTMLElement>): boolean => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (e.altKey && open) {
        if (e.key === "ArrowUp") leave();
        return true;
      }
      if (!open) openList();
      else if (items.length > 0) setActive(stepIndex(items, index, e.key === "ArrowDown" ? 1 : -1));
      return true;
    }
    if (e.altKey) return false;
    if ((e.key === "Home" || e.key === "End") && open && items.length > 0) {
      e.preventDefault();
      setActive(Math.max(0, edgeIndex(items, e.key === "Home" ? "first" : "last")));
      return true;
    }
    if ((e.key === "PageDown" || e.key === "PageUp") && open && items.length > 0) {
      e.preventDefault();
      const box = listRef.current;
      const row = box?.children[index];
      const rows = box !== null && row instanceof HTMLElement ? Math.max(1, Math.floor(box.clientHeight / row.offsetHeight) - 1) : 1;
      setActive(pageIndex(items, index, e.key === "PageDown" ? rows : -rows));
      return true;
    }
    if (e.key === "Escape" && open) {
      // Close the list, not the drawer around it.
      e.preventDefault();
      e.stopPropagation();
      leave();
      return true;
    }
    if (e.key === "Tab" && open) {
      const link = footerRef.current?.querySelector("a");
      if (!e.shiftKey && link) {
        e.preventDefault();
        link.focus();
        return true;
      }
      // The list is portalled: tab on from the control, and back to it.
      if (e.shiftKey && panelRef.current?.contains(document.activeElement)) e.preventDefault();
      leave();
    }
    return false;
  };

  const onInputKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.ctrlKey || e.metaKey || navigate(e)) return;
    if (e.key === "Enter") {
      // Never submit the surrounding form from here.
      e.preventDefault();
      if (!open) openList();
      else if (current !== undefined) commit(current);
    }
  };

  const onButtonKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    if (e.ctrlKey || e.metaKey || navigate(e) || e.altKey) return;
    const now = Date.now();
    const ahead = typeahead.current;
    const building = ahead.text !== "" && now - ahead.at < TYPEAHEAD_MS;
    // Space continues a type-ahead prefix; otherwise it acts like Enter.
    if (e.key === "Enter" || (e.key === " " && !building)) {
      // Never click the button (that toggles) or submit the surrounding form.
      e.preventDefault();
      if (!open) openList();
      else if (current !== undefined) commit(current);
      return;
    }
    if (e.key.length !== 1) return;
    e.preventDefault();
    if (inList) {
      searchFor(typed + e.key);
      return;
    }
    const text = (building ? ahead.text : "") + e.key;
    typeahead.current = { text, at: now };
    const from = open ? index : all.findIndex((o) => o.value === value);
    const hit = typeaheadIndex(all, text, from);
    if (!open) setOpen(true);
    if (hit >= 0) setActive(hit);
    else if (!open) openList();
  };

  const panel = (
    <div
      ref={panelRef}
      id={panelId}
      role={inList ? "dialog" : undefined}
      aria-label={inList ? listLabel : undefined}
      style={style ?? MEASURING}
      className={cx("fixed z-[60] flex min-h-0 flex-col overflow-clip", surfaceClass)}
      // Keep focus (and any phone keyboard) where it is while picking.
      onMouseDown={(e) => {
        if (e.target !== searchRef.current) e.preventDefault();
      }}
    >
      {inList ? (
        <label className="flex h-11 shrink-0 cursor-text items-center gap-2 border-b border-line pr-3 pl-2.5 text-muted md:pointer-fine:h-9">
          <IconSearch size={14} />
          <input
            ref={searchRef}
            // Not a second combobox: VoiceOver would offer to close it.
            role="searchbox"
            type="text"
            aria-label={`Search ${listLabel.toLowerCase()}`}
            aria-autocomplete="list"
            aria-controls={listId}
            aria-activedescendant={current === undefined ? undefined : optionId(index)}
            autoComplete="off"
            autoCorrect="off"
            autoCapitalize="off"
            spellCheck={false}
            enterKeyHint="done"
            placeholder="Search"
            value={typed}
            // 16px by touch, so iOS does not zoom in on it.
            className="h-full min-w-0 flex-1 bg-transparent text-input text-fg outline-none placeholder:text-muted pointer-coarse:text-[16px]"
            onChange={(e) => {
              setQuery(e.target.value);
              setActive(0);
            }}
            onKeyDown={onInputKeyDown}
          />
        </label>
      ) : null}
      <span role="status" className="sr-only">
        {typed.trim() === "" ? "" : items.length === 0 ? "No matches" : items.length === 1 ? "1 match" : `${items.length} matches`}
      </span>
      <div
        ref={listRef}
        id={listId}
        role="listbox"
        aria-label={listLabel}
        className="relative min-h-0 flex-1 overscroll-contain overflow-y-auto py-1 empty:hidden"
      >
        {items.map((o, i) => (
          <div
            key={o.value}
            id={optionId(i)}
            role="option"
            aria-selected={i === index}
            aria-disabled={o.disabled === true ? true : undefined}
            onMouseMove={(e) => {
              // The list can come or scroll under a still pointer (a tap, arrow keys): only a pointer that moves hovers.
              const from = pointer.current;
              pointer.current = { x: e.clientX, y: e.clientY };
              if (from === null || (from.x === e.clientX && from.y === e.clientY)) return;
              if (o.disabled !== true) setActive(i);
            }}
            onClick={() => commit(o)}
            className={cx(
              "flex min-h-11 gap-2 py-2 pr-3 pl-2 md:pointer-fine:min-h-0 md:pointer-fine:py-1.5",
              o.disabled === true ? "cursor-default" : "cursor-pointer",
              i === index && o.disabled !== true && activeRowClass,
            )}
          >
            <span className={cx("flex h-5 w-3.5 shrink-0 items-center text-fg", o.detail === undefined && "self-center")}>
              {o.value === value && o.disabled !== true ? <IconCheck size={14} /> : null}
            </span>
            <span className="flex min-w-0 flex-1 flex-col justify-center gap-0.5">
              {/* The icon lines up with the label's letters, so they share a font size (MachineIcon). */}
              <span className="flex min-w-0 items-center gap-2 text-ui">
                {o.icon}
                <span className={cx("min-w-0 truncate", o.disabled === true ? "text-muted" : "text-fg")}>
                  <Highlight text={o.label} range={o.labelMatch} />
                </span>
                {o.chip === undefined && o.tag === undefined && o.aside === undefined && o.marks === undefined ? null : (
                  // Shrinks well before the label, so a long tag truncates instead of the label.
                  <span className="ml-auto flex min-w-0 shrink-[8] items-center gap-2">
                    {o.chip === undefined ? null : <Chip tone={o.chipTone ?? "plain"} className="shrink-0">{o.chip}</Chip>}
                    {o.tag === undefined ? null : (
                      <span className="flex min-w-0 items-center gap-1 font-mono text-meta text-muted">
                        {o.tagIcon}
                        <span className="min-w-0 truncate"><Highlight text={o.tag} range={o.tagMatch} /></span>
                      </span>
                    )}
                    {o.aside === undefined ? null : (
                      <span className="shrink-0 font-mono text-meta text-muted tabular-nums">
                        {o.asideLabel === undefined ? o.aside : (
                          <>
                            <span aria-hidden="true">{o.aside}</span>
                            <span className="sr-only">{o.asideLabel}</span>
                          </>
                        )}
                      </span>
                    )}
                    {o.marks === undefined ? null : <span className="flex shrink-0 items-center gap-1">{o.marks}</span>}
                  </span>
                )}
              </span>
              {renderDetail === undefined ? (o.detail === undefined ? null : o.detailIcon === undefined ? (
                <span className="truncate font-mono text-meta text-muted">
                  <Highlight text={o.detail} range={o.detailMatch} />
                </span>
              ) : (
                <span className="flex min-w-0 items-center gap-1 font-mono text-meta text-muted">
                  {o.detailIcon}
                  <span className="min-w-0 truncate"><Highlight text={o.detail} range={o.detailMatch} /></span>
                </span>
              )) : renderDetail(o)}
              {o.note === undefined ? null : <span className="text-small text-muted wrap-anywhere">{o.note}</span>}
            </span>
          </div>
        ))}
      </div>
      {items.length === 0 ? <p className="px-3 py-3 text-small text-muted md:pointer-fine:py-2">{emptyText}</p> : null}
      {footer === undefined ? null : (
        <div ref={footerRef}
          className="flex min-h-11 shrink-0 items-center gap-2 border-t border-line px-3 py-1.5 font-mono text-meta-sm text-muted md:pointer-fine:min-h-0"
          onKeyDown={(e) => {
            if (e.key !== "Tab" && e.key !== "Escape") return;
            // The popup is portalled. Resume the drawer's tab order from the control.
            if (e.shiftKey || e.key === "Escape") e.preventDefault();
            (e.shiftKey ? (searchRef.current ?? control()) : control())?.focus({ preventScroll: true });
            if (!e.shiftKey || e.key === "Escape") close();
          }}
        >
          {footer}
        </div>
      )}
      <KeyHints
        className="pointer-coarse:hidden"
        hints={[
          ["↑↓", "move"],
          ["↵", "select"],
          ["Esc", "close"],
        ]}
      />
    </div>
  );

  const toggle = () => {
    // Safari does not focus a tapped button. Focus here also dismisses a keyboard another field had up.
    buttonRef.current?.focus({ preventScroll: true });
    if (open) close();
    else openList();
  };
  const shared = {
    id,
    role: "combobox",
    "aria-label": ariaLabel,
    "aria-expanded": open,
    "aria-haspopup": inList ? "dialog" as const : "listbox" as const,
    "aria-controls": open ? (inList ? panelId : listId) : undefined,
    "aria-activedescendant": open && current !== undefined ? optionId(index) : undefined,
    disabled,
    "data-autofocus": autoFocus ? true : undefined,
  };

  if (loading !== undefined && selected === undefined) {
    return (
      <div id={id} role="status" className={cx(controlClass(small), "flex items-center", className)}>
        <SkeletonLine label={loading} className="w-32" />
      </div>
    );
  }
  return (
    <>
      {inField ? (
        <input
          {...shared}
          ref={inputRef}
          type="text"
          aria-autocomplete="list"
          autoComplete="off"
          autoCorrect="off"
          autoCapitalize="off"
          spellCheck={false}
          size={size}
          placeholder={placeholder}
          value={query ?? selected?.label ?? ""}
          className={cx(controlClass(small), "select-chevron cursor-pointer truncate pr-8 focus:cursor-text", className)}
          onPointerDown={(e) => {
            if (document.activeElement !== e.currentTarget) focusingClick.current = true;
            else if (!open) openList();
          }}
          onMouseUp={(e) => {
            if (!focusingClick.current) return;
            focusingClick.current = false;
            e.preventDefault();
          }}
          onFocus={(e) => {
            e.currentTarget.select();
            openList();
          }}
          onBlur={(e) => {
            focusingClick.current = false;
            if (!footerRef.current?.contains(e.relatedTarget)) close();
          }}
          onChange={(e) => {
            setQuery(e.target.value);
            setOpen(true);
            setActive(0);
          }}
          onKeyDown={onInputKeyDown}
        />
      ) : inline !== undefined ? (
        <button
          {...shared}
          ref={buttonRef}
          type="button"
          className={cx(
            "group/box inline-flex h-5 max-w-full min-w-0 cursor-pointer items-center gap-1 rounded-mark border px-1 align-middle font-mono text-meta whitespace-nowrap transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-fg disabled:cursor-default",
            need
              ? "border-dashed border-need text-need-fg"
              : open
                ? "border-fg bg-surface text-fg"
                : inline === "boxed"
                  ? "border-line-strong text-fg hover:border-fg"
                  : "border-transparent text-fg group-hover/row:border-line hover:border-line-strong! focus-visible:border-line-strong",
            className,
          )}
          onClick={toggle}
          onBlur={(e) => {
            if (!panelRef.current?.contains(e.relatedTarget)) close();
          }}
          onKeyDown={onButtonKeyDown}
        >
          {need ? <span aria-hidden="true" className="size-[7px] shrink-0 bg-need" /> : null}
          <span className="flex min-w-0 items-center gap-1 truncate">
            {display ?? (selected === undefined ? (placeholder ?? " ") : (
              <>
                {lead}
                <span className="min-w-0 truncate">{selected.label}</span>
              </>
            ))}
          </span>
          {/* Hover boxes sit in a line of text: no chevron, so they take the width of their words. */}
          {need || inline === "boxed" ? (
            <span aria-hidden="true" className="flex shrink-0 text-muted">
              <IconChevronDown size={11} />
            </span>
          ) : null}
        </button>
      ) : (
        <button
          {...shared}
          ref={buttonRef}
          type="button"
          className={cx(
            controlClass(small),
            "select-chevron min-w-0 cursor-pointer truncate pr-8 text-left disabled:cursor-default",
            className,
          )}
          onClick={toggle}
          onBlur={(e) => {
            if (!panelRef.current?.contains(e.relatedTarget)) close();
          }}
          onKeyDown={onButtonKeyDown}
        >
          {selected === undefined ? (
            <span className="text-muted">{placeholder ?? " "}</span>
          ) : showTag && selected.tag !== undefined ? (
            <span className="flex min-w-0 items-baseline gap-2">
              {lead === undefined ? null : <span className="flex self-center">{lead}</span>}
              <span className="min-w-0 truncate">{selected.label}</span>
              <span className="ml-auto flex min-w-0 items-center gap-1 self-center font-mono text-meta text-muted">
                {selected.tagIcon}
                <span className="min-w-0 truncate">{selected.tag}</span>
              </span>
            </span>
          ) : lead === undefined ? (
            selected.label
          ) : (
            <span className="flex min-w-0 items-center gap-2">
              {lead}
              <span className="min-w-0 truncate">{selected.label}</span>
            </span>
          )}
        </button>
      )}
      {open ? createPortal(panel, document.body) : null}
    </>
  );
}

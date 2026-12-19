import { useCallback, useId, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { SEARCH_THRESHOLD, edgeIndex, filterOptions, stepIndex, typeaheadIndex, type ComboboxOption } from "../../lib/combobox.ts";
import { IconCheck, IconChevronDown } from "../icons.tsx";
import { cx } from "./cx.ts";
import { controlClass } from "./form.tsx";
import { activeRowClass } from "./list.tsx";
import { SkeletonLine } from "./loading.tsx";
import { Highlight, KeyHints, surfaceClass } from "./overlay.tsx";
import { Chip } from "./tone.tsx";

export type { ComboboxOption };

const GAP = 4;
const EDGE = 8;
const MIN_WIDTH = 280;
const MAX_HEIGHT = 344;
/** Below this much room under the control, flip above when there is more room there. */
const FLIP_BELOW = 200;
/** Type-ahead keys within this long build one prefix. */
const TYPEAHEAD_MS = 500;

/** Fixed box under the control (above it near the bottom of the visible area, e.g. over a phone keyboard). */
function placement(anchor: HTMLElement): CSSProperties {
  const rect = anchor.getBoundingClientRect();
  const vv = window.visualViewport;
  const viewTop = vv?.offsetTop ?? 0;
  const viewBottom = viewTop + (vv?.height ?? window.innerHeight);
  const viewWidth = document.documentElement.clientWidth;
  const width = Math.min(Math.max(rect.width, MIN_WIDTH), viewWidth - 2 * EDGE);
  // Left-aligned with the control; right-aligned when wider than the room to its right.
  const left = rect.left + width <= viewWidth - EDGE ? rect.left : Math.max(EDGE, Math.min(rect.right, viewWidth - EDGE) - width);
  const spaceBelow = viewBottom - rect.bottom - GAP - EDGE;
  const spaceAbove = rect.top - GAP - EDGE - viewTop;
  if (spaceBelow < FLIP_BELOW && spaceAbove > spaceBelow) {
    const bottom = document.documentElement.clientHeight - rect.top + GAP;
    return { left, width, bottom, maxHeight: Math.min(MAX_HEIGHT, spaceAbove) };
  }
  return { left, width, top: rect.bottom + GAP, maxHeight: Math.min(MAX_HEIGHT, spaceBelow) };
}


/**
 * The one dropdown (ARIA 1.2 combobox). Searchable: an input where focus or click opens the list with the text
 * selected, typing filters, ↑↓ move, Enter commits, Esc/Tab/blur restore the selection. Select-only (short lists, no
 * phone keyboard): a button where Enter/Space/↓ open, typing jumps to a match, Enter/Space commit. Only listed,
 * enabled values can be chosen.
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
  /** Type-to-filter input; defaults to lists longer than `SEARCH_THRESHOLD`. */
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
   * A select-only box inside a mono meta line (a row's run line): `hover` reads as plain text until its row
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
  const inputRef = useRef<HTMLInputElement>(null);
  const buttonRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const footerRef = useRef<HTMLDivElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  /** Set on a pointer press that focuses the input, so its mouseup does not clear the text selection. */
  const focusingClick = useRef(false);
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
  const search = inline === undefined && (searchable ?? all.length > SEARCH_THRESHOLD);
  const selected = all.find((o) => o.value === value);
  const lead = leading ?? selected?.icon;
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
    close();
  };

  useLayoutEffect(() => {
    const anchor = search ? inputRef.current : buttonRef.current;
    if (!open || anchor === null) {
      setStyle(null);
      return;
    }
    const update = () => setStyle(placement(anchor));
    // Scrolling the list itself must not re-place it.
    const onScroll = (e: Event) => {
      if (e.target instanceof Node && panelRef.current?.contains(e.target)) return;
      update();
    };
    // Safari can open a button by tap without focusing it, so blur alone cannot dismiss the list.
    const onOutside = (e: Event) => {
      const target = e.target;
      if (!(target instanceof Node) || anchor.contains(target) || panelRef.current?.contains(target)) return;
      close();
    };
    update();
    const vv = window.visualViewport;
    document.addEventListener("pointerdown", onOutside, true);
    document.addEventListener("focusin", onOutside, true);
    window.addEventListener("scroll", onScroll, true);
    window.addEventListener("resize", update);
    vv?.addEventListener("resize", update);
    vv?.addEventListener("scroll", update);
    return () => {
      document.removeEventListener("pointerdown", onOutside, true);
      document.removeEventListener("focusin", onOutside, true);
      window.removeEventListener("scroll", onScroll, true);
      window.removeEventListener("resize", update);
      vv?.removeEventListener("resize", update);
      vv?.removeEventListener("scroll", update);
    };
  }, [open, close, search]);

  // Keep the active row in view when it changes, without touching the list's scroll otherwise.
  const placed = style !== null;
  useLayoutEffect(() => {
    const box = listRef.current;
    const row = box?.children[index];
    if (!placed || box === null || !(row instanceof HTMLElement)) return;
    if (row.offsetTop < box.scrollTop) box.scrollTop = row.offsetTop;
    else if (row.offsetTop + row.offsetHeight > box.scrollTop + box.clientHeight) {
      box.scrollTop = row.offsetTop + row.offsetHeight - box.clientHeight;
    }
  }, [index, placed]);

  /** Keys both modes share; true when handled. */
  const navigate = (e: KeyboardEvent<HTMLElement>): boolean => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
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
    if (e.key === "Escape" && open) {
      // Close the list, not the drawer around it.
      e.preventDefault();
      e.stopPropagation();
      close();
      return true;
    }
    if (e.key === "Tab" && open) {
      const link = footerRef.current?.querySelector("a");
      if (!e.shiftKey && link) {
        e.preventDefault();
        link.focus();
        return true;
      }
      close();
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
      style={style ?? undefined}
      className={cx("fixed z-[60] flex min-h-0 flex-col overflow-clip", surfaceClass)}
      // Keep focus (and any phone keyboard) on the control while picking.
      onMouseDown={(e) => e.preventDefault()}
    >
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
            onMouseMove={() => {
              if (o.disabled !== true) setActive(i);
            }}
            onClick={() => commit(o)}
            className={cx(
              "flex min-h-11 gap-2 py-2 pr-3 pl-2 md:min-h-0 md:py-1.5",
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
                {o.chip === undefined && o.tag === undefined && o.aside === undefined ? null : (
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
      {items.length === 0 ? <p className="px-3 py-3 text-small text-muted md:py-2">{emptyText}</p> : null}
      {footer === undefined ? null : (
        <div ref={footerRef}
          className="flex min-h-11 shrink-0 items-center gap-2 border-t border-line px-3 py-1.5 font-mono text-meta-sm text-muted md:min-h-0"
          onKeyDown={(e) => {
            if (e.key !== "Tab" && e.key !== "Escape") return;
            // The popup is portalled. Resume the drawer's tab order from the control.
            if (e.shiftKey || e.key === "Escape") e.preventDefault();
            (search ? inputRef : buttonRef).current?.focus();
            if (!e.shiftKey || e.key === "Escape") close();
          }}
        >
          {footer}
        </div>
      )}
      <KeyHints
        hints={[
          ["↑↓", "move"],
          ["↵", "select"],
          ["Esc", "close"],
        ]}
      />
    </div>
  );

  const shared = {
    id,
    role: "combobox",
    "aria-label": ariaLabel,
    "aria-expanded": open,
    "aria-controls": open ? listId : undefined,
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
      {search ? (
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
          aria-haspopup="listbox"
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
          onClick={() => (open ? close() : openList())}
          onBlur={(e) => {
            if (!footerRef.current?.contains(e.relatedTarget)) close();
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
          aria-haspopup="listbox"
          className={cx(
            controlClass(small),
            "select-chevron min-w-0 cursor-pointer truncate pr-8 text-left disabled:cursor-default",
            className,
          )}
          onClick={() => (open ? close() : openList())}
          onBlur={(e) => {
            if (!footerRef.current?.contains(e.relatedTarget)) close();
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
      {open && style !== null ? createPortal(panel, document.body) : null}
    </>
  );
}

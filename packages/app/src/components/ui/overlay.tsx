import {
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
  type RefObject,
} from "react";
import { createPortal } from "react-dom";
import { IconCheck, IconClose } from "../icons.tsx";
import { IconButton } from "./button.tsx";
import { cx } from "./cx.ts";
import { useKeyboardFit } from "./keyboard-fit.ts";
import { SheetGrip, bottomSheetClass, sheetHandle, useSheetDrag } from "./sheet.tsx";
import { Kbd } from "./tone.tsx";

const FOCUSABLE = 'a[href],button:not([disabled]),input:not([disabled]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])';

/** A floating surface's box (menus, popovers, listboxes): flat Paper with a Strong Hairline, never a shadow. */
export const surfaceClass = "rounded-panel border border-line-strong bg-surface text-fg";

// ---- Focus and dismissal ----

/**
 * Closes a non-modal surface on Esc (focus returns to the `returnFocusId` element), on a pointer press outside the
 * `insideId` element, and when focus leaves it by keyboard. `insideId` names the wrapper holding trigger and surface.
 */
export function useDismiss({
  open,
  onClose,
  insideId,
  returnFocusId,
}: {
  open: boolean;
  onClose: () => void;
  insideId: string;
  returnFocusId?: string;
}) {
  const onCloseRef = useRef(onClose);
  useEffect(() => {
    onCloseRef.current = onClose;
  });
  useEffect(() => {
    if (!open) return;
    const wrap = document.getElementById(insideId);
    function onKey(e: KeyboardEvent) {
      if (e.key !== "Escape") return;
      e.stopPropagation();
      onCloseRef.current();
      if (returnFocusId !== undefined) document.getElementById(returnFocusId)?.focus();
    }
    function onPointer(e: PointerEvent) {
      if (e.target instanceof Node && wrap?.contains(e.target) === true) return;
      onCloseRef.current();
    }
    // A click leaves no related target (WebKit does not focus clicked buttons), so outside clicks are the pointer
    // handler's; this one catches Tab moving focus out.
    function onFocusOut(e: FocusEvent) {
      if (e.relatedTarget instanceof Node && wrap?.contains(e.relatedTarget) !== true) onCloseRef.current();
    }
    document.addEventListener("keydown", onKey);
    document.addEventListener("pointerdown", onPointer);
    wrap?.addEventListener("focusout", onFocusOut);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("pointerdown", onPointer);
      wrap?.removeEventListener("focusout", onFocusOut);
    };
  }, [open, insideId, returnFocusId]);
}

/** Next index for a list key (wraps at both ends); null when the key is not a list key. */
export function rovingIndex(key: string, at: number, count: number): number | null {
  if (count === 0) return null;
  if (key === "ArrowDown") return at < 0 ? 0 : (at + 1) % count;
  if (key === "ArrowUp") return at < 0 ? count - 1 : (at - 1 + count) % count;
  if (key === "Home") return 0;
  if (key === "End") return count - 1;
  return null;
}

/**
 * Keydown handler for a list container: arrow keys (wrapping), Home and End move DOM focus among its enabled
 * `selector` items.
 */
export function rovingKeyDown(selector: string) {
  return (e: ReactKeyboardEvent<HTMLElement>) => {
    const items = [...e.currentTarget.querySelectorAll<HTMLElement>(selector)].filter((el) => !(el instanceof HTMLButtonElement && el.disabled));
    const at = items.findIndex((el) => el === document.activeElement);
    const next = rovingIndex(e.key, at, items.length);
    if (next === null) return;
    e.preventDefault();
    items[next]?.focus();
  };
}

const modalStack: HTMLElement[] = [];
let beforeModalOverflow = "";

/**
 * Modal behavior for a dialog element: initial focus (`[data-autofocus]`, else the first focusable), Tab trapped
 * inside, Esc closes, body scroll locked, focus restored to where it was on close.
 */
export function useModal(panel: RefObject<HTMLElement | null>, onClose: () => void) {
  const onCloseRef = useRef(onClose);
  useEffect(() => {
    onCloseRef.current = onClose;
  });

  useEffect(() => {
    const previous = document.activeElement;
    const el = panel.current;
    if (el === null) return;
    if (modalStack.length === 0) beforeModalOverflow = document.body.style.overflow;
    modalStack.push(el);
    const first = el.querySelector<HTMLElement>("[data-autofocus]") ?? el.querySelector<HTMLElement>(FOCUSABLE);
    first?.focus();
    document.body.style.overflow = "hidden";

    function onKey(e: KeyboardEvent) {
      if (e.defaultPrevented || modalStack.at(-1) !== el) return;
      if (e.key === "Escape") {
        e.stopPropagation();
        onCloseRef.current();
        return;
      }
      if (e.key !== "Tab" || el === null) return;
      const items = [...el.querySelectorAll<HTMLElement>(FOCUSABLE)];
      const head = items[0];
      const tail = items[items.length - 1];
      // Nothing to move to (its buttons are locked while it works): focus stays inside.
      if (head === undefined || tail === undefined) return e.preventDefault();
      if (e.shiftKey && document.activeElement === head) {
        e.preventDefault();
        tail.focus();
      } else if (!e.shiftKey && document.activeElement === tail) {
        e.preventDefault();
        head.focus();
      }
    }
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
      const index = modalStack.indexOf(el);
      if (index >= 0) modalStack.splice(index, 1);
      if (modalStack.length === 0) document.body.style.overflow = beforeModalOverflow;
      if (previous instanceof HTMLElement) {
        if (previous.isConnected && previous.getClientRects().length > 0) previous.focus();
        else if (previous.dataset.focusReturn !== undefined) {
          // A connection action can replace its invoking row while the drawer is open.
          const replacement = [...document.querySelectorAll<HTMLElement>("[data-focus-return]")].find((candidate) =>
            candidate.dataset.focusReturn === previous.dataset.focusReturn && candidate.getClientRects().length > 0,
          );
          replacement?.focus();
        }
      }
    };
  }, [panel]);
}

// ---- Modal layer ----

/**
 * A modal dialog over a scrim (portal to body). Style and place the panel with `className`. `aboveTabs` leaves the
 * phone's bottom tabs usable: Layout raises them over the scrim while it is open. `role` alertdialog asks for a
 * decision, with `describedBy` its text.
 */
export function ModalLayer({
  label,
  role = "dialog",
  describedBy,
  onClose,
  aboveTabs = false,
  className,
  children,
}: {
  label: string;
  role?: "dialog" | "alertdialog";
  describedBy?: string;
  onClose: () => void;
  aboveTabs?: boolean;
  className?: string;
  children: ReactNode;
}) {
  const panel = useRef<HTMLDivElement>(null);
  useModal(panel, onClose);
  useSheetDrag(panel, onClose);
  const layer = useRef<HTMLDivElement>(null);
  useKeyboardFit(layer, !aboveTabs);
  return createPortal(
    <div ref={layer} className={cx("fixed inset-0", aboveTabs ? "z-[46]" : "z-50")}>
      <div className="fixed inset-0 bg-scrim" onClick={onClose} />
      <div
        ref={panel}
        role={role}
        aria-modal="true"
        aria-label={label}
        aria-describedby={describedBy}
        className={cx("absolute max-lg:transition-[translate] max-lg:duration-180 max-lg:ease-out data-dragging:transition-none motion-reduce:transition-none", className)}
      >
        {children}
      </div>
    </div>,
    document.body,
  );
}

/**
 * Side drawer (laptop) / bottom sheet (below 1024px), which a drag down also closes. `wide` forms take the sheet's full
 * height; `aboveTabs` stands the sheet on the bottom tabs. Esc closes, focus is trapped and restored.
 */
export function Drawer({
  title,
  heading,
  headerActions,
  onClose,
  wide = false,
  aboveTabs = false,
  footer,
  children,
}: {
  /** Names the dialog; shown as its heading unless `heading` is given. */
  title: string;
  /** The visible heading when it carries art `title` cannot (e.g. a machine glyph). */
  heading?: ReactNode;
  headerActions?: ReactNode;
  onClose: () => void;
  wide?: boolean;
  aboveTabs?: boolean;
  footer?: ReactNode;
  children: ReactNode;
}) {
  return (
    <ModalLayer
      label={title}
      onClose={onClose}
      aboveTabs={aboveTabs}
      className={cx(
        "flex flex-col bg-bg lg:inset-y-0 lg:right-0 lg:w-full lg:border-l lg:border-line-strong",
        bottomSheetClass,
        wide ? "max-lg:top-[calc(var(--inset-top)+0.5rem)] lg:max-w-[680px]" : "lg:max-w-[580px]",
        aboveTabs && "max-lg:bottom-(--phone-tabs)! max-lg:max-h-[calc(100dvh-var(--phone-strip)-var(--phone-tabs))]! max-lg:rounded-b-sheet max-lg:border-b!",
      )}
    >
      <div {...sheetHandle} className="relative flex h-14 shrink-0 items-center gap-3 border-b border-line px-4 max-lg:pt-2 lg:h-12">
        <SheetGrip />
        <h2 className={cx("text-title font-semibold", headerActions == null ? "min-w-0 truncate" : "shrink-0")}>{heading ?? title}</h2>
        {headerActions}
        <div className="ml-auto flex items-center gap-3">
          <Kbd className="max-lg:hidden">Esc</Kbd>
          <IconButton label="Close" icon={IconClose} small onClick={onClose} title="" />
        </div>
      </div>
      <div
        className={cx(
          "min-h-0 flex-1 overflow-y-auto overscroll-contain scroll-py-4 p-4",
          footer === undefined && !aboveTabs && "pb-[calc(1rem+env(safe-area-inset-bottom))]",
        )}
      >
        {children}
      </div>
      {footer === undefined ? null : (
        <div className="flex shrink-0 flex-wrap items-center gap-2 border-t border-line bg-panel px-4 pt-3 pb-[calc(0.75rem+var(--inset-bottom,env(safe-area-inset-bottom)))]">
          {footer}
        </div>
      )}
    </ModalLayer>
  );
}

// ---- Popover (non-modal panel) ----

export interface PopoverState {
  open: boolean;
  setOpen: (open: boolean) => void;
  close: () => void;
  panelId: string;
  /** Spread on the element holding trigger and panel (positioning context). */
  wrapProps: { id: string };
  /** Spread on the trigger button. */
  triggerProps: { id: string; "aria-expanded": boolean; "aria-controls": string; onClick: () => void };
}

/**
 * State for a panel that opens from a trigger (server picker, status details): Esc returns focus to the trigger;
 * an outside press or Tab away closes it. Spread `wrapProps` on the element holding trigger and panel and
 * `triggerProps` on the trigger; render the panel with `PopoverPanel`.
 */
export function usePopover(onClose?: () => void): PopoverState {
  const [open, setOpen] = useState(false);
  const base = useId();
  const wrapId = `${base}wrap`;
  const triggerId = `${base}trigger`;
  const panelId = `${base}panel`;
  const close = useCallback(() => {
    setOpen(false);
    onClose?.();
  }, [onClose]);
  useDismiss({ open, onClose: close, insideId: wrapId, returnFocusId: triggerId });
  return {
    open,
    setOpen,
    close,
    panelId,
    wrapProps: { id: wrapId },
    triggerProps: { id: triggerId, "aria-expanded": open, "aria-controls": panelId, onClick: () => setOpen(!open) },
  };
}

/** The panel of a `usePopover`: rendered only while open. Position it with `className`. */
export function PopoverPanel({
  popover,
  label,
  className,
  children,
}: {
  popover: PopoverState;
  label?: string;
  className?: string;
  children: ReactNode;
}) {
  if (!popover.open) return null;
  return (
    <div id={popover.panelId} aria-label={label} className={cx("z-50 overflow-clip", surfaceClass, className)}>
      {children}
    </div>
  );
}

// ---- Menu (native popover, anchored) ----

export interface MenuState {
  id: string;
  triggerId: string;
  anchor: string;
  /** Opens the menu (for triggers that open it themselves, e.g. a long press). */
  show: () => void;
  hide: () => void;
  /** Spread on a trigger that toggles the menu on click. */
  triggerProps: { id: string; popoverTarget: string; style: { anchorName: string } };
  /** Spread on a trigger that opens the menu itself (`show`). */
  anchorProps: { id: string; style: { anchorName: string } };
}

export function useMenu(): MenuState {
  const base = useId();
  const id = `${base}menu`;
  const triggerId = `${base}trigger`;
  const anchor = `--menu-${base.replace(/[^a-zA-Z0-9_-]/g, "")}`;
  const style = { anchorName: anchor };
  return {
    id,
    triggerId,
    anchor,
    show: () => document.getElementById(id)?.showPopover(),
    hide: () => document.getElementById(id)?.hidePopover(),
    triggerProps: { id: triggerId, popoverTarget: id, style },
    anchorProps: { id: triggerId, style },
  };
}

// Each side flips when it would overflow the viewport (a right-aligned menu near the left edge on a phone).
const MENU_ALIGN = {
  left: "[top:anchor(bottom)] [left:anchor(left)] mt-1 [position-try-fallbacks:flip-inline]",
  right: "[top:anchor(bottom)] [right:anchor(right)] [left:auto] mt-1 [position-try-fallbacks:flip-inline]",
  above: "[bottom:anchor(top)] [left:anchor(left)] [top:auto] mb-1 [position-try-fallbacks:flip-inline]",
} as const;

const MENU_ITEMS = '[role="menuitem"],[role="menuitemradio"]';

/**
 * A menu of actions in the top layer, anchored under its trigger (light-dismiss, Esc). Opening focuses the first
 * item; arrows (wrapping), Home and End move; closing returns focus to the trigger. Children are `MenuItem`s.
 */
export function Menu({
  menu,
  label,
  align = "left",
  className,
  children,
}: {
  menu: MenuState;
  label: string;
  align?: keyof typeof MENU_ALIGN;
  /** Width, e.g. `w-52`. */
  className?: string;
  children: ReactNode;
}) {
  return (
    <div
      id={menu.id}
      popover="auto"
      role="menu"
      aria-label={label}
      style={{ positionAnchor: menu.anchor }}
      onKeyDown={rovingKeyDown(MENU_ITEMS)}
      onToggle={(e) => {
        const el = e.currentTarget;
        if (e.newState === "open") {
          requestAnimationFrame(() => el.querySelector<HTMLElement>(MENU_ITEMS.split(",").map((s) => `${s}:not(:disabled)`).join(","))?.focus());
        } else if (el.contains(document.activeElement)) {
          document.getElementById(menu.triggerId)?.focus();
        }
      }}
      className={cx("m-0 py-1", surfaceClass, MENU_ALIGN[align], className)}
    >
      {children}
    </div>
  );
}

/**
 * One menu action. `reason` disables it and says why; `note` keeps it enabled with a short caveat under it; `danger`
 * sets it in Fault Red. `detail` is the full text behind a short reason or note: the hover title and screen-reader
 * text, and shown in place of the short one on a phone (no hover there). `checked` makes it one choice of a group in
 * a `MenuGroup` (`menuitemradio`): the current one leads with an Ink check, the others keep its space.
 */
export function MenuItem({
  onSelect,
  danger = false,
  reason,
  note,
  detail,
  leading,
  checked,
  children,
}: {
  onSelect: () => void;
  danger?: boolean;
  reason?: string | null;
  note?: ReactNode;
  detail?: string | null;
  /** Mono Slate text before the label (a history entry's kind). */
  leading?: ReactNode;
  /** A choice in a group: whether it is the current value. */
  checked?: boolean;
  children: ReactNode;
}) {
  const disabled = reason !== undefined && reason !== null;
  const short = disabled ? reason : (note ?? null);
  const full = short !== null && detail !== undefined && detail !== null ? detail : null;
  const item = (
    <button
      type="button"
      role={checked === undefined ? "menuitem" : "menuitemradio"}
      aria-checked={checked}
      disabled={disabled}
      onClick={(e) => {
        e.currentTarget.closest<HTMLElement>("[popover]")?.hidePopover();
        onSelect();
      }}
      className={cx(
        "flex min-h-11 w-full min-w-0 flex-col justify-center px-3 py-1 text-left text-ui outline-none hover:bg-panel focus-visible:bg-panel focus-visible:shadow-[inset_0_0_0_1px_var(--line-strong)] disabled:cursor-not-allowed disabled:hover:bg-transparent md:min-h-control",
        danger && "text-bad",
      )}
    >
      <span className={cx("flex min-w-0 items-center gap-2", disabled && "opacity-45")}>
        {checked === undefined ? null : <span className={cx("inline-flex w-4 shrink-0", !checked && "invisible")}><IconCheck size={14} /></span>}
        {leading === undefined ? null : <span className="shrink-0 font-mono text-meta-sm text-muted">{leading}</span>}
        <span className="min-w-0 truncate">{children}</span>
      </span>
      {short !== null ? (
        <span aria-hidden={full !== null ? true : undefined} className={cx("max-w-full font-mono text-meta-sm wrap-anywhere text-muted", full !== null && "max-md:hidden")}>
          {short}
        </span>
      ) : null}
      {full === null ? null : <span className="font-mono text-meta-sm wrap-anywhere text-muted md:sr-only">{full}</span>}
    </button>
  );
  // Not every browser shows a disabled button's title, so the hover title sits on a wrapper.
  return full === null ? item : <div title={full}>{item}</div>;
}

/** A labelled group of `checked` items: one choice of a setting inside a menu, headed by its Label. */
export function MenuGroup({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={label}>
      <div aria-hidden className="px-3 pt-1.5 pb-1 label-caps text-muted">
        {label}
      </div>
      {children}
    </div>
  );
}

export function MenuSeparator() {
  return <div role="separator" className="my-1 h-px bg-line-strong" />;
}

/** Renders a floating layer (a caret-anchored picker) into the document body, above the page. */
export function FloatingPortal({ children }: { children: ReactNode }) {
  return createPortal(children, document.body);
}

// ---- Shared list chrome ----

/** Keycap hints under a list (↑↓ move, ↵ select, Esc close); laptop only. */
export function KeyHints({ hints, className, children }: { hints: readonly (readonly [string, string])[]; className?: string; children?: ReactNode }) {
  return (
    <div className={cx("flex shrink-0 items-center gap-3 border-t border-line bg-panel px-3 py-1.5 font-mono text-meta-sm whitespace-nowrap text-muted max-md:hidden", className)}>
      {hints.map(([key, what]) => (
        <span key={key} className="inline-flex items-center gap-1.5">
          <Kbd>{key}</Kbd>
          {what}
        </span>
      ))}
      {children === undefined ? null : <span className="ml-auto min-w-0 truncate">{children}</span>}
    </div>
  );
}

/** Text with its matched range bold in Ink (search results, filtered options). */
export function Highlight({ text, range }: { text: string; range: { start: number; end: number } | null | undefined }) {
  if (range === null || range === undefined || range.end <= range.start) return <>{text}</>;
  return (
    <>
      {text.slice(0, range.start)}
      <b className="font-semibold text-fg">{text.slice(range.start, range.end)}</b>
      {text.slice(range.end)}
    </>
  );
}

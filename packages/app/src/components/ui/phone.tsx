// What a stacked page (below 1024px, PhoneShell) adds around its sheet: the action bar under it and the menu in its strip.
import { useEffect, useRef, useState, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { IconMore } from "../icons.tsx";
import { IconButton, type IconComponent } from "./button.tsx";
import { cx } from "./cx.ts";
import { rowButtonClass } from "./list.tsx";
import { Drawer } from "./overlay.tsx";

/**
 * A stacked page's main actions: below 1024px one row under the page sheet, which ends where the bar starts; in place
 * on laptop. One per page.
 */
export function PhoneActionBar({ className, children }: { className?: string; children: ReactNode }) {
  const bar = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = bar.current;
    if (el === null) return;
    const root = document.documentElement.style;
    const observer = new ResizeObserver(() => {
      // 0 on laptop (display: contents).
      if (el.offsetHeight === 0) root.removeProperty("--phone-foot");
      else root.setProperty("--phone-foot", `${el.offsetHeight}px`);
    });
    observer.observe(el, { box: "border-box" });
    return () => {
      observer.disconnect();
      root.removeProperty("--phone-foot");
    };
  }, []);
  return (
    <div
      ref={bar}
      className={cx(
        "max-lg:fixed max-lg:inset-x-0 max-lg:bottom-0 max-lg:z-[42] max-lg:flex max-lg:max-h-[45dvh] max-lg:flex-wrap max-lg:items-center max-lg:gap-2 max-lg:overflow-y-auto max-lg:bg-ground max-lg:px-[max(0.75rem,calc(50%-19.25rem))] max-lg:pt-2 max-lg:pb-[calc(0.5rem+env(safe-area-inset-bottom))] max-lg:empty:hidden max-lg:[&>:is(a,button,span)]:flex-auto max-lg:[&>span>button]:flex-auto lg:contents",
        className,
      )}
    >
      {children}
    </div>
  );
}

/**
 * The page's other actions, behind a More button in the strip (below 1024px only; laptop shows them in the
 * page). `children` gets the menu's close: rows are `PhoneMenuItem`s.
 */
export function PhonePageMenu({ label, children }: { label: string; children: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="fixed top-0 right-[max(0.75rem,env(safe-area-inset-right))] z-[43] flex h-(--phone-strip) items-center pt-[var(--inset-top)] [--bg:var(--ground)] lg:hidden">
      <IconButton icon={IconMore} label={label} aria-haspopup="dialog" onClick={() => setOpen(true)} className="enabled:text-fg" />
      {open ? (
        <Drawer title={label} onClose={() => setOpen(false)}>
          <div className="-mx-4 -mt-3 -mb-2 flex flex-col">{children(() => setOpen(false))}</div>
        </Drawer>
      ) : null}
    </div>
  );
}

/** One action of a `PhonePageMenu`. `reason` disables it and says why. `close` shuts the menu first; without it the menu stays. */
export function PhoneMenuItem({ icon: Icon, danger = false, reason, close, onSelect, children }: {
  icon: IconComponent;
  danger?: boolean;
  reason?: string | null | undefined;
  close?: () => void;
  onSelect: () => void;
  children: ReactNode;
}) {
  const blocked = reason !== undefined && reason !== null;
  return (
    <button
      type="button"
      disabled={blocked}
      onClick={() => {
        // The sheet hands focus back before the action moves it (a form, an inline confirm).
        if (close !== undefined) flushSync(close);
        onSelect();
      }}
      className={cx(rowButtonClass(), "gap-3 px-4 text-ui", danger && "text-bad")}
    >
      <Icon size={16} />
      <span className="flex min-w-0 flex-col">
        {children}
        {blocked ? <span className="font-mono text-meta-sm wrap-anywhere text-muted">{reason}</span> : null}
      </span>
    </button>
  );
}

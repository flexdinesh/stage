import { useId, type ComponentProps, type ReactNode } from "react";
import { IconCheck } from "../icons.tsx";
import { cx } from "./cx.ts";

const inputBase =
  "rounded-control border border-line-strong bg-surface px-2.5 text-input text-fg transition-[border-color,box-shadow] duration-150 focus:border-accent focus:shadow-[0_0_0_1px_var(--accent)] focus:outline-none disabled:opacity-55";
export const inputClass = `h-control ${inputBase}`;

/** `small` takes the small control height (an inline edit in a row). */
export function Input({ small = false, className, ...rest }: ComponentProps<"input"> & { small?: boolean }) {
  return <input className={cx(controlClass(small), "w-full", className)} {...rest} />;
}

export function Textarea({ className, ...rest }: ComponentProps<"textarea">) {
  return (
    <textarea
      className={cx(inputBase, "w-full py-2 font-mono text-input-mono leading-relaxed", className)}
      {...rest}
    />
  );
}

/** A single-line control's box: the input's, or the compact one for dense panels. */
export function controlClass(small: boolean): string {
  return small ? `h-control-sm py-0 text-input-sm ${inputBase}` : inputClass;
}

/** Checkbox: native input (keyboard, forms, a11y) with an Ink fill and authored check. */
export function Checkbox({ className, ...rest }: Omit<ComponentProps<"input">, "type">) {
  return (
    <span className={cx("relative inline-flex size-4 shrink-0", className)}>
      <input
        type="checkbox"
        className="peer size-4 cursor-pointer appearance-none rounded-mark border border-line-strong bg-surface transition-colors duration-150 checked:border-accent checked:bg-accent focus-visible:shadow-[0_0_0_1px_var(--surface),0_0_0_2px_var(--accent)] focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-55"
        {...rest}
      />
      <span className="pointer-events-none absolute inset-0 hidden items-center justify-center text-on-accent peer-checked:flex">
        <IconCheck size={12} />
      </span>
    </span>
  );
}

/** Radio, squared like the checkbox (never a circle): native input with an Ink square when checked. */
export function Radio({ className, ...rest }: Omit<ComponentProps<"input">, "type">) {
  return (
    <span className={cx("relative inline-flex size-4 shrink-0", className)}>
      <input
        type="radio"
        className="peer size-4 cursor-pointer appearance-none rounded-mark border border-line-strong bg-surface transition-colors duration-150 checked:border-accent focus-visible:shadow-[0_0_0_1px_var(--surface),0_0_0_2px_var(--accent)] focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-55"
        {...rest}
      />
      <span className="pointer-events-none absolute inset-[4px] hidden bg-accent peer-checked:block" />
    </span>
  );
}

/** Label + control. `children` receives the generated id for the control. */
export function Field({
  label,
  hint,
  className,
  children,
}: {
  label: string;
  hint?: ReactNode;
  className?: string;
  children: (id: string) => ReactNode;
}) {
  const id = useId();
  return (
    <div className={cx("flex min-w-0 flex-col gap-1.5", className)}>
      <label htmlFor={id} className="label-caps">
        {label}
      </label>
      {children(id)}
      {hint === undefined ? null : <p className="text-meta text-muted">{hint}</p>}
    </div>
  );
}

/**
 * A labelled group of controls that is not one input (a Segmented, a set of choices): fieldset and legend with
 * Field's layout, so the label names the group for screen readers.
 */
export function FieldGroup({
  label,
  meta,
  hint,
  start = false,
  disabled,
  className,
  children,
  ...rest
}: {
  label: ReactNode;
  /** Mono Slate text after the label ("all devices"). */
  meta?: ReactNode;
  hint?: ReactNode;
  /** Children keep their own width (a Segmented) instead of stretching. */
  start?: boolean;
  disabled?: boolean;
  className?: string;
  children: ReactNode;
  "aria-busy"?: boolean;
}) {
  return (
    <fieldset disabled={disabled} className={cx("min-w-0", className)} {...rest}>
      <legend className="mb-1.5">
        <span className="label-caps">{label}</span>
        {meta === undefined ? null : <span className="ml-2 font-mono text-meta-sm text-muted">{meta}</span>}
      </legend>
      <div className={cx("flex min-w-0 flex-col gap-1.5", start && "items-start")}>
        {children}
        {hint === undefined ? null : <p className="text-meta text-muted">{hint}</p>}
      </div>
    </fieldset>
  );
}

/**
 * A checkbox or radio with its label (and optional detail) as one target: 44px on phone, a faint hover fill.
 * `control` is the `Checkbox` or `Radio`.
 */
export function ChoiceRow({
  control,
  detail,
  inset = false,
  className,
  children,
}: {
  control: ReactNode;
  detail?: ReactNode;
  /** A row in a ruled list or flush panel: 12px sides inside the box, instead of a hover fill that bleeds 6px out. */
  inset?: boolean;
  className?: string;
  children: ReactNode;
}) {
  return (
    <label
      className={cx(
        "flex min-h-11 cursor-pointer items-center gap-2.5 py-1 transition-colors duration-150 hover:bg-panel md:min-h-8",
        inset ? "px-3" : "-mx-1.5 rounded-control px-1.5",
        className,
      )}
    >
      {control}
      <span className="min-w-0 flex-1 text-small">{children}</span>
      {detail === undefined ? null : <span className="shrink-0 font-mono text-meta text-muted">{detail}</span>}
    </label>
  );
}

/**
 * Ways to do one thing, as square radio rows in one ruled box: each names the way, says when to pick it and where it
 * applies (mono meta); the picked row opens its `body` below it.
 */
export function ChoiceList<T extends string>({
  label,
  options,
  value,
  onChange,
}: {
  label: string;
  options: readonly { value: T; label: string; description?: ReactNode; meta?: ReactNode; body: ReactNode }[];
  value: T;
  onChange: (value: T) => void;
}) {
  const name = useId();
  return (
    <fieldset className="min-w-0 overflow-clip rounded-control border border-line">
      <legend className="sr-only">{label}</legend>
      {options.map((o, i) => (
        <div key={o.value} className={cx(i > 0 && "border-t border-line")}>
          <label className="flex cursor-pointer items-start gap-2.5 px-3 py-2.5 transition-colors duration-150 hover:bg-panel">
            <Radio name={name} className="mt-0.5" checked={o.value === value} onChange={() => onChange(o.value)} />
            <span className="min-w-0 flex-1">
              <span className="block text-small font-medium text-fg">{o.label}</span>
              {o.description === undefined ? null : <span className="block text-small text-muted">{o.description}</span>}
            </span>
            {o.meta === undefined ? null : <span className="mt-0.5 shrink-0 font-mono text-meta text-muted">{o.meta}</span>}
          </label>
          {o.value === value ? <div className="border-t border-line p-3">{o.body}</div> : null}
        </div>
      ))}
    </fieldset>
  );
}

/** Joined button group for small enumerations (runtime mode, time window). */
export function Segmented<T extends string>({
  options,
  value,
  onChange,
  label,
  small = false,
  fill = false,
  onPreview,
  pending,
}: {
  /** `short` replaces `label` below 768px; a `disabled` option shows but cannot be picked. */
  options: readonly { value: T; label: string; short?: string; disabled?: boolean }[];
  value: T;
  onChange: (value: T) => void;
  label: string;
  small?: boolean;
  /** Phone: span the full width in equal cells (never wraps). */
  fill?: boolean;
  /** Pointer or focus on an option other than `value` previews it; null when it leaves. */
  onPreview?: (value: T | null) => void;
  /** An option picked but waiting on a confirm it opened: outlined in ink, not filled, until the confirm settles. */
  pending?: T | undefined;
}) {
  const preview = (next: T) => onPreview?.(next === value ? null : next);
  const unpreview = () => onPreview?.(null);
  return (
    <div
      role="group"
      aria-label={label}
      className={cx(
        "max-w-full rounded-control border border-line-strong bg-surface",
        fill ? "flex w-full md:inline-flex md:w-auto" : "inline-flex flex-wrap",
      )}
    >
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          aria-pressed={o.value === value}
          aria-expanded={pending === undefined || o.value === value ? undefined : o.value === pending}
          aria-label={o.short === undefined ? undefined : o.label}
          disabled={o.disabled === true}
          onClick={() => {
            unpreview();
            onChange(o.value);
          }}
          onPointerEnter={onPreview === undefined ? undefined : () => preview(o.value)}
          onPointerLeave={onPreview === undefined ? undefined : unpreview}
          onFocus={onPreview === undefined ? undefined : () => preview(o.value)}
          onBlur={onPreview === undefined ? undefined : unpreview}
          className={cx(
            "border-r border-line-strong font-mono whitespace-nowrap transition-colors duration-150 first:rounded-l-control-inner last:rounded-r-control-inner last:border-r-0",
            // The group's 1px border on each side brings it to control height.
            small ? "h-control-sm px-2.5 text-meta-sm md:px-2" : "hit-y h-[calc(var(--control-h)-2px)] px-3 text-detail md:px-2.5",
            fill && "min-w-0 flex-1 max-md:px-1 md:flex-none",
            o.value === value
              ? "bg-accent text-on-accent"
              : o.value === pending
                ? "bg-panel text-fg shadow-[inset_0_0_0_1px_var(--accent)]"
                : "text-muted enabled:hover:bg-panel enabled:hover:text-fg disabled:cursor-not-allowed disabled:opacity-45",
          )}
        >
          {o.short === undefined ? (
            o.label
          ) : (
            <>
              <span className="md:hidden">{o.short}</span>
              <span className="max-md:hidden">{o.label}</span>
            </>
          )}
        </button>
      ))}
    </div>
  );
}

/**
 * Color swatches, one pick (an app icon's tile color). Each swatch fills with its color and shows a check in
 * its own foreground when picked, so the choice never rests on color alone; `name` is its accessible name and title.
 */
export function SwatchPicker({
  label,
  options,
  value,
  onChange,
  disabled = false,
}: {
  label: string;
  options: readonly { value: string; name: string; fill: string; fg: string; disabled?: boolean }[];
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
}) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-2">
      {options.map((o) => {
        const picked = o.value === value;
        return (
          <button
            key={o.value}
            type="button"
            aria-pressed={picked}
            aria-label={o.name}
            title={o.name}
            disabled={disabled || o.disabled === true}
            onClick={() => onChange(o.value)}
            className={cx(
              "hit-xy flex size-control items-center justify-center rounded-control border p-[3px] transition-colors duration-150",
              "disabled:cursor-not-allowed disabled:opacity-35",
              picked ? "border-accent" : "border-line-strong enabled:hover:border-fg",
            )}
          >
            <span className="flex size-full items-center justify-center rounded-mark shadow-[inset_0_0_0_1px_var(--line)]" style={{ background: o.fill, color: o.fg }}>
              {picked ? <IconCheck size={14} /> : null}
            </span>
          </button>
        );
      })}
    </div>
  );
}

import { useEffect, useRef, useState, type FormEvent } from "react";
import { useRenameProject } from "../api/queries.ts";
import { renamedTitle } from "../lib/projectGroups.ts";
import { IconCheck, IconClose } from "./icons.tsx";
import { Button, ErrorText, IconButton, InlineError, Input, cx, errorText } from "./ui.tsx";

/**
 * Focuses the control that opened a field once the field has closed and the control is back on screen. An effect, not
 * a frame callback: a save closes the field outside a React event, and that render can land after the next frame.
 */
export function useFocusOnClose(open: boolean, opener: () => HTMLElement | null) {
  const wasOpen = useRef(open);
  useEffect(() => {
    if (wasOpen.current && !open) opener()?.focus();
    wasOpen.current = open;
  });
}

/**
 * A project's title, edited in place: Enter or Save renames, Esc or Cancel closes. A blank or unchanged title just
 * closes. `page` sits in a page header, `row` in a list row, `nav` in a sidebar row (icon buttons, inline error).
 */
export function ProjectTitleField({ project, size, onDone }: {
  project: { id: number; title: string };
  size: "page" | "row" | "nav";
  onDone: () => void;
}) {
  const [title, setTitle] = useState(project.title);
  const rename = useRenameProject();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (rename.isPending) return;
    const next = renamedTitle(title, project.title);
    if (next === null) onDone();
    else rename.mutate({ id: project.id, title: next }, { onSuccess: onDone });
  };
  const blank = title.trim() === "";
  const input = {
    "aria-label": `Rename ${project.title}`,
    autoFocus: true,
    autoComplete: "off",
    spellCheck: false,
    value: title,
    onChange: (e: { target: { value: string } }) => setTitle(e.target.value),
    onKeyDown: (e: { key: string; stopPropagation: () => void }) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        onDone();
      }
    },
  };

  if (size === "nav") {
    const failure = errorText(rename.error);
    return (
      <form onSubmit={submit} className="flex min-w-0 flex-1 flex-col gap-1 py-1 pl-1.5">
        <div className="flex min-w-0 items-center gap-0.5">
          <Input small {...input} className="min-w-0 flex-1 font-mono" />
          <IconButton small type="submit" icon={IconCheck} label="Save title" busy={rename.isPending} disabled={blank} />
          <IconButton small icon={IconClose} label="Cancel rename" disabled={rename.isPending} onClick={onDone} />
        </div>
        {failure === null ? null : <InlineError className="px-1">{failure}</InlineError>}
      </form>
    );
  }

  const small = size === "row";
  return (
    <form onSubmit={submit} className="flex min-w-0 flex-col gap-2">
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Input small={small} {...input} className={cx("min-w-0 flex-1 basis-48", small ? "md:max-w-sm" : "md:max-w-md")} />
        <Button small={small} type="submit" variant="primary" busy={rename.isPending} disabled={blank}>Save</Button>
        <Button small={small} variant="ghost" disabled={rename.isPending} onClick={onDone}>Cancel</Button>
      </div>
      <ErrorText error={rename.error} />
    </form>
  );
}

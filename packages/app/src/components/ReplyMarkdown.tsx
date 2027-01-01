import DOMPurify from "dompurify";
import { useLayoutEffect, useMemo, useRef, type MouseEvent } from "react";
import { useHarnesses } from "../api/queries.ts";
import type { NoteItem } from "../api/types.ts";
import { linkSchemes } from "../lib/harnesses.ts";
import { allowedUri, inlineMarkdownToHtml, markdownToHtml } from "../lib/markdown.ts";
import { noteHtml } from "../lib/noteHtml.ts";
import { useRefSlots } from "./StageLinks.tsx";
import { cx } from "./ui.tsx";

// Reply links open outside Stage. DOMPurify applies the allowed schemes before the host routes a link.
DOMPurify.addHook("afterSanitizeAttributes", (node) => {
  if (node.tagName === "A" && node.hasAttribute("href")) {
    node.setAttribute("target", "_blank");
    node.setAttribute("rel", "noopener noreferrer");
  }
});

/** The sanitized HTML of markdown rendered by `html`; without `links` a link is its text. */
function useSafeHtml(html: string, links = true): string {
  const { descriptors } = useHarnesses();
  const schemes = useMemo(() => linkSchemes(descriptors), [descriptors]);
  const schemeKey = schemes.join(",");
  return useMemo(() => DOMPurify.sanitize(html, {
    USE_PROFILES: { html: true },
    FORBID_TAGS: links ? [] : ["a"],
    ALLOWED_URI_REGEXP: allowedUri(schemeKey === "" ? [] : schemeKey.split(",")),
  }), [html, schemeKey, links]);
}

/** Sanitized markdown body of a reply (lazy-loaded with marked + DOMPurify). `refs` renders stage links as chips. */
export default function ReplyMarkdown({ text, refs = false }: { text: string; refs?: boolean }) {
  const html = useSafeHtml(useMemo(() => markdownToHtml(text), [text]));
  const [root, chips] = useRefSlots(html, refs);
  return (
    <>
      <div ref={root} className="prose-reply" dangerouslySetInnerHTML={{ __html: html }} />
      {chips}
    </>
  );
}

/** A note's text, its checklist boxes tickable in place by the server's item numbers. */
export function NoteMarkdown({ body, items, onTick }: { body: string; items: readonly NoteItem[]; onTick: (n: number, done: boolean) => void }) {
  const html = useSafeHtml(useMemo(() => noteHtml(body, items), [body, items]));
  const [root, chips] = useRefSlots(html, true);
  const ticked = useRef<number | null>(null);
  useLayoutEffect(() => {
    if (html === "") return;
    for (const box of root.current?.querySelectorAll<HTMLInputElement>("input[data-n]") ?? []) {
      const n = Number(box.dataset["n"]);
      box.setAttribute("aria-label", items.find((it) => it.n === n)?.text ?? `Item ${n}`);
      // A tick redraws the text: keep the keyboard on its box.
      if (n === ticked.current) box.focus({ preventScroll: true });
    }
    ticked.current = null;
  }, [html, items, root]);
  const click = (e: MouseEvent) => {
    if (!(e.target instanceof HTMLInputElement)) return;
    const n = Number(e.target.dataset["n"]);
    if (!Number.isInteger(n)) return;
    ticked.current = n;
    onTick(n, e.target.checked);
  };
  return (
    <>
      <div ref={root} onClick={click} className={cx("prose-reply", "prose-note")} dangerouslySetInnerHTML={{ __html: html }} />
      {chips}
    </>
  );
}

/** One line of a note's markdown (a checklist item's text). `links` false shows a link as its text, inside a row that is one target. */
export function InlineMarkdown({ text, links = true }: { text: string; links?: boolean }) {
  const html = useSafeHtml(useMemo(() => inlineMarkdownToHtml(text), [text]), links);
  return <span className="prose-line" dangerouslySetInnerHTML={{ __html: html }} />;
}

// The narrow columns Stage shows outside its app frame: sign-in, links, team choice and the desktop connection.
import type { ReactNode } from "react";
import { PageHeader } from "../ui.tsx";

/** Three stepped bars, the brand glyph, with the wordmark (static: no needs-input state before the app runs). */
export function BrandMark() {
  return (
    <div className="flex items-center gap-2 font-bold tracking-[-0.02em]">
      <svg width={16} height={16} viewBox="0 0 16 16" aria-hidden className="shrink-0 fill-current">
        <rect x={1} y={11} width={14} height={3} />
        <rect x={3} y={7} width={10} height={3} opacity={0.72} />
        <rect x={5} y={3} width={6} height={3} opacity={0.44} />
      </svg>
      stage
    </div>
  );
}

/** The brand over a 432px column. */
export function BrandFrame({ children }: { children?: ReactNode }) {
  return (
    <main className="mx-auto flex min-h-dvh w-full max-w-[432px] flex-col bg-bg px-4 pt-[clamp(36px,14vh,144px)] pb-8 text-fg sm:px-6">
      <div className="mb-6"><BrandMark /></div>
      {children}
    </main>
  );
}

/** The desktop app's access step on a shared server: `meta` names the server, `url` is its sign-in address. */
export function DesktopAccessFrame({ title, meta, url, children }: { title: string; meta: ReactNode; url?: ReactNode; children: ReactNode }) {
  return (
    <main className="min-h-dvh bg-bg text-fg">
      <div className="mx-auto flex w-full max-w-[560px] flex-col gap-3.5 px-4 pt-[max(2.5rem,14vh)] pb-12">
        <BrandMark />
        <div className="mt-6" aria-live="polite">
          <PageHeader title={title} meta={meta} />
        </div>
        {url === undefined ? null : <p className="break-all font-mono text-meta text-muted">{url}</p>}
        {children}
      </div>
    </main>
  );
}

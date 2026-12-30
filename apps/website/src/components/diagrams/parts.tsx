import type { ReactNode } from 'react'
import { HarnessMark } from '../site/HarnessMark'
import { MachineIcon, type MachineLook } from '../site/MachineIcon'
import { harness, type HarnessSlug } from '../site/harnesses'
import './diagrams.css'

export function Diagram({ caption, children }: { caption: string; children: ReactNode }) {
  return (
    <figure className="dg">
      <div className="dg-body">{children}</div>
      <figcaption>{caption}</figcaption>
    </figure>
  )
}

/** A machine, drawn as the box its parts run in. */
export function MachineBox({ look, name, role, children }: { look: MachineLook; name: string; role: string; children: ReactNode }) {
  return (
    <div className="dg-machine">
      <div className="dg-machine__head">
        <MachineIcon look={look} />
        <b>{name}</b>
        <span>{role}</span>
      </div>
      {children}
    </div>
  )
}

export function Part({ title, children, tone }: { title: string; children: ReactNode; tone?: 'ink' }) {
  return (
    <div className="dg-part" data-tone={tone}>
      <b>{title}</b>
      <span>{children}</span>
    </div>
  )
}

export function HarnessChip({ slug, note }: { slug: HarnessSlug; note?: string }) {
  return (
    <span className="dg-chip">
      <HarnessMark slug={slug} size={14} />
      {harness(slug).name}
      {note === undefined ? null : <i>{note}</i>}
    </span>
  )
}

/** An arrow with its meaning; it points down once the diagram stacks on a phone. `waits`: a need that isn't met yet. */
export function Arrow({ label, direction = 'right', waits = false }: { label?: string; direction?: 'right' | 'left' | 'both'; waits?: boolean }) {
  return (
    <span className="dg-arrow" data-direction={direction} data-waits={waits || undefined}>
      <svg width="34" height="10" viewBox="0 0 34 10" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden="true">
        <path d={direction === 'both' ? 'M1 5h32' : 'M0 5h33'} strokeDasharray={waits ? '4 3' : undefined} />
        <path d={direction === 'both' ? 'M29 1l4 4-4 4M5 1 1 5l4 4' : 'M29 1l4 4-4 4'} />
      </svg>
      {label === undefined ? null : <span>{label}</span>}
    </span>
  )
}

export type DiagramState = 'backlog' | 'running' | 'needs input' | 'to review' | 'completed' | 'waits' | 'failed' | 'closed'

export function State({ state }: { state: DiagramState }) {
  return (
    <span className="dg-state" data-state={state}>
      {state}
    </span>
  )
}

export function TaskCard({ title, slug, state }: { title: string; slug: HarnessSlug; state: DiagramState }) {
  return (
    <div className="dg-task" data-state={state}>
      <b>{title}</b>
      <div>
        <HarnessMark slug={slug} size={13} />
        {harness(slug).name}
        <State state={state} />
      </div>
    </div>
  )
}

import { harness, harnesses, type HarnessSlug } from './harnesses'
import './harness-mark.css'

/**
 * A harness's brand mark, drawn for the current site theme. Decorative by default: pass `label` when the mark stands
 * alone without the harness's name beside it.
 */
export function HarnessMark({ slug, size = 16, label }: { slug: HarnessSlug; size?: number; label?: string }) {
  return (
    <span className="harness-mark" style={{ width: size, height: size }} role={label === undefined ? undefined : 'img'} aria-label={label} aria-hidden={label === undefined ? true : undefined}>
      <img className="harness-mark__light" src={`/harnesses/${slug}-light.svg`} width={size} height={size} alt="" />
      <img className="harness-mark__dark" src={`/harnesses/${slug}-dark.svg`} width={size} height={size} alt="" />
    </span>
  )
}

/** A harness's mark and name, for prose and table cells. */
export function Harness({ slug, link = false }: { slug: HarnessSlug; link?: boolean }) {
  const h = harness(slug)
  const body = (
    <>
      <HarnessMark slug={slug} size={14} />
      <span>{h.name}</span>
    </>
  )
  return link ? (
    <a className="harness-name" href={h.href}>
      {body}
    </a>
  ) : (
    <span className="harness-name">{body}</span>
  )
}

/** Every harness as a linked mark and name, in the site's order. `variant="grid"` lays them out as docs cards. */
export function HarnessList({ variant = 'row', size = 20 }: { variant?: 'row' | 'grid'; size?: number }) {
  return (
    <ul className={`harness-list harness-list--${variant}`} aria-label="Supported harnesses">
      {harnesses.map((h) => (
        <li key={h.slug}>
          <a href={h.href}>
            <HarnessMark slug={h.slug} size={size} />
            <span>{h.name}</span>
          </a>
        </li>
      ))}
    </ul>
  )
}

import { harnesses, type HarnessSlug } from './harnesses'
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

/** Every harness as a linked mark and name, in the site's order. */
export function HarnessList({ size = 20 }: { size?: number }) {
  return (
    <ul className="harness-list" aria-label="Supported harnesses">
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

import geist from '@fontsource-variable/geist/files/geist-latin-wght-normal.woff2?url'
import mono from '@fontsource-variable/jetbrains-mono/files/jetbrains-mono-latin-wght-normal.woff2?url'
import { preload } from 'react-dom'
import { SiteFooter } from '../components/site/SiteFooter'

export function Footer() {
  // In the static HTML's head, so the fonts are on their way before the stylesheets ask for them.
  for (const font of [geist, mono]) preload(font, { as: 'font', type: 'font/woff2', crossOrigin: 'anonymous' })
  return <SiteFooter />
}

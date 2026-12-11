// SEO constants + helpers for the public surfaces (landing + docs). Kept in one
// place so the <Seo> component, the sitemap/llms.txt generator, and any future
// public page agree on the canonical host, product name, and default copy.
//
// The canonical host can be overridden at build time with VITE_SITE_URL (e.g.
// a staging domain); it defaults to production. No trailing slash.

export const SITE_URL = (import.meta.env.VITE_SITE_URL ?? 'https://pradra.com').replace(/\/$/, '')

export const SITE_NAME = 'Pradra Studio'

// Alternate names crawlers and answer engines may match the brand on.
export const SITE_ALT_NAME = 'Pradra'

// Headline positioning — lead with the target phrase ("ML and LLM in one
// place") so it appears verbatim in <title>-adjacent copy, the meta
// description, JSON-LD, and llms.txt. Google and AI answer engines rank the
// phrase where it shows up as real content, not just a keyword tag.
export const DEFAULT_DESCRIPTION =
  'Pradra Studio is an AI Solution Lifecycle Platform — ML and LLM in one place. ' +
  'Build, deploy, and monitor AI capabilities around business solutions, not one-off ' +
  'models. Datasets, training, evaluation, deployment, and monitoring in one governed, ' +
  'versioned platform.'

// Indonesian positioning line — same claim, so the brand can surface for
// Bahasa Indonesia queries ("ML dan LLM dalam satu tempat / satu platform").
export const DEFAULT_DESCRIPTION_ID =
  'Pradra Studio adalah AI Solution Lifecycle Platform — ML dan LLM dalam satu tempat. ' +
  'Bangun, terapkan, dan pantau kemampuan AI di sekitar solusi bisnis, bukan model sekali ' +
  'pakai. Dataset, training, evaluasi, deployment, dan monitoring dalam satu platform yang ' +
  'tertata dan terversioning.'

// Bilingual keyword set (EN + ID). Emitted as a <meta name="keywords"> and in
// JSON-LD `keywords`; low weight for ranking, but a cheap, honest signal of
// the exact phrases the site is about.
export const KEYWORDS = [
  'ML and LLM in one place',
  'ML and LLM platform',
  'machine learning and LLM platform',
  'AI Solution Lifecycle Platform',
  'MLOps and LLMOps',
  'Pradra Studio',
  'Pradra',
  // Bahasa Indonesia
  'ML dan LLM dalam satu tempat',
  'platform ML dan LLM',
  'platform AI machine learning dan LLM',
]

// Default social-share card. Monochrome SVG shipped in public/; see og.svg.
export const DEFAULT_OG_IMAGE = '/og.svg'

// Absolute URL for a route path ("/", "/docs/foo"). Used for canonical + og:url.
export function absoluteUrl(path: string): string {
  if (!path.startsWith('/')) path = `/${path}`
  return `${SITE_URL}${path}`
}

// Turn a doc's markdown body into a plain-text meta description: drop the H1,
// code fences, headings, and markdown syntax, then take the first real
// paragraph and clamp to ~155 chars on a word boundary.
export function descriptionFromMarkdown(md: string, max = 155): string {
  const withoutCode = md.replace(/```[\s\S]*?```/g, ' ')
  const lines = withoutCode.split('\n')
  const paras: string[] = []
  let buf: string[] = []
  for (const line of lines) {
    const t = line.trim()
    if (t === '') {
      if (buf.length) {
        paras.push(buf.join(' '))
        buf = []
      }
      continue
    }
    if (/^#{1,6}\s/.test(t)) continue // skip headings
    if (/^[-*|>]/.test(t)) continue // skip lists/tables/quotes for the summary
    buf.push(t)
  }
  if (buf.length) paras.push(buf.join(' '))

  const first = paras.find((p) => p.length > 0) ?? ''
  const text = first
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1') // links -> text
    .replace(/[*_`~]/g, '') // emphasis/code marks
    .replace(/\s+/g, ' ')
    .trim()

  if (text.length <= max) return text
  const clipped = text.slice(0, max)
  const lastSpace = clipped.lastIndexOf(' ')
  return `${clipped.slice(0, lastSpace > 0 ? lastSpace : max).trim()}…`
}

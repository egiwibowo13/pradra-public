// Generates public/sitemap.xml and public/llms.txt from the committed portal
// docs (src/content/portal/*.md). Run by the predev/prebuild hooks alongside
// sync-docs.mjs. Both outputs are build artifacts (gitignored) — the docs
// markdown is the single source of truth.
//
// The canonical host comes from VITE_SITE_URL (same var the runtime <Seo>
// uses); it defaults to production. Keep in sync with src/lib/seo.ts.
import { readdirSync, readFileSync, writeFileSync, mkdirSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const webRoot = join(here, '..')
const portalDir = join(webRoot, 'src', 'content', 'portal')
const publicDir = join(webRoot, 'public')

const SITE_URL = (process.env.VITE_SITE_URL ?? 'https://pradra.com').replace(/\/$/, '')

// First ATX H1 is the human title; fall back to a de-slugged filename.
function titleOf(content, slug) {
  const m = content.match(/^#\s+(.+?)\s*$/m)
  if (m) return m[1].trim()
  return slug.replace(/^\d+-/, '').replace(/[-_]/g, ' ')
}

// First real paragraph (skip H1/headings/lists/code) → one-line summary.
function summaryOf(content) {
  const noCode = content.replace(/```[\s\S]*?```/g, ' ')
  for (const block of noCode.split('\n\n')) {
    const line = block.trim()
    if (!line || /^#{1,6}\s/.test(line) || /^[-*|>]/.test(line)) continue
    return line
      .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
      .replace(/[*_`~]/g, '')
      .replace(/\s+/g, ' ')
      .trim()
  }
  return ''
}

const docs = readdirSync(portalDir)
  .filter((f) => f.endsWith('.md'))
  .map((f) => {
    const slug = f.replace(/\.md$/, '')
    const content = readFileSync(join(portalDir, f), 'utf8')
    const num = slug.match(/^(\d+)-/)
    return {
      slug,
      title: titleOf(content, slug),
      summary: summaryOf(content),
      order: num ? Number(num[1]) : 9000,
    }
  })
  .sort((a, b) => a.order - b.order || a.slug.localeCompare(b.slug))

// --- sitemap.xml -----------------------------------------------------------
const today = new Date().toISOString().slice(0, 10)
const routes = [
  { loc: '/', priority: '1.0', changefreq: 'weekly' },
  { loc: '/docs', priority: '0.8', changefreq: 'weekly' },
  { loc: '/docs/sdk', priority: '0.6', changefreq: 'monthly' },
  { loc: '/docs/api', priority: '0.6', changefreq: 'monthly' },
  ...docs.map((d) => ({ loc: `/docs/${d.slug}`, priority: '0.7', changefreq: 'monthly' })),
]

const urls = routes
  .map(
    (r) =>
      `  <url>\n    <loc>${SITE_URL}${r.loc}</loc>\n    <lastmod>${today}</lastmod>\n` +
      `    <changefreq>${r.changefreq}</changefreq>\n    <priority>${r.priority}</priority>\n  </url>`,
  )
  .join('\n')

const sitemap = `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${urls}\n</urlset>\n`

// --- llms.txt --------------------------------------------------------------
// Plain-markdown map for LLM crawlers (llms.txt convention). High-signal,
// cheap: one link + one-line summary per public doc.
const llms =
  `# Pradra Studio — ML and LLM in one place\n\n` +
  `> Pradra Studio (pradra.com) brings ML and LLM together in one place. ` +
  `AI Solution Lifecycle Platform. Build, deploy, and monitor AI capabilities ` +
  `around business solutions — datasets, training, evaluation, deployment, and ` +
  `monitoring in one governed, versioned platform. ` +
  `Bahasa Indonesia: Pradra Studio menyatukan ML dan LLM dalam satu tempat — satu platform AI ` +
  `untuk membangun, menerapkan, dan memantau model machine learning dan large language model (LLM).\n\n` +
  `- [Home](${SITE_URL}/): product overview\n` +
  `- [Documentation](${SITE_URL}/docs): full docs portal\n\n` +
  `## Docs\n\n` +
  docs.map((d) => `- [${d.title}](${SITE_URL}/docs/${d.slug})${d.summary ? `: ${d.summary}` : ''}`).join('\n') +
  `\n\n## API & SDKs\n\n` +
  `- [Getting started / SDKs](${SITE_URL}/docs/sdk)\n` +
  `- [API reference](${SITE_URL}/docs/api)\n`

mkdirSync(publicDir, { recursive: true })
writeFileSync(join(publicDir, 'sitemap.xml'), sitemap)
writeFileSync(join(publicDir, 'llms.txt'), llms)

console.log(
  `gen-seo — sitemap.xml (${routes.length} urls) + llms.txt (${docs.length} docs) -> public/ [host: ${SITE_URL}]`,
)

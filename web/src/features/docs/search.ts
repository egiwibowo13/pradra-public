import MiniSearch from 'minisearch'
import { DOCS, type DocEntry } from './manifest'

// Client-side full-text search over the bundled docs. The index is built once
// from the same DOCS the sidebar renders, so search can never point at a doc
// the portal cannot open.

interface IndexedDoc {
  id: string
  title: string
  group: string
  body: string
}

// Strip markdown syntax so a query matches prose, not `##` or link brackets,
// and so the snippet reads as text rather than markup.
function toPlainText(markdown: string): string {
  return markdown
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/`[^`]*`/g, ' ')
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/^#{1,6}\s+/gm, '')
    .replace(/[*_>#|]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
}

const PLAIN = new Map<string, string>(DOCS.map((d) => [d.slug, toPlainText(d.content)]))

const mini = new MiniSearch<IndexedDoc>({
  fields: ['title', 'body'],
  storeFields: ['title', 'group'],
  searchOptions: { boost: { title: 3 }, prefix: true, fuzzy: 0.2 },
})

mini.addAll(
  DOCS.map((d) => ({ id: d.slug, title: d.title, group: d.group, body: PLAIN.get(d.slug)! })),
)

export interface SearchHit {
  slug: string
  title: string
  group: string
  snippet: string
}

// A short excerpt around the first matched term, so a hit shows why it matched.
function snippetFor(slug: string, terms: string[]): string {
  const text = PLAIN.get(slug) ?? ''
  const lower = text.toLowerCase()
  let at = -1
  for (const t of terms) {
    at = lower.indexOf(t.toLowerCase())
    if (at >= 0) break
  }
  if (at < 0) return text.slice(0, 140)
  const start = Math.max(0, at - 60)
  return (start > 0 ? '…' : '') + text.slice(start, start + 160).trim() + '…'
}

export function searchDocs(query: string): SearchHit[] {
  const q = query.trim()
  if (!q) return []
  return mini.search(q).map((r) => ({
    slug: r.id as string,
    title: (r as unknown as { title: string }).title,
    group: (r as unknown as { group: string }).group,
    snippet: snippetFor(r.id as string, r.terms),
  }))
}

export function docCount(): number {
  return DOCS.length
}

export type { DocEntry }

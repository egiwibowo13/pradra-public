// The documentation manifest: every user-facing doc, its slug, title, and the
// sidebar group it belongs to. Content is authored for end users and lives,
// committed, in src/content/portal/ — it is deliberately NOT the internal
// engineering docs under repo-root docs/ (those are for contributors, not
// users). Add a src/content/portal/NN-*.md and it appears here automatically;
// grouping is by the numeric prefix (see GROUPS below).

const raw = import.meta.glob('../../content/portal/*.md', {
  query: '?raw',
  import: 'default',
  eager: true,
}) as Record<string, string>

export interface DocEntry {
  slug: string
  title: string
  content: string
  group: string
  order: number
}

// Group boundaries follow the portal's reading order — one topic section per
// ten-slot band, so a section can grow child pages without renumbering.
// Anything without a numeric prefix falls to Reference.
const GROUPS: { label: string; min: number; max: number }[] = [
  { label: 'Getting started', min: 1, max: 9 },
  { label: 'Solutions', min: 10, max: 19 },
  { label: 'Data', min: 20, max: 29 },
  { label: 'Training & models', min: 30, max: 39 },
  { label: 'Deployment & predictions', min: 40, max: 49 },
  { label: 'Operations', min: 50, max: 59 },
  { label: 'Generative AI', min: 60, max: 69 },
  { label: 'Automation', min: 70, max: 79 },
  { label: 'Administration', min: 80, max: 89 },
  // The SDK band sits at 100+ rather than squeezing into a gap: it is a
  // step-by-step track that will keep growing, and the ten-slot bands above it
  // are already committed. Its numbers are higher than Reference's, but the
  // sidebar renders groups in THIS array's order, not by number — so the
  // integration guide reads before the glossary, where it belongs.
  { label: 'SDK & integration', min: 100, max: 119 },
  { label: 'Reference', min: 90, max: 99 },
]

export const GROUP_ORDER = GROUPS.map((g) => g.label)

function groupFor(num: number | null): string {
  if (num === null) return 'Reference'
  const hit = GROUPS.find((g) => num >= g.min && num <= g.max)
  return hit ? hit.label : 'Reference'
}

// First ATX H1 (`# Title`) is the human title; fall back to a de-slugged
// filename so a doc without an H1 still gets a readable label.
function titleOf(content: string, slug: string): string {
  const m = content.match(/^#\s+(.+?)\s*$/m)
  if (m) return m[1].trim()
  return slug.replace(/^\d+-/, '').replace(/[-_]/g, ' ')
}

function slugOf(path: string): string {
  return path.split('/').pop()!.replace(/\.md$/, '')
}

export const DOCS: DocEntry[] = Object.entries(raw)
  .map(([path, content]) => {
    const slug = slugOf(path)
    const numMatch = slug.match(/^(\d+)-/)
    const num = numMatch ? Number(numMatch[1]) : null
    return {
      slug,
      title: titleOf(content, slug),
      content,
      group: groupFor(num),
      // Numbered docs sort by their number; un-numbered sort last, by slug.
      order: num ?? 9000,
    }
  })
  .sort((a, b) => a.order - b.order || a.slug.localeCompare(b.slug))

const BY_SLUG = new Map(DOCS.map((d) => [d.slug, d]))

export function getDoc(slug: string): DocEntry | undefined {
  return BY_SLUG.get(slug)
}

/** Previous/next docs in reading order, for bottom-of-page pager navigation. */
export function getAdjacentDocs(slug: string): {
  prev: DocEntry | undefined
  next: DocEntry | undefined
} {
  const i = DOCS.findIndex((d) => d.slug === slug)
  if (i === -1) return { prev: undefined, next: undefined }
  return { prev: DOCS[i - 1], next: DOCS[i + 1] }
}

export interface DocGroup {
  label: string
  docs: DocEntry[]
}

/** Docs bucketed into sidebar groups, in reading order, empty groups dropped. */
export function groupedDocs(): DocGroup[] {
  return GROUP_ORDER.map((label) => ({
    label,
    docs: DOCS.filter((d) => d.group === label),
  })).filter((g) => g.docs.length > 0)
}

/** The doc shown at /docs — the intro, or the first doc if it is absent. */
export const HOME_SLUG = BY_SLUG.has('01-what-is-pradra')
  ? '01-what-is-pradra'
  : (DOCS[0]?.slug ?? '')

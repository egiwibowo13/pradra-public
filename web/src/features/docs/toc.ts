import GithubSlugger from 'github-slugger'

export interface TocItem {
  depth: number
  text: string
  id: string
}

// Extracts H2/H3 headings for the "On this page" rail. Uses github-slugger so
// the id matches what rehype-slug stamps on the rendered heading (same library,
// same dedup order when fed in document order) — a hand-rolled slugify would
// drift on punctuation or duplicate headings and break the anchor links.
//
// Fenced code blocks are stripped first so a `# comment` inside a shell snippet
// is not mistaken for a heading.
export function extractToc(markdown: string): TocItem[] {
  const withoutFences = markdown.replace(/```[\s\S]*?```/g, '')
  const slugger = new GithubSlugger()
  const items: TocItem[] = []
  for (const line of withoutFences.split('\n')) {
    const m = line.match(/^(#{2,3})\s+(.+?)\s*#*\s*$/)
    if (!m) continue
    const depth = m[1].length
    // Drop inline markdown emphasis/links from the visible label.
    const text = m[2]
      .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
      .replace(/[*_`]/g, '')
      .trim()
    items.push({ depth, text, id: slugger.slug(text) })
  }
  return items
}

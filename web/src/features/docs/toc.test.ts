import { describe, expect, it } from 'vitest'
import { extractToc } from './toc'

describe('extractToc', () => {
  it('collects H2 and H3 with slugged ids', () => {
    const toc = extractToc('# Title\n\n## First Section\n\ntext\n\n### A Sub Head\n')
    expect(toc).toEqual([
      { depth: 2, text: 'First Section', id: 'first-section' },
      { depth: 3, text: 'A Sub Head', id: 'a-sub-head' },
    ])
  })

  it('ignores a # inside a fenced code block', () => {
    const md = '## Real Heading\n\n```bash\n# not a heading\necho hi\n```\n'
    const toc = extractToc(md)
    expect(toc).toHaveLength(1)
    expect(toc[0].text).toBe('Real Heading')
  })

  it('strips inline emphasis and links from the label', () => {
    const toc = extractToc('## The `code` and [link](x.md) and **bold**\n')
    expect(toc[0].text).toBe('The code and link and bold')
  })

  it('dedupes ids the way rehype-slug does', () => {
    const toc = extractToc('## Setup\n\n## Setup\n')
    expect(toc.map((t) => t.id)).toEqual(['setup', 'setup-1'])
  })
})

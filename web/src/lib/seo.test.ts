import { describe, expect, it } from 'vitest'
import { SITE_URL, absoluteUrl, descriptionFromMarkdown } from './seo'

describe('absoluteUrl', () => {
  it('joins a path onto the canonical host', () => {
    expect(absoluteUrl('/docs/quickstart')).toBe(`${SITE_URL}/docs/quickstart`)
  })
  it('tolerates a missing leading slash', () => {
    expect(absoluteUrl('docs')).toBe(`${SITE_URL}/docs`)
  })
})

describe('descriptionFromMarkdown', () => {
  it('takes the first real paragraph, skipping the H1', () => {
    const md = '# Title\n\nThis is the intro paragraph that describes the page.\n\nMore text.'
    expect(descriptionFromMarkdown(md)).toBe(
      'This is the intro paragraph that describes the page.',
    )
  })

  it('skips headings, lists, and code fences', () => {
    const md = '# Heading\n\n## Sub\n\n- a list item\n\n```\ncode block\n```\n\nReal prose here.'
    expect(descriptionFromMarkdown(md)).toBe('Real prose here.')
  })

  it('strips markdown link and emphasis syntax', () => {
    const md = 'See the **bold** and [a link](/x) inline.'
    expect(descriptionFromMarkdown(md)).toBe('See the bold and a link inline.')
  })

  it('clamps to the max length on a word boundary with an ellipsis', () => {
    const long = 'word '.repeat(60).trim()
    const out = descriptionFromMarkdown(long, 40)
    expect(out.length).toBeLessThanOrEqual(41) // 40 + ellipsis char
    expect(out.endsWith('…')).toBe(true)
    expect(out).not.toContain('  ')
  })

  it('returns empty string when there is no prose', () => {
    expect(descriptionFromMarkdown('# Only a heading')).toBe('')
  })
})

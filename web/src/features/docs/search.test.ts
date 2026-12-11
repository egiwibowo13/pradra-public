import { describe, expect, it } from 'vitest'
import { searchDocs } from './search'
import { getDoc } from './manifest'

describe('searchDocs', () => {
  it('returns nothing for an empty query', () => {
    expect(searchDocs('')).toEqual([])
    expect(searchDocs('   ')).toEqual([])
  })

  it('finds a doc by a term in its body', () => {
    const hits = searchDocs('acceptance criteria')
    expect(hits.length).toBeGreaterThan(0)
    // Every hit points at a doc the portal can actually open.
    for (const h of hits) expect(getDoc(h.slug)).toBeDefined()
  })

  it('ranks a title match near the top', () => {
    const hits = searchDocs('monitoring')
    expect(hits.length).toBeGreaterThan(0)
    expect(hits.slice(0, 3).some((h) => h.slug === '50-monitoring')).toBe(true)
  })

  it('carries a snippet for context', () => {
    const [hit] = searchDocs('deployment')
    expect(hit).toBeDefined()
    expect(hit.snippet.length).toBeGreaterThan(0)
    // Snippet is plain text, not raw markdown syntax.
    expect(hit.snippet).not.toMatch(/[#|`]/)
  })
})

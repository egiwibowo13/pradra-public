import { describe, expect, it } from 'vitest'
import { DOCS, GROUP_ORDER, HOME_SLUG, getDoc, groupedDocs } from './manifest'

// The manifest bundles the user-facing portal content in src/content/portal/.
// These assertions guard the slug/group/order contract the sidebar relies on.
describe('docs manifest', () => {
  it('bundles the user-facing portal docs', () => {
    expect(DOCS.length).toBeGreaterThanOrEqual(10)
    expect(getDoc('01-what-is-pradra')).toBeDefined()
    expect(getDoc('90-glossary')).toBeDefined()
  })

  it('derives the title from the first H1', () => {
    const intro = getDoc('01-what-is-pradra')!
    expect(intro.title.length).toBeGreaterThan(0)
    // The title is prose, not the slug.
    expect(intro.title).not.toBe('01-what-is-pradra')
  })

  it('assigns docs to groups by numeric prefix', () => {
    expect(getDoc('01-what-is-pradra')!.group).toBe('Getting started')
    expect(getDoc('10-solutions')!.group).toBe('Solutions')
    expect(getDoc('20-datasets')!.group).toBe('Data')
    expect(getDoc('60-ai-studio')!.group).toBe('Generative AI')
    expect(getDoc('90-glossary')!.group).toBe('Reference')
  })

  it('orders groups per the reading order and drops empty ones', () => {
    const labels = groupedDocs().map((g) => g.label)
    expect(labels[0]).toBe('Getting started')
    // Every rendered group is a known group and non-empty.
    for (const g of groupedDocs()) {
      expect(GROUP_ORDER).toContain(g.label)
      expect(g.docs.length).toBeGreaterThan(0)
    }
  })

  it('sorts numbered docs by their prefix', () => {
    const intro = groupedDocs()[0].docs.map((d) => d.slug)
    expect(intro[0]).toBe('01-what-is-pradra')
  })

  it('points the docs home at the introduction', () => {
    expect(HOME_SLUG).toBe('01-what-is-pradra')
  })

  // The Automation band reads as one path: what a workflow is, what an agent
  // is, what it may touch, then how a product embeds all of it. A page dropped
  // in with the wrong prefix would land in the wrong band or the wrong place in
  // that path, which is exactly what the numbering exists to prevent.
  it('reads the Automation band in order, ending with the developer-platform pages', () => {
    const automation = groupedDocs().find((g) => g.label === 'Automation')!
    expect(automation.docs.map((d) => d.slug)).toEqual([
      '70-workflows',
      '71-agents',
      '72-agent-tools-and-approvals',
      '73-developer-platform',
      '74-your-own-tools',
      '75-conversations',
      '76-streaming',
    ])
  })

  // The SDK track is authored as an ordered walk-through, so its order is part
  // of the content, not an accident of filenames.
  it('reads the SDK track in step order', () => {
    const sdk = groupedDocs().find((g) => g.label === 'SDK & integration')!
    expect(sdk.docs.map((d) => d.slug)).toEqual([
      '100-sdk-overview',
      '101-sdk-quickstart',
      '102-sdk-tools',
      '103-sdk-conversations-streaming',
      '104-sdk-knowledge',
      '105-sdk-webhooks',
      '106-sdk-reference',
    ])
  })

  // The band sits at 100+, above Reference's 90-99, but must still render
  // BEFORE it: the sidebar orders groups by the GROUPS array, not by number,
  // and an integration guide filed after the glossary reads as an appendix.
  it('renders the SDK track before Reference despite its higher numbers', () => {
    const labels = groupedDocs().map((g) => g.label)
    expect(labels.indexOf('SDK & integration')).toBeLessThan(labels.indexOf('Reference'))
    expect(labels[labels.length - 1]).toBe('Reference')
  })

  it('gives every developer-platform page a prose title', () => {
    for (const slug of [
      '73-developer-platform',
      '74-your-own-tools',
      '75-conversations',
      '76-streaming',
    ]) {
      const doc = getDoc(slug)!
      expect(doc.group).toBe('Automation')
      expect(doc.title).not.toBe(slug)
    }
  })
})

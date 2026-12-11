import { describe, expect, it } from 'vitest'
import {
  STATUS_LABELS,
  canAcknowledge,
  flaggedReason,
  isIngestTerminal,
  isRetrievable,
  listPollInterval,
  sourcePollInterval,
  type KnowledgeSource,
  type KnowledgeSourceStatus,
} from './knowledge'

function source(over: Partial<KnowledgeSource> = {}): KnowledgeSource {
  return {
    id: 'k1',
    org_id: 'o1',
    workspace_id: 'w1',
    name: 's',
    status: 'ready',
    version: 1,
    adapter_id: 'a1',
    embedding_model: 'm',
    chunk_size: 1000,
    chunk_overlap: 100,
    pii_scan_enabled: false,
    pii_flagged: false,
    chunk_count: 3,
    created_at: '',
    updated_at: '',
    ...over,
  }
}

describe('isRetrievable', () => {
  it('is true only for a ready source with an ingested version', () => {
    expect(isRetrievable(source({ status: 'ready', version: 1 }))).toBe(true)
    expect(isRetrievable(source({ status: 'ready', version: 0 }))).toBe(false)
    expect(isRetrievable(source({ status: 'flagged', version: 1 }))).toBe(false)
    expect(isRetrievable(source({ status: 'ingesting', version: 1 }))).toBe(false)
  })
})

describe('ingest terminal + polling', () => {
  it('treats ready/flagged/failed as terminal, ingesting/draft as moving', () => {
    const terminal: KnowledgeSourceStatus[] = ['ready', 'flagged', 'failed']
    for (const s of terminal) expect(isIngestTerminal(s)).toBe(true)
    expect(isIngestTerminal('ingesting')).toBe(false)
    expect(isIngestTerminal('draft')).toBe(false)
  })

  it('polls the source only while it is ingesting', () => {
    expect(sourcePollInterval('ingesting')).toBe(3000)
    expect(sourcePollInterval('ready')).toBe(false)
    expect(sourcePollInterval(undefined)).toBe(false)
  })

  it('polls the list only while some source is mid-ingest', () => {
    expect(listPollInterval(undefined)).toBe(false)
    expect(listPollInterval([source({ status: 'ready' })])).toBe(false)
    expect(listPollInterval([source({ status: 'ready' }), source({ status: 'ingesting' })])).toBe(
      3000,
    )
  })
})

describe('STATUS_LABELS', () => {
  it('has a human label for every status', () => {
    const statuses: KnowledgeSourceStatus[] = ['draft', 'ingesting', 'ready', 'flagged', 'failed']
    for (const s of statuses) expect(STATUS_LABELS[s]).toBeTruthy()
  })
})

// P-203: `flagged` now covers two different situations, and conflating them is
// the bug — one is a human decision to accept, the other is a document that
// could not be read at all.
describe('flagged reasons', () => {
  it('reports PII findings and allows acknowledgement', () => {
    const s = source({
      status: 'flagged',
      pii_flagged: true,
      pii_findings: [{ kind: 'email', count: 2 }],
    })
    expect(flaggedReason(s)).toBe('PII detected: email×2')
    expect(canAcknowledge(s)).toBe(true)
  })

  it('reports an unreadable PDF and refuses acknowledgement', () => {
    const s = source({
      status: 'flagged',
      pii_flagged: false,
      last_error: 'PDF has no usable text layer',
    })
    expect(flaggedReason(s)).toBe('PDF has no usable text layer')
    // Acknowledging this would mark a source of garbage as fit to serve.
    expect(canAcknowledge(s)).toBe(false)
  })

  it('has no reason when the source is not flagged', () => {
    expect(flaggedReason(source())).toBeNull()
    expect(canAcknowledge(source())).toBe(false)
  })
})

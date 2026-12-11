import { describe, expect, it } from 'vitest'
import {
  BACKING_LABELS,
  SIDE_EFFECT_LABELS,
  TRANSPORT_LABELS,
  httpsUrlError,
  isManagedBySdk,
  prefetchArgsSummary,
  routingChipErrors,
  routingSummary,
  toolPoolName,
  toolTransport,
  toolWebhookTimeout,
  toolWebhookURL,
  type AgentTool,
} from './agenttool'

function tool(overrides: Partial<AgentTool>): AgentTool {
  return {
    id: 't1',
    org_id: 'o1',
    name: 'lookup_order',
    side_effect_class: 'read_only',
    backing: 'native',
    backing_ref: { kind: 'dataset_stats' },
    status: 'enabled',
    created_at: '2026-07-01T00:00:00Z',
    updated_at: '2026-07-01T00:00:00Z',
    ...overrides,
  }
}

describe('agenttool labels', () => {
  it('labels every side-effect class', () => {
    for (const s of ['read_only', 'reversible_write', 'consequential'] as const) {
      expect(SIDE_EFFECT_LABELS[s]).toBeTruthy()
    }
  })

  it('labels every backing', () => {
    for (const b of ['native', 'connector', 'plugin', 'external'] as const) {
      expect(BACKING_LABELS[b]).toBeTruthy()
    }
  })

  it('labels every external transport', () => {
    for (const t of ['worker', 'webhook'] as const) {
      expect(TRANSPORT_LABELS[t]).toBeTruthy()
    }
  })
})

describe('httpsUrlError', () => {
  // The client checks shape and scheme only. Whether the host is private,
  // loopback, link-local or a metadata address is the server's call — and its
  // dialer re-checks every resolved address at dispatch, which a save-time
  // client check could never do. A second copy of that IP list here would
  // diverge from the real rule the day either side changed.
  it('rejects a blank, malformed or non-https URL', () => {
    expect(httpsUrlError('')).toMatch(/required/)
    expect(httpsUrlError('   ')).toMatch(/required/)
    expect(httpsUrlError('notaurl')).toMatch(/full URL/)
    expect(httpsUrlError('http://api.example.com/hook')).toMatch(/https/)
  })

  it('accepts any well-formed https URL, leaving address policy to the server', () => {
    expect(httpsUrlError('https://api.example.com/hook')).toBe('')
    expect(httpsUrlError('https://169.254.169.254/latest')).toBe('')
    expect(httpsUrlError('https://127.0.0.1/hook')).toBe('')
  })
})

describe('tool backing_ref readers', () => {
  it('reports a transport only for an external tool', () => {
    expect(toolTransport(tool({}))).toBeNull()
    expect(
      toolTransport(tool({ backing: 'external', backing_ref: { transport: 'worker', pool: 'p' } })),
    ).toBe('worker')
    expect(toolTransport(tool({ backing: 'external', backing_ref: { transport: 'webhook' } }))).toBe(
      'webhook',
    )
    // A row whose ref was written by hand, or predates the transport field.
    expect(toolTransport(tool({ backing: 'external', backing_ref: {} }))).toBeNull()
  })

  it('reads pool, url and timeout without throwing on a missing or ill-typed ref', () => {
    expect(toolPoolName(tool({ backing: 'external', backing_ref: { pool: 'orders-api' } }))).toBe(
      'orders-api',
    )
    expect(toolPoolName(tool({ backing_ref: undefined }))).toBe('')
    expect(toolWebhookURL(tool({ backing_ref: { url: 42 } }))).toBe('')
    expect(toolWebhookTimeout(tool({ backing_ref: { timeout_seconds: 45 } }))).toBe('45')
    expect(toolWebhookTimeout(tool({ backing_ref: {} }))).toBe('')
  })

  it('summarises routing compactly, and says "name only" rather than nothing', () => {
    expect(routingSummary(undefined)).toBe('name only')
    expect(routingSummary({})).toBe('name only')
    // Priority 0 is the default, not a configured tie-break — it is not shown.
    expect(routingSummary({ priority: 0, keywords: ['a', 'b'] })).toBe('2 kw')
    expect(
      routingSummary({ keywords: ['a'], patterns: ['x'], priority: 5, fallback: true }),
    ).toBe('1 kw · 1 re · p5 · fallback')
  })

  it('maps a 422 detail back to the chip index the server rejected', () => {
    const details = [
      { field: 'routing.patterns[1]', issue: 'invalid regular expression: missing closing )' },
      { field: 'routing.keywords[0]', issue: 'must not be blank' },
      { field: 'name', issue: 'is required' },
    ]
    expect(routingChipErrors(details, 'patterns')).toEqual({
      1: 'invalid regular expression: missing closing )',
    })
    expect(routingChipErrors(details, 'keywords')).toEqual({ 0: 'must not be blank' })
    // A whole-list error (`routing.patterns`, no index) is not a chip error and
    // must fall through to the form-level message instead of being swallowed.
    expect(routingChipErrors([{ field: 'routing.patterns', issue: 'too many' }], 'patterns')).toEqual({})
  })

  it('renders the prefetch argument mapping literally', () => {
    expect(prefetchArgsSummary(undefined)).toBe('—')
    expect(prefetchArgsSummary({})).toBe('—')
    expect(prefetchArgsSummary({ order_id: '$context_id', region: 'EU' })).toBe(
      'order_id ← $context_id, region ← EU',
    )
  })

  it('marks a manifest-owned tool as not console-editable', () => {
    expect(isManagedBySdk(tool({ managed_by: 'sdk' }))).toBe(true)
    expect(isManagedBySdk(tool({ managed_by: 'console' }))).toBe(false)
    expect(isManagedBySdk(tool({}))).toBe(false)
  })
})

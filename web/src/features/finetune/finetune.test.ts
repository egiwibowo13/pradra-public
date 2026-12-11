import { describe, expect, it } from 'vitest'
import {
  CONSENT_PROVIDERS,
  isJobTerminal,
  listPollInterval,
  STATUS_LABELS,
  type FineTuneJob,
} from './finetune'

function job(status: FineTuneJob['status']): FineTuneJob {
  return {
    id: 'j',
    org_id: 'o',
    workspace_id: 'w',
    capability_id: 'c',
    path: 'selfhosted',
    provider: 'selfhosted',
    base_model_identifier: 'llama-3-8b',
    dataset_version_id: 'd',
    status,
    cost_usd: 0,
    created_at: '',
    updated_at: '',
  } as FineTuneJob
}

describe('finetune helpers', () => {
  it('labels every status', () => {
    for (const s of ['pending', 'running', 'succeeded', 'failed', 'cancelled'] as const) {
      expect(STATUS_LABELS[s]).toBeTruthy()
    }
  })

  it('marks only final states terminal', () => {
    expect(isJobTerminal('succeeded')).toBe(true)
    expect(isJobTerminal('failed')).toBe(true)
    expect(isJobTerminal('cancelled')).toBe(true)
    expect(isJobTerminal('pending')).toBe(false)
    expect(isJobTerminal('running')).toBe(false)
  })

  it('polls while a job is moving, stops when all terminal', () => {
    expect(listPollInterval(undefined)).toBe(false)
    expect(listPollInterval([job('succeeded'), job('failed')])).toBe(false)
    expect(listPollInterval([job('succeeded'), job('running')])).toBe(3000)
    expect(listPollInterval([job('pending')])).toBe(3000)
  })

  it('only closed providers require consent', () => {
    expect(CONSENT_PROVIDERS).toContain('openai')
    expect(CONSENT_PROVIDERS).toContain('anthropic')
    expect(CONSENT_PROVIDERS).not.toContain('selfhosted')
  })
})

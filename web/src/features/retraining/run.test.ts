import { describe, expect, it } from 'vitest'
import {
  failingRules,
  formatRule,
  isAwaitingApproval,
  isFailure,
  isInFlight,
  outcomeText,
  pollInterval,
  type RetrainingRun,
} from './run'

function run(overrides: Partial<RetrainingRun> = {}): RetrainingRun {
  return {
    id: 'r1',
    workspace_id: 'w1',
    capability_id: 'c1',
    trigger: 'manual',
    status: 'promoted',
    created_at: '2026-07-10T00:00:00Z',
    updated_at: '2026-07-10T00:00:00Z',
    ...overrides,
  }
}

describe('isInFlight / pollInterval', () => {
  it('polls while a run is moving on its own', () => {
    expect(isInFlight('pending')).toBe(true)
    expect(isInFlight('training')).toBe(true)
    expect(isInFlight('evaluating')).toBe(true)
    expect(pollInterval([run({ status: 'training' })])).toBe(5000)
  })

  // awaiting_approval is not terminal, but nothing changes until a human acts.
  // Polling it would refetch forever — the reason this predicate cannot be
  // copied from BatchSection, which stops only at terminal statuses.
  it('stops polling a candidate parked for an owner', () => {
    expect(isInFlight('awaiting_approval')).toBe(false)
    expect(pollInterval([run({ status: 'awaiting_approval' })])).toBe(false)
  })

  it('stops polling terminal runs, and an empty list', () => {
    expect(pollInterval([run({ status: 'promoted' })])).toBe(false)
    expect(pollInterval([run({ status: 'rejected' })])).toBe(false)
    expect(pollInterval([run({ status: 'failed' })])).toBe(false)
    expect(pollInterval([])).toBe(false)
    expect(pollInterval(undefined)).toBe(false)
  })

  it('keeps polling when any run is still moving', () => {
    expect(pollInterval([run({ status: 'promoted' }), run({ status: 'evaluating' })])).toBe(5000)
  })
})

describe('isFailure', () => {
  // rejected is not failed: the candidate lost a gate and production was left
  // untouched. Colouring it red teaches operators the system breaks whenever it
  // protects them.
  it('is false for a rejected candidate', () => {
    expect(isFailure('rejected')).toBe(false)
  })

  it('is true only for a pipeline error', () => {
    expect(isFailure('failed')).toBe(true)
    expect(isFailure('promoted')).toBe(false)
    expect(isFailure('awaiting_approval')).toBe(false)
  })
})

describe('isAwaitingApproval', () => {
  it('identifies the only status that offers approve/reject', () => {
    expect(isAwaitingApproval(run({ status: 'awaiting_approval' }))).toBe(true)
    expect(isAwaitingApproval(run({ status: 'promoted' }))).toBe(false)
  })
})

describe('outcomeText', () => {
  it('prefers the server-supplied reason, which explains which gate was lost', () => {
    const r = run({ status: 'rejected', reason: "candidate f1 0.85 is worse than the active model's 0.95" })
    expect(outcomeText(r)).toContain('worse than the active')
  })

  it('reports the pipeline error for a failed run', () => {
    expect(outcomeText(run({ status: 'failed', error: 'runtime OOM' }))).toBe('runtime OOM')
  })

  it('falls back to a plain description when no reason was recorded', () => {
    expect(outcomeText(run({ status: 'rejected' }))).toContain('left untouched')
    expect(outcomeText(run({ status: 'promoted' }))).toContain('active version')
  })
})

describe('failingRules / formatRule', () => {
  it('extracts only the rules that failed', () => {
    const check = {
      passed: false,
      checks: [
        { metric: 'f1', operator: '>=' as const, threshold: 0.8, actual: 0.9, passed: true },
        { metric: 'auc', operator: '>=' as const, threshold: 0.9, actual: 0.4, passed: false, reason: 'auc 0.4 < 0.9' },
      ],
    }
    expect(failingRules(check)).toEqual(['auc 0.4 < 0.9'])
    expect(failingRules(undefined)).toEqual([])
  })

  it('renders a rule with its actual value so an owner can judge it', () => {
    expect(
      formatRule({ metric: 'f1', operator: '>=', threshold: 0.8, actual: 0.9012345, passed: true }),
    ).toBe('f1 >= 0.8 (actual 0.901235)')
  })

  it('renders a missing actual as a dash rather than 0', () => {
    expect(formatRule({ metric: 'f1', operator: '>=', threshold: 0.8, passed: false })).toContain(
      'actual —',
    )
  })
})

import { describe, expect, it } from 'vitest'
import {
  formatPSI,
  formatSamples,
  formatWindow,
  hasModelDrift,
  hasScores,
  skippedReason,
  sortByDrift,
  type DriftRun,
  type FeatureDrift,
} from './run'

function run(overrides: Partial<DriftRun> = {}): DriftRun {
  return {
    id: 'r1',
    workspace_id: 'w1',
    deployment_id: 'd1',
    model_id: 'm1',
    status: 'succeeded',
    window_start: '2026-07-10T00:00:00Z',
    window_end: '2026-07-11T00:00:00Z',
    sample_count: 200,
    dataset_drift_score: 0.42,
    severity: 'high',
    features: [],
    created_at: '2026-07-11T00:00:00Z',
    ...overrides,
  }
}

describe('hasScores', () => {
  it('is false for a skipped run even though its score field is 0', () => {
    // The column is NOT NULL DEFAULT 0, so a skipped run carries 0 — but it
    // measured nothing. Reading that 0 as "no drift" is the trap.
    const skipped = run({ status: 'skipped', dataset_drift_score: 0, sample_count: 5 })
    expect(skipped.dataset_drift_score).toBe(0)
    expect(hasScores(skipped)).toBe(false)
  })

  it('is false for a failed run', () => {
    expect(hasScores(run({ status: 'failed' }))).toBe(false)
  })

  it('is true only for a succeeded run', () => {
    expect(hasScores(run())).toBe(true)
  })
})

describe('hasModelDrift', () => {
  it('is false when prediction_drift_score is absent (no target column)', () => {
    expect(hasModelDrift(run())).toBe(false)
  })

  it('is true when a score was measured, including a genuine zero', () => {
    expect(hasModelDrift(run({ prediction_drift_score: 0 }))).toBe(true)
    expect(hasModelDrift(run({ prediction_drift_score: 11.19 }))).toBe(true)
  })

  it('is false for a skipped run that somehow carries a score', () => {
    expect(hasModelDrift(run({ status: 'skipped', prediction_drift_score: 3 }))).toBe(false)
  })
})

describe('formatPSI', () => {
  it('keeps low-band values visible instead of truncating them to 0.00', () => {
    expect(formatPSI(0.000072)).toBe('0.0001')
    expect(formatPSI(0.0834)).toBe('0.0834')
  })

  it('renders unbounded values without a percentage or clamp', () => {
    // 26.53 was the real dataset_drift_score in the P-082 end-to-end run.
    expect(formatPSI(26.532358)).toBe('26.53')
    expect(formatPSI(1234.5)).toBe('1235')
  })
})

describe('sortByDrift', () => {
  it('puts the worst feature first and does not mutate the input', () => {
    const features: FeatureDrift[] = [
      { name: 'age', kind: 'numeric', psi: 0.01, kl: 0, severity: 'low' },
      { name: 'city', kind: 'categorical', psi: 26.5, kl: 13.8, severity: 'high' },
      { name: 'tier', kind: 'categorical', psi: 0.15, kl: 0.1, severity: 'medium' },
    ]
    const sorted = sortByDrift(features)
    expect(sorted.map((f) => f.name)).toEqual(['city', 'tier', 'age'])
    expect(features[0].name).toBe('age')
  })
})

describe('skippedReason', () => {
  it('explains the absence of evidence rather than reporting a score', () => {
    const reason = skippedReason(run({ status: 'skipped', sample_count: 5 }))
    expect(reason).toContain('5 predictions')
    expect(reason).toContain('24h window')
    expect(reason).not.toContain('0')
  })
})

describe('formatWindow / formatSamples', () => {
  it('renders the trailing window in hours', () => {
    expect(formatWindow(run())).toBe('24h window')
  })

  it('singularises one sample', () => {
    expect(formatSamples(1)).toBe('1 prediction')
    expect(formatSamples(1200)).toBe('1,200 predictions')
  })
})

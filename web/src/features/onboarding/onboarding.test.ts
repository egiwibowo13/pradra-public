import { describe, expect, it } from 'vitest'
import {
  ONBOARDING_TEMPLATES,
  autoDone,
  buildSteps,
  chosenTemplate,
  isTourDismissed,
  isWelcomeDismissed,
  markVisited,
  nextStep,
  progress,
  stepDone,
  type OnboardingSignals,
  type OnboardingState,
} from './onboarding'

const noSignals: OnboardingSignals = { trainingRuns: 0, models: 0, deployments: 0 }

const sampleTpl = {
  key: 'customer_intelligence',
  solution_id: 'sol-1',
  capability_id: 'cap-1',
  dataset_id: 'ds-1',
  feature_set_id: 'fs-1',
}

describe('onboarding templates', () => {
  it('offers exactly 3 templates with stable keys', () => {
    expect(ONBOARDING_TEMPLATES).toHaveLength(3)
    expect(ONBOARDING_TEMPLATES.map((t) => t.key)).toEqual([
      'customer_intelligence',
      'asset_intelligence',
      'retail_intelligence',
    ])
  })

  it('chosenTemplate returns the record only once a solution is seeded', () => {
    expect(chosenTemplate({})).toBeUndefined()
    expect(chosenTemplate({ template: { key: 'x' } } as OnboardingState)).toBeUndefined()
    expect(chosenTemplate({ template: sampleTpl } as OnboardingState)).toEqual(sampleTpl)
  })
})

describe('onboarding checklist', () => {
  it('builds 8 steps', () => {
    expect(buildSteps()).toHaveLength(8)
  })

  it('deep-links steps 1-4 at the seeded resources when a template is chosen', () => {
    const steps = buildSteps(sampleTpl)
    expect(steps[0].route).toBe('/solutions/sol-1')
    expect(steps[1].route).toBe('/solutions/sol-1/capabilities/cap-1')
    expect(steps[2].route).toBe('/datasets/ds-1')
    expect(steps[3].route).toBe('/datasets/ds-1/feature-sets/fs-1')
  })

  it('falls back to list pages without a template', () => {
    const steps = buildSteps()
    expect(steps[0].route).toBe('/solutions')
    expect(steps[2].route).toBe('/datasets')
  })

  it('auto steps complete from live signals, not the persisted map', () => {
    const step5 = buildSteps().find((s) => s.id === '5')!
    expect(step5.auto).toBe(true)
    expect(stepDone(step5, {}, noSignals)).toBe(false)
    expect(stepDone(step5, {}, { ...noSignals, trainingRuns: 2 })).toBe(true)
  })

  it('manual steps complete from the persisted visited flag', () => {
    const step1 = buildSteps().find((s) => s.id === '1')!
    expect(step1.auto).toBe(false)
    expect(stepDone(step1, {}, noSignals)).toBe(false)
    const state = { steps: { '1': true } } as OnboardingState
    expect(stepDone(step1, state, noSignals)).toBe(true)
  })

  it('autoDone maps 5/7/8 to their signals', () => {
    expect(autoDone('7', { ...noSignals, models: 1 })).toBe(true)
    expect(autoDone('8', { ...noSignals, deployments: 1 })).toBe(true)
    expect(autoDone('6', { ...noSignals, models: 99 })).toBe(false) // manual step
  })

  it('nextStep is the first incomplete step', () => {
    const steps = buildSteps(sampleTpl)
    // Steps 1 and 2 visited → next is step 3.
    const state = { steps: { '1': true, '2': true } } as OnboardingState
    expect(nextStep(steps, state, noSignals)?.id).toBe('3')
  })

  it('progress counts done across auto and manual', () => {
    const steps = buildSteps(sampleTpl)
    const state = { steps: { '1': true, '2': true } } as OnboardingState
    const signals = { trainingRuns: 1, models: 1, deployments: 1 } // steps 5,7,8
    const p = progress(steps, state, signals)
    expect(p.total).toBe(8)
    expect(p.done).toBe(5) // 1, 2, 5, 7, 8
    expect(p.pct).toBe(Math.round((5 / 8) * 100))
  })

  it('markVisited patches only the one step', () => {
    expect(markVisited('3')).toEqual({ steps: { '3': true } })
  })

  it('reads the dismissed flags', () => {
    expect(isWelcomeDismissed({})).toBe(false)
    expect(isWelcomeDismissed({ welcome_dismissed: true } as OnboardingState)).toBe(true)
    expect(isTourDismissed({ tour_dismissed: true } as OnboardingState)).toBe(true)
  })
})

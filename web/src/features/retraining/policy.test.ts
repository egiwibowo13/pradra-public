import { describe, expect, it } from 'vitest'
import {
  budgetDisarmsAutomation,
  DEFAULT_POLICY_FORM,
  formatDuration,
  fromSeconds,
  policySchema,
  toFormValues,
  toRequestBody,
  toSeconds,
  type PolicyForm,
  type RetrainingPolicy,
} from './policy'

const WS = '00000000-0000-0000-0000-0000000000ws'.slice(0, 36)

function form(overrides: Partial<PolicyForm> = {}): PolicyForm {
  return { ...DEFAULT_POLICY_FORM, ...overrides }
}

describe('toRequestBody', () => {
  // The bug this guards against was real in the backend: Normalize() read a
  // plain 0 as "unset" and rebuilt it into the default of 2. Dropping a falsy 0
  // here would resurrect it from the client.
  it('sends max_auto_promotions: 0 explicitly rather than omitting it', () => {
    const body = toRequestBody(form({ max_auto_promotions: 0 }), WS)
    expect(body.max_auto_promotions).toBe(0)
    expect('max_auto_promotions' in body).toBe(true)
    expect(JSON.stringify(body)).toContain('"max_auto_promotions":0')
  })

  it('converts human units to seconds', () => {
    const body = toRequestBody(
      form({
        schedule_enabled: true,
        schedule_value: 7,
        schedule_unit: 'days',
        min_interval_value: 12,
        min_interval_unit: 'hours',
      }),
      WS,
    )
    expect(body.schedule_interval_seconds).toBe(604800)
    expect(body.min_interval_seconds).toBe(43200)
  })

  // The server stores NULL for an absent schedule; sending 0 would be a lie.
  it('omits schedule_interval_seconds when the schedule is not armed', () => {
    const body = toRequestBody(form({ schedule_enabled: false }), WS)
    expect(body.schedule_interval_seconds).toBeUndefined()
  })

  it('carries the workspace id from context, not the form', () => {
    expect(toRequestBody(form(), WS).workspace_id).toBe(WS)
  })
})

describe('policySchema', () => {
  it('rejects a cooldown below the 60s floor', () => {
    // The form's smallest unit is hours, so this is the boundary a user can hit
    // by typing 0.
    const result = policySchema.safeParse(form({ min_interval_value: 0 }))
    expect(result.success).toBe(false)
  })

  it('rejects an armed schedule with a zero interval', () => {
    const result = policySchema.safeParse(
      form({ schedule_enabled: true, schedule_value: 0 }),
    )
    expect(result.success).toBe(false)
  })

  it('accepts a zero promotion budget — it means "never auto-promote"', () => {
    expect(policySchema.safeParse(form({ max_auto_promotions: 0 })).success).toBe(true)
  })

  it('rejects a negative promotion budget', () => {
    expect(policySchema.safeParse(form({ max_auto_promotions: -1 })).success).toBe(false)
  })

  it('rejects a non-positive drift threshold', () => {
    expect(policySchema.safeParse(form({ drift_threshold: 0 })).success).toBe(false)
  })

  it('defaults to approval_required, never automatic', () => {
    expect(DEFAULT_POLICY_FORM.approval_mode).toBe('approval_required')
  })
})

describe('duration conversion', () => {
  it('round-trips through the coarsest sensible unit', () => {
    expect(fromSeconds(604800)).toEqual({ value: 7, unit: 'days' })
    expect(fromSeconds(43200)).toEqual({ value: 12, unit: 'hours' })
    expect(toSeconds(7, 'days')).toBe(604800)
  })

  it('never shows raw seconds to a human', () => {
    expect(formatDuration(86400)).toBe('1 day')
    expect(formatDuration(3600)).toBe('1 hour')
    expect(formatDuration(172800)).toBe('2 days')
  })
})

describe('toFormValues', () => {
  it('hydrates from the stored policy, including a zero budget', () => {
    const policy: RetrainingPolicy = {
      id: 'p1',
      workspace_id: WS,
      capability_id: 'c1',
      enabled: true,
      schedule_enabled: true,
      schedule_interval_seconds: 604800,
      drift_enabled: true,
      drift_threshold: 0.3,
      min_interval_seconds: 86400,
      max_auto_promotions: 0,
      approval_mode: 'automatic',
      created_at: '2026-07-10T00:00:00Z',
      updated_at: '2026-07-10T00:00:00Z',
    }
    const values = toFormValues(policy)
    expect(values.schedule_value).toBe(7)
    expect(values.schedule_unit).toBe('days')
    expect(values.min_interval_value).toBe(1)
    expect(values.min_interval_unit).toBe('days')
    expect(values.max_auto_promotions).toBe(0)
  })
})

describe('budgetDisarmsAutomation', () => {
  it('flags the contradiction between automatic mode and a zero budget', () => {
    expect(budgetDisarmsAutomation(form({ approval_mode: 'automatic', max_auto_promotions: 0 }))).toBe(
      true,
    )
    expect(budgetDisarmsAutomation(form({ approval_mode: 'automatic', max_auto_promotions: 2 }))).toBe(
      false,
    )
    expect(
      budgetDisarmsAutomation(form({ approval_mode: 'approval_required', max_auto_promotions: 0 })),
    ).toBe(false)
  })
})

import { describe, expect, it } from 'vitest'
import {
  formatLimit,
  formatPrice,
  limitLabel,
  mergePrice,
  planFeatures,
  planPrice,
} from './subscription'
import type { SubscriptionPlan } from './subscription'

function plan(overrides: Partial<SubscriptionPlan> = {}): SubscriptionPlan {
  return {
    id: '00000000-0000-0000-0000-000000000000',
    code: 'regular',
    name: 'Regular',
    description: '',
    limits: {},
    is_default: true,
    is_active: true,
    sort_order: 1,
    created_at: '2026-07-15T00:00:00Z',
    updated_at: '2026-07-15T00:00:00Z',
    ...overrides,
  }
}

describe('formatLimit', () => {
  it('renders a set limit', () => {
    expect(formatLimit({ max_solutions: 3 }, 'max_solutions')).toBe('3')
  })
  it('treats an absent key as unlimited', () => {
    expect(formatLimit({}, 'max_solutions')).toBe('Unlimited')
    expect(formatLimit(undefined, 'max_workspaces')).toBe('Unlimited')
  })
  it('treats a zero limit as zero, not unlimited', () => {
    expect(formatLimit({ max_deployments: 0 }, 'max_deployments')).toBe('0')
  })
})

describe('formatPrice', () => {
  it('shows Free for 0', () => {
    expect(formatPrice(plan({ prices: [{ currency: 'IDR', amount: 0 }] }))).toBe('Free')
  })
  it('shows the amount in its currency', () => {
    expect(formatPrice(plan({ prices: [{ currency: 'IDR', amount: 150000 }] }))).toBe('IDR 150,000')
  })
  it('shows a dash when the plan has no price in the currency', () => {
    expect(formatPrice(plan({ prices: [] }))).toBe('—')
    // A USD price is dormant while the UI asks for IDR.
    expect(formatPrice(plan({ prices: [{ currency: 'USD', amount: 12 }] }))).toBe('—')
    expect(formatPrice(plan({ prices: [{ currency: 'USD', amount: 12 }] }), 'USD')).toBe('USD 12')
  })
})

describe('planPrice', () => {
  it('is case-insensitive on currency', () => {
    expect(planPrice(plan({ prices: [{ currency: 'IDR', amount: 5 }] }), 'idr')).toBe(5)
  })
})

describe('mergePrice', () => {
  it('replaces one currency and preserves the rest', () => {
    const existing = [
      { currency: 'IDR', amount: 100 },
      { currency: 'USD', amount: 12 },
    ]
    const merged = mergePrice(existing, 'IDR', 200)
    expect(merged).toContainEqual({ currency: 'IDR', amount: 200 })
    expect(merged).toContainEqual({ currency: 'USD', amount: 12 })
  })
  it('removes a currency on null, keeping a dormant one', () => {
    const merged = mergePrice([{ currency: 'USD', amount: 12 }], 'IDR', null)
    expect(merged).toEqual([{ currency: 'USD', amount: 12 }])
  })
})

describe('limitLabel', () => {
  it('maps a known key', () => {
    expect(limitLabel('max_solutions')).toBe('AI Solutions')
  })
  it('falls back to the raw key', () => {
    expect(limitLabel('unknown_key')).toBe('unknown_key')
  })
})

describe('planFeatures', () => {
  it('lists set entitlements in LIMIT_KEYS order', () => {
    expect(planFeatures({ max_workspaces: 5, max_solutions: 10 })).toEqual([
      '10 AI solutions',
      '5 workspaces',
    ])
  })
  it('singularizes a limit of 1', () => {
    expect(planFeatures({ max_solutions: 1, max_workspaces: 1 })).toEqual([
      '1 AI solution',
      '1 workspace',
    ])
  })
  it('renders an unlimited plan (no limits) as one unlimited line, never empty', () => {
    expect(planFeatures({})).toEqual(['Unlimited solutions, capabilities & workspaces'])
    expect(planFeatures(undefined)).toHaveLength(1)
  })
})

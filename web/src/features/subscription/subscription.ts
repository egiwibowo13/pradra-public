import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'

export type SubscriptionPlan = components['schemas']['SubscriptionPlan']
export type PlanLimits = components['schemas']['PlanLimits']
export type PlanUpsert = components['schemas']['PlanUpsert']
export type PlanPrice = components['schemas']['PlanPrice']
export type OrgSubscription = components['schemas']['OrgSubscription']
export type PublicPlan = components['schemas']['PublicPlan']

// DEFAULT_CURRENCY is the currency the catalog UI shows/edits by default (P-195).
// Other currencies (e.g. a dormant USD price) are preserved but not surfaced
// until a gateway makes them live.
export const DEFAULT_CURRENCY = 'IDR'

// The whitelisted entitlement keys, mirroring subscription.limitKeys in Go.
// Order here drives the limits editor's field order.
export const LIMIT_KEYS: { key: keyof PlanLimits; label: string; help: string }[] = [
  { key: 'max_solutions', label: 'AI Solutions', help: 'Max solutions across the whole org' },
  {
    key: 'max_capabilities_per_solution',
    label: 'Capabilities / solution',
    help: 'Max AI capabilities within one solution',
  },
  { key: 'max_workspaces', label: 'Workspaces', help: 'Max workspaces in the org' },
  { key: 'max_datasets', label: 'Datasets', help: 'Max datasets (reserved)' },
  { key: 'max_deployments', label: 'Deployments', help: 'Max deployments (reserved)' },
  { key: 'max_members', label: 'Members', help: 'Max members (reserved)' },
]

// limitLabel returns a human label for a limit key.
export function limitLabel(key: string): string {
  return LIMIT_KEYS.find((l) => l.key === key)?.label ?? key
}

// formatLimit renders a limit value, treating an absent key as unlimited.
export function formatLimit(limits: PlanLimits | undefined, key: keyof PlanLimits): string {
  const v = limits?.[key]
  return v === undefined || v === null ? 'Unlimited' : String(v)
}

// PricedPlan is the shared shape of anything carrying per-currency prices —
// both the admin `SubscriptionPlan` and the public `PublicPlan` satisfy it.
export type PricedPlan = { prices?: PlanPrice[] }

// planPrice returns a plan's amount in `currency` (case-insensitive), or
// undefined when the plan has no price in that currency (contact sales).
export function planPrice(p: PricedPlan, currency = DEFAULT_CURRENCY): number | undefined {
  const row = p.prices?.find((x) => x.currency.toUpperCase() === currency.toUpperCase())
  return row?.amount
}

// formatPrice renders a plan's price in `currency`: 'Free' for 0, an em dash
// when the plan has no price in that currency, otherwise the amount + currency.
export function formatPrice(p: PricedPlan, currency = DEFAULT_CURRENCY): string {
  const amt = planPrice(p, currency)
  if (amt === undefined) return '—'
  return amt === 0 ? 'Free' : formatMoney(amt, currency)
}

// mergePrice replaces (or removes) the amount for one currency within a price
// list, preserving every other currency (P-195 replace semantics never drop a
// dormant currency the editor doesn't surface). A null amount removes it.
export function mergePrice(
  existing: PlanPrice[] | undefined,
  currency: string,
  amount: number | null,
): PlanPrice[] {
  const cur = currency.toUpperCase()
  const kept = (existing ?? []).filter((p) => p.currency.toUpperCase() !== cur)
  if (amount === null) return kept
  return [...kept, { currency: cur, amount }]
}

export async function listPlans(includeInactive = false): Promise<SubscriptionPlan[]> {
  const { data, error } = await api.GET('/api/v1/subscription-plans', {
    params: { query: { include_inactive: includeInactive } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load plans'))
  return data.data
}

// listPublicPlans reads the anonymous pricing catalog (active plans only,
// marketing-safe fields). Used by the public landing page, which has no session.
export async function listPublicPlans(): Promise<PublicPlan[]> {
  const { data, error } = await api.GET('/api/v1/public/subscription-plans')
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load plans'))
  return data.data
}

// FEATURE_NOUNS gives each entitlement key a [singular, plural] noun for
// pricing-card copy. LIMIT_KEYS.label is the admin editor's column heading and
// reads wrong in a sentence ("1 ai solutions"), so bullets use these instead.
const FEATURE_NOUNS: Record<string, [string, string]> = {
  max_solutions: ['AI solution', 'AI solutions'],
  max_capabilities_per_solution: ['capability per solution', 'capabilities per solution'],
  max_workspaces: ['workspace', 'workspaces'],
  max_datasets: ['dataset', 'datasets'],
  max_deployments: ['deployment', 'deployments'],
  max_members: ['member', 'members'],
}

// planFeatures turns a plan's entitlements into pricing-card bullets, in
// LIMIT_KEYS order. A key absent from `limits` is unlimited; a plan with no
// limits at all (the top tier) yields a single "Unlimited everything" line, so
// the card is never empty.
export function planFeatures(limits: PlanLimits | undefined): string[] {
  const set = LIMIT_KEYS.filter((l) => limits?.[l.key] !== undefined && limits?.[l.key] !== null)
  if (set.length === 0) return ['Unlimited solutions, capabilities & workspaces']
  return set.map((l) => {
    const v = limits?.[l.key] as number
    const [one, many] = FEATURE_NOUNS[l.key] ?? [l.label.toLowerCase(), l.label.toLowerCase()]
    return `${v} ${v === 1 ? one : many}`
  })
}

export async function createPlan(body: PlanUpsert): Promise<SubscriptionPlan> {
  const { data, error } = await api.POST('/api/v1/subscription-plans', { body })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to create plan'))
  return data.data
}

export async function updatePlan(planID: string, body: PlanUpsert): Promise<SubscriptionPlan> {
  const { data, error } = await api.PATCH('/api/v1/subscription-plans/{planID}', {
    params: { path: { planID } },
    body,
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to update plan'))
  return data.data
}

export async function deletePlan(planID: string): Promise<void> {
  const { error } = await api.DELETE('/api/v1/subscription-plans/{planID}', {
    params: { path: { planID } },
  })
  if (error) throw new Error(errorMessage(error, 'Failed to delete plan'))
}

export async function getOrgSubscription(orgId: string): Promise<OrgSubscription> {
  const { data, error } = await api.GET('/api/v1/organizations/{id}/subscription', {
    params: { path: { id: orgId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load subscription'))
  return data.data
}

export async function changeOrgPlan(orgId: string, planId: string): Promise<OrgSubscription> {
  const { data, error } = await api.PUT('/api/v1/organizations/{id}/subscription', {
    params: { path: { id: orgId } },
    body: { plan_id: planId },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to change plan'))
  return data.data
}

// formatMoney renders an amount in its currency (no cents assumption — IDR has
// none). A zero/absent amount renders as an em dash.
export function formatMoney(amount?: number, currency?: string): string {
  if (amount === undefined || amount === null || amount === 0) return '—'
  return `${currency ?? ''} ${amount.toLocaleString()}`.trim()
}

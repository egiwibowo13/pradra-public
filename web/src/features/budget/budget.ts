import { api, errorDetails, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'

export type GenerativeBudget = components['schemas']['GenerativeBudget']
export type GenerativeBudgetUpsert = components['schemas']['GenerativeBudgetUpsert']
export type GenerativeSpend = components['schemas']['GenerativeSpend']
export type GenerativeBudgetScope = components['schemas']['GenerativeBudgetScope']

export function formatUSD(v: number | undefined | null): string {
  if (v === undefined || v === null) return '—'
  return `$${v.toFixed(4)}`
}

export function formatTokens(v: number | undefined | null): string {
  if (v === undefined || v === null) return '—'
  return v.toLocaleString()
}

// spendPercent computes the amber/red-at-80/100 progress a UI renders for a
// budget, or undefined when the budget has no USD limit to gauge against.
export function spendPercent(spentUSD: number, limitUSD: number | undefined | null): number | undefined {
  if (!limitUSD || limitUSD <= 0) return undefined
  return Math.min(100, Math.round((spentUSD / limitUSD) * 100))
}

export function progressBarColor(pct: number | undefined): string {
  if (pct === undefined) return 'bg-primary'
  if (pct >= 100) return 'bg-danger-bg0'
  if (pct >= 80) return 'bg-warning-bg0'
  return 'bg-primary'
}

// listBudgets returns orgId's own org budget plus every capability budget
// whose capability is pinned to an adapter owned by orgId (P-149) — the
// backend enforces this scope server-side, not just this call site.
export async function listBudgets(orgId: string): Promise<GenerativeBudget[]> {
  const { data, error } = await api.GET('/api/v1/organizations/{id}/generative-budgets', {
    params: { path: { id: orgId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load budgets'))
  return data.data ?? []
}

export async function upsertBudget(
  orgId: string,
  body: GenerativeBudgetUpsert,
): Promise<GenerativeBudget> {
  const { data, error } = await api.POST('/api/v1/organizations/{id}/generative-budgets', {
    params: { path: { id: orgId } },
    body,
  })
  if (error || !data) {
    const details = errorDetails(error)
    throw new Error(details[0] || errorMessage(error, 'Failed to save budget'))
  }
  return data.data
}

export async function deleteBudget(orgId: string, budgetId: string): Promise<void> {
  const { error } = await api.DELETE('/api/v1/organizations/{id}/generative-budgets/{budgetID}', {
    params: { path: { id: orgId, budgetID: budgetId } },
  })
  if (error) throw new Error(errorMessage(error, 'Failed to delete budget'))
}

export async function getSpend(
  orgId: string,
  capabilityId: string,
): Promise<Record<string, GenerativeSpend>> {
  const { data, error } = await api.GET(
    '/api/v1/organizations/{id}/generative-budgets/spend/{capability_id}',
    { params: { path: { id: orgId, capability_id: capabilityId } } },
  )
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load spend'))
  return data.data ?? {}
}

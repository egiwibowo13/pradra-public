import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import {
  formatUSD,
  getSpend,
  listBudgets,
  progressBarColor,
  spendPercent,
} from '../../../features/budget/budget'
import { useContextStore } from '../../../stores/context'

// BudgetSummaryCard is a read-only view of a capability's own budget on its
// detail page (P-149). Every budget is created/edited/deleted from the central
// /budgets page now — this replaces the old per-capability BudgetTab form so
// there is exactly one place that writes a budget.
export function BudgetSummaryCard({ capabilityId }: { capabilityId: string }) {
  const orgId = useContextStore((s) => s.organizationId)

  const budgetsQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['budgets', orgId],
    queryFn: () => listBudgets(orgId!),
  })
  const budget = (budgetsQuery.data ?? []).find(
    (b) => b.scope === 'capability' && b.capability_id === capabilityId,
  )

  const spendQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['budget-spend', orgId, capabilityId],
    queryFn: () => getSpend(orgId!, capabilityId),
  })
  const spend = spendQuery.data?.capability

  const pct = spend ? spendPercent(spend.cost_usd, budget?.limit_usd) : undefined

  return (
    <div className="rounded-lg border border-border p-4">
      <div className="flex items-center justify-between">
        <h3 className="text-sm font-semibold text-foreground">Budget</h3>
        <Link to="/budgets" className="text-xs text-primary hover:underline">
          Manage in Budgets →
        </Link>
      </div>
      {!orgId ? (
        <p className="mt-2 text-sm text-muted-foreground">
          Select an organization in the top bar to see budget status.
        </p>
      ) : budget ? (
        <div className="mt-2">
          <div className="text-sm">
            {formatUSD(spend?.cost_usd)} / {formatUSD(budget.limit_usd)} this period
            {!budget.enabled ? <span className="text-muted-foreground"> (not enforced)</span> : null}
          </div>
          {pct !== undefined ? (
            <div className="mt-2 h-1.5 w-full max-w-xs overflow-hidden rounded-full bg-muted">
              <div className={`h-full ${progressBarColor(pct)}`} style={{ width: `${pct}%` }} />
            </div>
          ) : null}
        </div>
      ) : (
        <p className="mt-2 text-sm text-muted-foreground">
          No budget set. This capability runs uncapped until a budget is set in Budgets.
        </p>
      )}
    </div>
  )
}

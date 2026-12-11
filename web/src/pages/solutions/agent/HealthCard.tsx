import { useQuery } from '@tanstack/react-query'
import { getHealth } from '../../../features/agent/agent'

// HealthCard is the production-monitoring summary (P-162). Sparse traffic
// (fewer than 5 runs in the window) reads as "not enough evidence", never as
// healthy or a fabricated 0 — the same rule drift monitoring follows.
export function HealthCard({ capabilityId }: { capabilityId: string }) {
  const healthQuery = useQuery({
    queryKey: ['agent-health', capabilityId],
    queryFn: () => getHealth(capabilityId, 24),
    refetchInterval: 30000,
  })
  const h = healthQuery.data
  if (!h) return null

  if (h.status === 'insufficient_evidence') {
    return (
      <div className="rounded-lg border border-border bg-card p-4">
        <p className="text-sm font-medium">Production health (24h)</p>
        <p className="mt-1 text-sm text-muted-foreground">
          Not enough evidence yet ({h.runs} run{h.runs === 1 ? '' : 's'} in the window).
        </p>
      </div>
    )
  }

  return (
    <div className="grid grid-cols-2 gap-3 rounded-lg border border-border bg-card p-4 sm:grid-cols-5">
      <Stat label="Runs (24h)" value={String(h.runs)} />
      <Stat label="Success rate" value={pct(h.success_rate)} />
      <Stat label="Violation rate" value={pct(h.violation_rate)} />
      <Stat label="Approval rate" value={pct(h.approval_rate)} />
      <Stat label="Avg. cost" value={h.avg_cost_usd !== undefined ? `$${h.avg_cost_usd.toFixed(4)}` : '—'} />
    </div>
  )
}

function pct(v: number | undefined): string {
  return v === undefined ? '—' : `${(v * 100).toFixed(0)}%`
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className="text-lg font-semibold tabular-nums">{value}</p>
    </div>
  )
}

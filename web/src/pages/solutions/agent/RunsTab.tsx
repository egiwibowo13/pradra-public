import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { StatusBadge } from '../../../components/ui/StatusBadge'
import { Button } from '../../../components/ui/button'
import { toast } from '../../../stores/toast'
import { listRuns, triggerRun } from '../../../features/agent/agent'

// RunsTab triggers new goal-shaped agent runs and lists run history. Each row
// links to the full trace on /agent-runs/:id.
export function RunsTab({ capabilityId }: { capabilityId: string }) {
  const queryClient = useQueryClient()
  const [goalText, setGoalText] = useState('{}')
  const [parseError, setParseError] = useState<string>()

  const runsQuery = useQuery({
    queryKey: ['agent-runs', capabilityId],
    queryFn: () => listRuns(capabilityId),
    refetchInterval: 5000,
  })

  const triggerMutation = useMutation({
    mutationFn: (goal: Record<string, unknown>) => triggerRun(capabilityId, goal),
    onSuccess: () => {
      toast.success('Run triggered')
      setParseError(undefined)
      void queryClient.invalidateQueries({ queryKey: ['agent-runs', capabilityId] })
    },
    onError: (err: Error) => toast.error('Trigger failed', err.message),
  })

  function submit() {
    let goal: Record<string, unknown>
    try {
      goal = JSON.parse(goalText) as Record<string, unknown>
    } catch (e) {
      setParseError((e as Error).message)
      return
    }
    setParseError(undefined)
    triggerMutation.mutate(goal)
  }

  return (
    <div className="space-y-4">
      <div className="rounded-lg border border-border bg-card p-4">
        <label htmlFor="agent-goal" className="block text-sm font-medium text-foreground">
          Goal (JSON, matches the input contract)
        </label>
        <textarea
          id="agent-goal"
          rows={4}
          spellCheck={false}
          className={`mt-2 w-full rounded-md border px-3 py-2 font-mono text-xs focus:outline-none ${
            parseError ? 'border-destructive/40' : 'border-input focus:border-ring focus:ring-2 focus:ring-ring/30'
          }`}
          value={goalText}
          onChange={(e) => setGoalText(e.target.value)}
        />
        {parseError ? (
          <p role="alert" className="mt-1 text-xs text-destructive">
            {parseError}
          </p>
        ) : null}
        <div className="mt-2 flex justify-end">
          <Button onClick={submit} disabled={triggerMutation.isPending}>
            {triggerMutation.isPending ? 'Starting…' : 'Trigger run'}
          </Button>
        </div>
      </div>

      <div className="overflow-hidden rounded-lg border border-border bg-card">
        {runsQuery.isLoading ? (
          <p className="p-4 text-sm text-muted-foreground">Loading…</p>
        ) : !runsQuery.data || runsQuery.data.length === 0 ? (
          <div className="p-10 text-center">
            <p className="text-sm font-medium">No runs yet</p>
          </div>
        ) : (
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border bg-muted/50 text-left text-xs uppercase tracking-wide text-muted-foreground">
                <th className="px-4 py-3 font-semibold">Run</th>
                <th className="px-4 py-3 font-semibold">Status</th>
                <th className="px-4 py-3 font-semibold">Turns</th>
                <th className="px-4 py-3 font-semibold">Cost</th>
                <th className="px-4 py-3 font-semibold">Violations</th>
                <th className="px-4 py-3 font-semibold">Started</th>
              </tr>
            </thead>
            <tbody>
              {runsQuery.data.map((r) => (
                <tr key={r.id} className="border-b border-border/60 last:border-0">
                  <td className="px-4 py-3">
                    <Link to={`/agent-runs/${r.id}`} className="font-mono text-xs text-primary hover:underline">
                      {r.id.slice(0, 8)}
                    </Link>
                  </td>
                  <td className="px-4 py-3">
                    <StatusBadge status={r.status} />
                  </td>
                  <td className="px-4 py-3 tabular-nums">{r.turns}</td>
                  <td className="px-4 py-3 tabular-nums">${r.cost_usd.toFixed(4)}</td>
                  <td className="px-4 py-3 tabular-nums">{r.violations}</td>
                  <td className="px-4 py-3 text-xs text-muted-foreground">
                    {r.started_at ? new Date(r.started_at).toLocaleString() : '—'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  )
}

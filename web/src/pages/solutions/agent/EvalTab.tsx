import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { StatusBadge } from '../../../components/ui/StatusBadge'
import { Button } from '../../../components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../../../components/ui/dialog'
import { toast } from '../../../stores/toast'
import {
  EVAL_METRIC_KEYS,
  activateGoldenSet,
  createGoldenSet,
  listEvalRuns,
  listGoldenSets,
  metricValue,
  runEvaluation,
} from '../../../features/agent/agent'

// EvalTab manages golden goal sets and evaluation runs (P-162). Every goal is
// driven through the REAL agent loop in eval mode (no side effects, no
// approval parks), scored into named metrics the P-051 acceptance gate reads
// on activation.
export function EvalTab({ capabilityId }: { capabilityId: string }) {
  const queryClient = useQueryClient()
  const [createOpen, setCreateOpen] = useState(false)
  const [goalsText, setGoalsText] = useState(
    '[\n  { "goal": {}, "expected": {} }\n]',
  )
  const [description, setDescription] = useState('')
  const [activateOnCreate, setActivateOnCreate] = useState(true)
  const [parseError, setParseError] = useState<string>()

  const setsQuery = useQuery({
    queryKey: ['agent-golden-sets', capabilityId],
    queryFn: () => listGoldenSets(capabilityId),
  })
  const evalsQuery = useQuery({
    queryKey: ['agent-evaluations', capabilityId],
    queryFn: () => listEvalRuns(capabilityId),
  })

  const invalidateSets = () =>
    void queryClient.invalidateQueries({ queryKey: ['agent-golden-sets', capabilityId] })
  const invalidateEvals = () =>
    void queryClient.invalidateQueries({ queryKey: ['agent-evaluations', capabilityId] })

  const createMutation = useMutation({
    mutationFn: (goals: { goal: Record<string, unknown>; expected: Record<string, unknown> }[]) =>
      createGoldenSet(capabilityId, { description, goals, activate: activateOnCreate }),
    onSuccess: () => {
      toast.success('Golden goal set created')
      setCreateOpen(false)
      setGoalsText('[\n  { "goal": {}, "expected": {} }\n]')
      setDescription('')
      invalidateSets()
    },
    onError: (err: Error) => toast.error('Create failed', err.message),
  })

  const activateMutation = useMutation({
    mutationFn: (version: number) => activateGoldenSet(capabilityId, version),
    onSuccess: () => {
      toast.success('Golden goal set activated')
      invalidateSets()
    },
    onError: (err: Error) => toast.error('Activation failed', err.message),
  })

  const runMutation = useMutation({
    mutationFn: () => runEvaluation(capabilityId),
    onSuccess: () => {
      toast.success('Evaluation scored')
      invalidateEvals()
    },
    onError: (err: Error) => toast.error('Evaluation failed', err.message),
  })

  function submitCreate() {
    let goals: { goal: Record<string, unknown>; expected: Record<string, unknown> }[]
    try {
      goals = JSON.parse(goalsText) as typeof goals
    } catch (e) {
      setParseError((e as Error).message)
      return
    }
    setParseError(undefined)
    createMutation.mutate(goals)
  }

  const activeSet = setsQuery.data?.find((s) => s.active)

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between rounded-lg border border-border bg-card p-4">
        <div>
          <p className="text-sm font-medium">
            Active golden goal set: {activeSet ? `v${activeSet.version}` : 'none'}
          </p>
          <p className="mt-0.5 text-xs text-muted-foreground">
            {activeSet ? `${activeSet.goals?.length ?? 0} goals` : 'Create one before evaluating.'}
          </p>
        </div>
        <div className="flex gap-2">
          <Button variant="outline" onClick={() => setCreateOpen(true)}>
            New golden set
          </Button>
          <Button disabled={!activeSet || runMutation.isPending} onClick={() => runMutation.mutate()}>
            {runMutation.isPending ? 'Scoring…' : 'Run evaluation'}
          </Button>
        </div>
      </div>

      <div>
        <h3 className="text-sm font-semibold">Golden goal set versions</h3>
        <div className="mt-2 space-y-2">
          {(setsQuery.data ?? []).map((s) => (
            <div
              key={s.id}
              className="flex items-center justify-between rounded-md border border-border p-3 text-sm"
            >
              <div>
                <span className="font-medium">v{s.version}</span>{' '}
                <span className="text-muted-foreground">· {s.goals?.length ?? 0} goals</span>
                {s.active ? (
                  <span className="ml-2 rounded-full bg-success-bg px-2 py-0.5 text-xs text-success-fg">
                    active
                  </span>
                ) : null}
              </div>
              {!s.active ? (
                <Button
                  variant="outline"
                  size="sm"
                  disabled={activateMutation.isPending}
                  onClick={() => activateMutation.mutate(s.version)}
                >
                  Activate
                </Button>
              ) : null}
            </div>
          ))}
          {(setsQuery.data ?? []).length === 0 ? (
            <p className="text-sm text-muted-foreground">No golden goal sets yet.</p>
          ) : null}
        </div>
      </div>

      <div>
        <h3 className="text-sm font-semibold">Evaluation runs</h3>
        <div className="mt-2 overflow-hidden rounded-lg border border-border bg-card">
          {(evalsQuery.data ?? []).length === 0 ? (
            <p className="p-4 text-sm text-muted-foreground">No evaluation runs yet.</p>
          ) : (
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b border-border bg-muted/50 text-left text-xs uppercase tracking-wide text-muted-foreground">
                  <th className="px-4 py-3 font-semibold">Set</th>
                  <th className="px-4 py-3 font-semibold">Status</th>
                  {EVAL_METRIC_KEYS.map((m) => (
                    <th key={m.key} className="px-4 py-3 font-semibold">
                      {m.label}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {evalsQuery.data!.map((run) => (
                  <tr key={run.id} className="border-b border-border/60 last:border-0">
                    <td className="px-4 py-3">v{run.golden_set_version}</td>
                    <td className="px-4 py-3">
                      <StatusBadge status={run.status} />
                    </td>
                    {EVAL_METRIC_KEYS.map((m) => (
                      <td key={m.key} className="px-4 py-3 tabular-nums">
                        {metricValue(run.report, m.key)?.toFixed(3) ?? '—'}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>New golden goal set</DialogTitle>
          </DialogHeader>
          <div className="space-y-3">
            <div>
              <label htmlFor="golden-desc" className="block text-sm font-medium text-foreground">
                Description
              </label>
              <input
                id="golden-desc"
                className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
              />
            </div>
            <div>
              <label htmlFor="golden-goals" className="block text-sm font-medium text-foreground">
                Goals (JSON array of {'{ goal, expected }'})
              </label>
              <textarea
                id="golden-goals"
                rows={10}
                spellCheck={false}
                className={`mt-2 w-full rounded-md border px-3 py-2 font-mono text-xs focus:outline-none ${
                  parseError ? 'border-destructive/40' : 'border-input focus:border-ring focus:ring-2 focus:ring-ring/30'
                }`}
                value={goalsText}
                onChange={(e) => setGoalsText(e.target.value)}
              />
              {parseError ? (
                <p role="alert" className="mt-1 text-xs text-destructive">
                  {parseError}
                </p>
              ) : null}
            </div>
            <label className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={activateOnCreate}
                onChange={(e) => setActivateOnCreate(e.target.checked)}
              />
              Activate immediately
            </label>
          </div>
          <DialogFooter>
            <DialogClose asChild>
              <Button type="button" variant="outline">
                Cancel
              </Button>
            </DialogClose>
            <Button onClick={submitCreate} disabled={createMutation.isPending}>
              {createMutation.isPending ? 'Creating…' : 'Create'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

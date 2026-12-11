import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useParams } from 'react-router-dom'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import { toast } from '../../stores/toast'
import {
  approveStep,
  getRun,
  rejectStep,
  runPollInterval,
  type AgentStep,
} from '../../features/agent/agent'
import { PageHeader } from '../../components/layout/PageHeader'

const KIND_LABELS: Record<string, string> = {
  plan: 'Plan',
  tool_call: 'Tool call',
  observation: 'Observation',
  finalize: 'Finalize',
}

// AgentRunDetailPage is the trace viewer + approval surface for one agent run
// (P-161/P-162): every step in order, with the exact proposed call for a
// parked consequential tool call and approve/reject actions. Polls while the
// run is still moving.
export function AgentRunDetailPage() {
  const { runId = '' } = useParams()
  const queryClient = useQueryClient()

  const runQuery = useQuery({
    queryKey: ['agent-run', runId],
    queryFn: () => getRun(runId),
    refetchInterval: (query) => runPollInterval(query.state.data),
  })
  const run = runQuery.data

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ['agent-run', runId] })

  const approveMutation = useMutation({
    mutationFn: (stepId: string) => approveStep(stepId),
    onSuccess: () => {
      toast.success('Approved', 'The run is resuming.')
      invalidate()
    },
    onError: (err: Error) => toast.error('Could not approve', err.message),
  })

  const rejectMutation = useMutation({
    mutationFn: (stepId: string) => rejectStep(stepId),
    onSuccess: () => {
      toast.success('Rejected', 'The run was failed.')
      invalidate()
    },
    onError: (err: Error) => toast.error('Could not reject', err.message),
  })

  if (runQuery.isLoading) return <p className="text-sm text-muted-foreground">Loading…</p>
  if (runQuery.isError || !run) {
    return (
      <div role="alert" className="text-sm text-destructive">
        Failed to load run.
      </div>
    )
  }

  const pending = approveMutation.isPending || rejectMutation.isPending

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav className="text-sm text-muted-foreground">
            <span className="font-mono">agent run {run.id.slice(0, 8)}</span>
          </nav>
        }
        title="Agent Run"
        badge={
          <>
            <StatusBadge status={run.status} />
            {run.eval_mode ? (
              <span className="rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground">
                evaluation
              </span>
            ) : null}
          </>
        }
      />

      <dl className="mt-4 grid grid-cols-[auto_1fr] gap-x-4 gap-y-3 rounded-lg border border-border bg-card p-4 text-sm lg:max-w-xl">
        <dt className="text-muted-foreground">Model</dt>
        <dd className="font-mono text-xs">{run.model_identifier || '—'}</dd>
        <dt className="text-muted-foreground">Turns</dt>
        <dd>{run.turns}</dd>
        <dt className="text-muted-foreground">Tokens</dt>
        <dd>
          {run.input_tokens} in / {run.output_tokens} out
        </dd>
        <dt className="text-muted-foreground">Cost</dt>
        <dd>${run.cost_usd.toFixed(4)}</dd>
        <dt className="text-muted-foreground">Tool cost weight</dt>
        <dd>{run.tool_cost_weight}</dd>
        <dt className="text-muted-foreground">Violations</dt>
        <dd>{run.violations}</dd>
        <dt className="text-muted-foreground">Started</dt>
        <dd>{run.started_at ? new Date(run.started_at).toLocaleString() : '—'}</dd>
        <dt className="text-muted-foreground">Finished</dt>
        <dd>{run.finished_at ? new Date(run.finished_at).toLocaleString() : '—'}</dd>
        {run.error ? (
          <>
            <dt className="text-muted-foreground">Error</dt>
            <dd className="text-danger-fg">{run.error}</dd>
          </>
        ) : null}
      </dl>

      <section className="mt-6">
        <h2 className="text-title">Goal</h2>
        <pre className="mt-2 max-w-2xl overflow-x-auto rounded-md bg-muted/50 p-3 text-xs">
          {JSON.stringify(run.goal, null, 2)}
        </pre>
      </section>

      {run.result ? (
        <section className="mt-6">
          <h2 className="text-title">Result</h2>
          <pre className="mt-2 max-w-2xl overflow-x-auto rounded-md bg-muted/50 p-3 text-xs">
            {JSON.stringify(run.result, null, 2)}
          </pre>
        </section>
      ) : null}

      <section className="mt-8">
        <h2 className="text-title">Trace</h2>
        {run.steps && run.steps.length > 0 ? (
          <ol className="mt-3 space-y-3">
            {run.steps.map((step) => (
              <StepCard
                key={step.id}
                step={step}
                pending={pending}
                onApprove={() => approveMutation.mutate(step.id)}
                onReject={() => rejectMutation.mutate(step.id)}
              />
            ))}
          </ol>
        ) : (
          <p className="mt-3 text-sm text-muted-foreground">No steps recorded yet.</p>
        )}
      </section>
    </div>
  )
}

function StepCard({
  step,
  pending,
  onApprove,
  onReject,
}: {
  step: AgentStep
  pending: boolean
  onApprove: () => void
  onReject: () => void
}) {
  const awaiting = step.status === 'awaiting_approval'
  return (
    <li className="rounded-lg border border-border bg-card p-4">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-3">
          <span className="text-xs text-muted-foreground">#{step.seq}</span>
          <span className="font-medium">{KIND_LABELS[step.kind] ?? step.kind}</span>
          {step.tool_name ? (
            <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">{step.tool_name}</span>
          ) : null}
          <StatusBadge status={step.status} />
          {step.violation ? (
            <span className="rounded-full bg-danger-bg px-2 py-0.5 text-xs text-danger-fg">
              guardrail violation
            </span>
          ) : null}
        </div>
        {awaiting ? (
          <div className="flex gap-2">
            <Button size="sm" disabled={pending} onClick={onApprove}>
              Approve
            </Button>
            <button
              type="button"
              disabled={pending}
              onClick={onReject}
              className="rounded-md border border-border bg-card px-3 py-1.5 text-sm text-danger-fg hover:bg-muted disabled:opacity-50"
            >
              Reject
            </button>
          </div>
        ) : null}
      </div>

      {awaiting && step.expires_at ? (
        <p className="mt-2 text-xs text-muted-foreground">
          Awaiting approval · expires {new Date(step.expires_at).toLocaleString()}
        </p>
      ) : null}

      {step.error ? <p className="mt-2 text-xs text-danger-fg">{step.error}</p> : null}

      {(step.input || step.output) && (
        <div className="mt-3 grid gap-3 sm:grid-cols-2">
          {step.input ? <JsonBlock label="Input" value={step.input} /> : null}
          {step.output ? <JsonBlock label="Output" value={step.output} /> : null}
        </div>
      )}
    </li>
  )
}

function JsonBlock({ label, value }: { label: string; value: unknown }) {
  return (
    <div>
      <p className="mb-1 text-xs font-semibold uppercase text-muted-foreground">{label}</p>
      <pre className="overflow-x-auto rounded-md bg-muted/50 p-2 text-xs">
        {JSON.stringify(value, null, 2)}
      </pre>
    </div>
  )
}

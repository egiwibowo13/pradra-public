import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from 'react-router-dom'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import {
  STEP_TYPE_LABELS,
  approveStep,
  fetchRun,
  rejectStep,
  runPollInterval,
  type WorkflowStepRun,
} from '../../features/workflows/workflow'
import { toast } from '../../stores/toast'
import { PageHeader } from '../../components/layout/PageHeader'

export function WorkflowRunDetailPage() {
  const { runId = '' } = useParams()
  const queryClient = useQueryClient()

  const runQuery = useQuery({
    queryKey: ['workflow-run', runId],
    queryFn: () => fetchRun(runId),
    // Poll until terminal, slowly while parked on an approval (trap #3).
    refetchInterval: (query) => runPollInterval(query.state.data?.status),
  })
  const run = runQuery.data

  const invalidate = () => queryClient.invalidateQueries({ queryKey: ['workflow-run', runId] })

  const approveMutation = useMutation({
    mutationFn: (stepRunId: string) => approveStep(stepRunId),
    onSuccess: () => {
      toast.success('Approved', 'The run is resuming.')
      void invalidate()
    },
    // 409 "guard no longer holds" (the recheck at approval) is shown, never
    // swallowed — the run stays parked and the guard state has moved (trap #4).
    onError: (err: Error) => toast.error('Could not approve', err.message),
  })

  const rejectMutation = useMutation({
    mutationFn: (stepRunId: string) => rejectStep(stepRunId, ''),
    onSuccess: () => {
      toast.success('Rejected', 'The run was failed.')
      void invalidate()
    },
    onError: (err: Error) => toast.error('Could not reject', err.message),
  })

  if (runQuery.isLoading) {
    return <p className="text-muted-foreground text-sm">Loading…</p>
  }
  if (runQuery.isError || !run) {
    return (
      <div role="alert" className="text-destructive text-sm">
        Failed to load run.
      </div>
    )
  }

  const pending = approveMutation.isPending || rejectMutation.isPending

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav className="text-muted-foreground text-sm">
            <Link to="/workflows" className="hover:underline">
              Workflows
            </Link>
            <span aria-hidden="true"> / </span>
            <Link to={`/workflows/${run.workflow_id}`} className="hover:underline">
              workflow
            </Link>
            <span aria-hidden="true"> / </span>
            <span className="font-mono">run {run.id.slice(0, 8)}</span>
          </nav>
        }
        title="Run"
        badge={<StatusBadge status={run.status} />}
      />

      <dl className="border-border bg-card mt-4 grid grid-cols-[auto_1fr] gap-x-4 gap-y-3 rounded-lg border p-4 text-sm lg:max-w-xl">
        <dt className="text-muted-foreground">Trigger</dt>
        <dd>{run.trigger}</dd>
        <dt className="text-muted-foreground">Version</dt>
        {/* The run pins the version it started with, not necessarily the current
            one (trap #7). */}
        <dd className="font-mono text-xs">{run.workflow_version_id.slice(0, 8)}</dd>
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

      <section className="mt-8">
        <h2 className="text-title">Steps</h2>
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
          <p className="text-muted-foreground mt-3 text-sm">
            No steps have run yet. This page refreshes as the run progresses.
          </p>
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
  step: WorkflowStepRun
  pending: boolean
  onApprove: () => void
  onReject: () => void
}) {
  const awaiting = step.status === 'awaiting_approval'
  return (
    <li className="border-border bg-card rounded-lg border p-4">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-3">
          <span className="font-mono font-medium">{step.step_key}</span>
          <StatusBadge status={step.status} />
          <span className="text-muted-foreground text-xs">{STEP_TYPE_LABELS[step.step_type]}</span>
          {/* attempt is shown, never a "retry" button: the executor retries with a
              stable idempotency key, so a manual re-run would risk a second side
              effect (trap #6). */}
          {step.attempt > 1 ? (
            <span className="text-muted-foreground text-xs">attempt {step.attempt}</span>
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
              className="border-border bg-card hover:bg-muted rounded-md border px-3 py-1.5 text-sm text-danger-fg disabled:opacity-50"
            >
              Reject
            </button>
          </div>
        ) : null}
      </div>

      {awaiting && step.expires_at ? (
        // Past TTL the scheduler expires the step and the run (trap #5) — say when.
        <p className="text-muted-foreground mt-2 text-xs">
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
      <p className="text-muted-foreground mb-1 text-xs font-semibold uppercase">{label}</p>
      <pre className="bg-muted/50 overflow-x-auto rounded-md p-2 text-xs">
        {JSON.stringify(value, null, 2)}
      </pre>
    </div>
  )
}

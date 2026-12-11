import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, errorMessage } from '../../api/client'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import {
  STEP_TYPE_LABELS,
  fetchWorkflow,
  formatInterval,
  isRunnable,
  type WorkflowRun,
  type WorkflowStep,
} from '../../features/workflows/workflow'
import { toast } from '../../stores/toast'
import { RunNowDialog } from './RunNowDialog'
import { PageHeader } from '../../components/layout/PageHeader'

export function WorkflowDetailPage() {
  const { workflowId = '' } = useParams()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [runOpen, setRunOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)

  const workflowQuery = useQuery({
    queryKey: ['workflow', workflowId],
    queryFn: () => fetchWorkflow(workflowId),
  })
  const workflow = workflowQuery.data

  const runsQuery = useQuery({
    queryKey: ['workflow-runs', workflowId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/workflows/{id}/runs', {
        params: { path: { id: workflowId }, query: { page: 1, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load runs')
      return data
    },
    // Poll while any run is still moving; stop once all are terminal.
    refetchInterval: (query) =>
      query.state.data?.data?.some(
        (r) => !['succeeded', 'failed', 'expired', 'cancelled'].includes(r.status),
      )
        ? 3000
        : false,
  })

  const deleteMutation = useMutation({
    mutationFn: async () => {
      const { error } = await api.DELETE('/api/v1/workflows/{id}', {
        params: { path: { id: workflowId } },
      })
      if (error) throw new Error(errorMessage(error, 'Failed to delete workflow'))
    },
    onSuccess: () => {
      toast.success('Workflow deleted')
      if (workflow) {
        void queryClient.invalidateQueries({ queryKey: ['workflows', workflow.workspace_id] })
      }
      navigate('/workflows')
    },
    onError: (err: Error) => {
      setDeleteOpen(false)
      toast.error('Delete failed', err.message)
    },
  })

  if (workflowQuery.isLoading) {
    return <p className="text-muted-foreground text-sm">Loading…</p>
  }
  if (workflowQuery.isError || !workflow) {
    return (
      <div role="alert" className="text-destructive text-sm">
        Failed to load workflow.
      </div>
    )
  }

  const version = workflow.current_version
  const def = version?.definition
  const runnable = isRunnable(workflow)
  const archived = workflow.status === 'archived'

  const runColumns: Column<WorkflowRun>[] = [
    {
      key: 'status',
      header: 'Status',
      render: (r) => <StatusBadge status={r.status} />,
    },
    { key: 'trigger', header: 'Trigger', className: 'text-muted-foreground', render: (r) => r.trigger },
    {
      key: 'started',
      header: 'Started',
      className: 'text-muted-foreground',
      render: (r) =>
        r.started_at ? new Date(r.started_at).toLocaleString() : new Date(r.created_at).toLocaleString(),
    },
    {
      key: 'detail',
      header: 'Detail',
      render: (r) =>
        r.status === 'failed' && r.error ? (
          <span className="text-xs text-danger-fg" title={r.error}>
            {truncate(r.error)}
          </span>
        ) : (
          <span className="text-muted-foreground text-xs">{r.current_step_key || '—'}</span>
        ),
    },
  ]

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav className="text-muted-foreground text-sm">
            <Link to="/workflows" className="hover:underline">
              Workflows
            </Link>
            <span aria-hidden="true"> / </span>
            <span>{workflow.name}</span>
          </nav>
        }
        title={workflow.name}
        badge={<StatusBadge status={workflow.status} />}
        description={workflow.description || undefined}
        actions={
          <>
            {/* Archived workflows refuse every trigger, so the run button is gone;
                a disabled workflow still runs manually, so it stays (trap #12). */}
            {!archived ? (
              <Button disabled={!runnable} onClick={() => setRunOpen(true)}>
                Run now
              </Button>
            ) : null}
            <Button variant="outline" onClick={() => navigate(`/workflows/${workflowId}/edit`)}>
              Edit
            </Button>
            <Button
              variant="outline"
              onClick={() => setDeleteOpen(true)}
              className="text-danger-fg"
            >
              Delete
            </Button>
          </>
        }
      />

      {/* A version that failed validation (or drifted invalid on a trigger) cannot
          run until it is re-saved — say so instead of a dead Run button (trap #2). */}
      {version && version.validation_status === 'invalid' ? (
        <div className="mt-4 rounded-md border border-danger/40 bg-danger-bg p-4 text-sm text-danger-fg">
          <p className="font-medium">This definition is invalid and cannot run.</p>
          <p className="mt-1">
            A referenced capability contract likely changed. Edit the workflow and save again to
            re-validate it.
          </p>
          {version.validation_errors && version.validation_errors.length > 0 ? (
            <ul className="mt-2 list-disc space-y-0.5 pl-5">
              {version.validation_errors.map((iss, i) => (
                <li key={i}>
                  {iss.step ? <span className="font-mono">{iss.step}</span> : null}
                  {iss.step && iss.field ? '.' : ''}
                  {iss.field ? <span className="font-mono">{iss.field}</span> : null}
                  {iss.step || iss.field ? ' — ' : ''}
                  {iss.issue}
                </li>
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}

      <section className="mt-6 grid gap-6 lg:grid-cols-2">
        <div className="border-border bg-card rounded-lg border p-4">
          <div className="flex items-center justify-between">
            <h2 className="text-title">Definition</h2>
            {version ? (
              <span className="flex items-center gap-2">
                <StatusBadge status={version.validation_status} />
                <span className="text-muted-foreground text-xs">v{version.version}</span>
              </span>
            ) : null}
          </div>
          {def ? (
            <ol className="mt-3 space-y-2 text-sm">
              {def.steps.map((s) => (
                <li key={s.key} className="border-border/60 rounded-md border px-3 py-2">
                  <div className="flex items-center justify-between">
                    <span className="font-mono font-medium">
                      {s.key}
                      {def.start === s.key ? (
                        <span className="bg-muted text-muted-foreground ml-2 rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase">
                          start
                        </span>
                      ) : null}
                    </span>
                    <span className="text-muted-foreground text-xs">{STEP_TYPE_LABELS[s.type]}</span>
                  </div>
                  <p className="text-muted-foreground mt-1 text-xs">{describeEdges(s)}</p>
                </li>
              ))}
            </ol>
          ) : (
            <p className="text-muted-foreground mt-3 text-sm">No definition.</p>
          )}
        </div>

        <dl className="border-border bg-card grid h-fit grid-cols-[auto_1fr] gap-x-4 gap-y-3 rounded-lg border p-4 text-sm">
          <dt className="text-muted-foreground">Schedule</dt>
          <dd>{workflow.schedule_enabled ? formatInterval(workflow.schedule_interval_seconds) : 'Manual only'}</dd>
          <dt className="text-muted-foreground">Next run</dt>
          <dd>{workflow.next_run_at ? new Date(workflow.next_run_at).toLocaleString() : '—'}</dd>
          <dt className="text-muted-foreground">Last run</dt>
          <dd>{workflow.last_run_at ? new Date(workflow.last_run_at).toLocaleString() : 'Never'}</dd>
          <dt className="text-muted-foreground">Triggers</dt>
          <dd>
            {def?.triggers?.length
              ? def.triggers.map((t) => (t.kind === 'event' ? t.event : t.kind)).join(', ')
              : 'api'}
          </dd>
        </dl>
      </section>

      <section className="mt-8">
        <h2 className="text-title">Runs</h2>
        <div className="mt-3">
          <DataTable
            columns={runColumns}
            rows={runsQuery.data?.data}
            rowKey={(r) => r.id}
            onRowClick={(r) => navigate(`/workflow-runs/${r.id}`)}
            isLoading={runsQuery.isLoading}
            isError={runsQuery.isError}
            emptyTitle="No runs yet"
            emptyDescription="Trigger a run to see its step-by-step progress here."
          />
        </div>
      </section>

      <RunNowDialog
        open={runOpen}
        onOpenChange={setRunOpen}
        workflowId={workflowId}
        triggerInputs={def?.trigger_inputs ?? []}
        onStarted={(runId) => {
          void queryClient.invalidateQueries({ queryKey: ['workflow-runs', workflowId] })
          navigate(`/workflow-runs/${runId}`)
        }}
      />

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title="Delete this workflow?"
        description="The workflow and its schedule are removed. Runs it already produced are kept."
        confirmLabel="Delete workflow"
        danger
        pending={deleteMutation.isPending}
        onConfirm={() => deleteMutation.mutate()}
      />
    </div>
  )
}

// A one-line summary of where a step hands control next, so the definition reads
// as a flow without a graphical canvas.
function describeEdges(s: WorkflowStep): string {
  if (s.type === 'condition') {
    const parts: string[] = []
    if (s.on_true) parts.push(`true → ${s.on_true}`)
    if (s.on_false) parts.push(`false → ${s.on_false}`)
    return parts.length ? parts.join(' · ') : 'terminal'
  }
  return s.next ? `→ ${s.next}` : 'terminal'
}

function truncate(s: string, max = 80): string {
  return s.length > max ? `${s.slice(0, max)}…` : s
}

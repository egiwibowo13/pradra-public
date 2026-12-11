import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../../components/ui/dialog'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { toast } from '../../stores/toast'
import { EvaluationReport } from './EvaluationReport'
import { LifecycleRail, TimelineSpine, SpineNode, type RailStage } from '../../components/lifecycle'
import { PageHeader } from '../../components/layout/PageHeader'

type Evaluation = components['schemas']['Evaluation']
type AcceptanceCheck = components['schemas']['AcceptanceCheck']

const ACTIVE_STATUSES = new Set(['queued', 'running'])

// Registry promotion stepper (as-built stage keys). Read-only — the stage is
// earned by the publish/activate actions, never a button that fakes it.
// Archived is a terminal off-ramp, shown as a banner, not a progress step.
const MODEL_STEPS: RailStage[] = [
  { key: 'candidate', label: 'Candidate' },
  { key: 'staging', label: 'Staging' },
  { key: 'production', label: 'Production' },
]
const DEFAULT_SPLIT = { train_ratio: 0.7, validation_ratio: 0.1, test_ratio: 0.2, seed: 42 }

// ── Publish/Activate/Rollback share a capability_id text field ───────────────
function CapabilityIdField({
  id,
  value,
  onChange,
  required,
  hint,
}: {
  id: string
  value: string
  onChange: (v: string) => void
  required?: boolean
  hint: string
}) {
  return (
    <div>
      <label htmlFor={id} className="block text-sm font-medium text-foreground">
        Capability ID {required ? <span aria-hidden="true">*</span> : '(optional)'}
      </label>
      <input
        id={id}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder="00000000-0000-0000-0000-000000000000"
        className="mt-2 w-full rounded-md border border-input px-3 py-2 font-mono text-xs focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
      />
      <p className="mt-1 text-xs text-muted-foreground">{hint}</p>
    </div>
  )
}

function AcceptanceResult({ check }: { check: AcceptanceCheck }) {
  return (
    <div className="mt-3 rounded-md border border-border p-3">
      <p className="text-sm font-medium">
        Gate:{' '}
        <span className={check.passed ? 'text-success-fg' : 'text-destructive'}>
          {check.passed ? 'PASS' : 'FAIL'}
        </span>
      </p>
      {check.checks?.length ? (
        <ul className="mt-2 space-y-1 text-xs">
          {check.checks.map((c, i) => (
            <li key={i} className="flex items-center gap-2 tabular-nums">
              <span className={c.passed ? 'text-success-fg' : 'text-destructive'}>
                {c.passed ? '✓' : '✗'}
              </span>
              <span className="font-mono">
                {c.metric} {c.operator} {c.threshold}
              </span>
              <span className="text-muted-foreground">
                (actual: {typeof c.actual === 'number' ? c.actual.toFixed(4) : '—'})
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <p className="mt-1 text-xs text-muted-foreground">No criteria — nothing gates this publish.</p>
      )}
    </div>
  )
}

export function ModelDetailPage() {
  const { modelId = '' } = useParams()
  const queryClient = useQueryClient()
  const workspaceId = useRequiredWorkspace()

  const [runEvalOpen, setRunEvalOpen] = useState(false)
  const [publishOpen, setPublishOpen] = useState(false)
  const [activateOpen, setActivateOpen] = useState(false)
  const [rollbackOpen, setRollbackOpen] = useState(false)

  const [split, setSplit] = useState(DEFAULT_SPLIT)
  const [publishCap, setPublishCap] = useState('')
  const [activateCap, setActivateCap] = useState('')
  const [rollbackCap, setRollbackCap] = useState('')
  const [gate, setGate] = useState<AcceptanceCheck | null>(null)
  const [selectedEval, setSelectedEval] = useState('')

  const modelQuery = useQuery({
    queryKey: ['model', modelId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/models/{id}', {
        params: { path: { id: modelId } },
      })
      if (error || !data) throw new Error('Failed to load model')
      return data.data
    },
  })
  const model = modelQuery.data

  const promotionsQuery = useQuery({
    queryKey: ['model-promotions', modelId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/models/{id}/promotions', {
        params: { path: { id: modelId } },
      })
      if (error || !data) throw new Error('Failed to load promotions')
      return data.data
    },
  })

  const evalsQuery = useQuery({
    queryKey: ['evaluations', workspaceId, modelId],
    enabled: !!workspaceId,
    refetchInterval: (query) =>
      query.state.data?.some((e) => ACTIVE_STATUSES.has(e.status)) ? 3000 : false,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/evaluations', {
        params: { query: { workspace_id: workspaceId, model_id: modelId, page: 1, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load evaluations')
      return data.data
    },
  })

  const reportQuery = useQuery({
    queryKey: ['evaluation-report', selectedEval],
    enabled: !!selectedEval,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/evaluations/{id}/report', {
        params: { path: { id: selectedEval } },
      })
      if (error || !data) throw new Error('Failed to load report')
      return data.data as Record<string, unknown>
    },
  })

  function invalidateRegistry() {
    void queryClient.invalidateQueries({ queryKey: ['model', modelId] })
    void queryClient.invalidateQueries({ queryKey: ['model-promotions', modelId] })
    void queryClient.invalidateQueries({ queryKey: ['models', workspaceId] })
  }

  const runEvalMutation = useMutation({
    mutationFn: async () => {
      const sum = split.train_ratio + split.validation_ratio + split.test_ratio
      if (Math.abs(sum - 1) > 0.001) throw new Error('Split ratios must sum to 1.0')
      const { data, error } = await api.POST('/api/v1/evaluations', {
        body: { workspace_id: workspaceId, model_id: modelId, split },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to submit evaluation'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Evaluation queued', 'Poll the run until it succeeds, then open its report.')
      setRunEvalOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['evaluations', workspaceId, modelId] })
    },
    onError: (err) => toast.error('Evaluation failed', err.message),
  })

  const publishMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST('/api/v1/models/{id}/publish', {
        params: { path: { id: modelId } },
        body: publishCap.trim() ? { capability_id: publishCap.trim() } : {},
      })
      if (error || !data) throw new Error(errorMessage(error, 'Publish failed'))
      return data.data
    },
    onSuccess: (result) => {
      toast.success('Model published', `Now at stage ${result.model.stage}`)
      setPublishOpen(false)
      setGate(null)
      invalidateRegistry()
    },
    onError: (err) => toast.error('Publish failed', err.message),
  })

  const acceptanceMutation = useMutation({
    mutationFn: async () => {
      if (!publishCap.trim()) throw new Error('Enter a capability ID to preview the gate')
      const { data, error } = await api.POST('/api/v1/models/{id}/acceptance-check', {
        params: { path: { id: modelId } },
        body: { capability_id: publishCap.trim() },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Acceptance check failed'))
      return data.data
    },
    onSuccess: (check) => setGate(check),
    onError: (err) => toast.error('Check failed', err.message),
  })

  const activateMutation = useMutation({
    mutationFn: async () => {
      if (!activateCap.trim()) throw new Error('Capability ID is required')
      const { data, error } = await api.POST('/api/v1/models/{id}/activate', {
        params: { path: { id: modelId } },
        body: { capability_id: activateCap.trim() },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Activate failed'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Model activated for capability')
      setActivateOpen(false)
      invalidateRegistry()
    },
    onError: (err) => toast.error('Activate failed', err.message),
  })

  const rollbackMutation = useMutation({
    mutationFn: async () => {
      if (!rollbackCap.trim()) throw new Error('Capability ID is required')
      const { data, error } = await api.POST('/api/v1/models/{id}/rollback', {
        params: { path: { id: modelId } },
        body: { capability_id: rollbackCap.trim() },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Rollback failed'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Rolled back to prior active version')
      setRollbackOpen(false)
      invalidateRegistry()
    },
    onError: (err) => toast.error('Rollback failed', err.message),
  })

  const evalColumns: Column<Evaluation>[] = [
    {
      key: 'id',
      header: 'Run',
      render: (e) => <span className="font-mono text-xs">{e.id.slice(0, 8)}</span>,
    },
    { key: 'status', header: 'Status', render: (e) => <StatusBadge status={e.status} /> },
    {
      key: 'split',
      header: 'Test split',
      className: 'text-muted-foreground tabular-nums',
      render: (e) => `${Math.round((e.split?.test_ratio ?? 0) * 100)}%`,
    },
    {
      key: 'created_at',
      header: 'Started',
      className: 'text-muted-foreground',
      render: (e) => new Date(e.created_at).toLocaleString(),
    },
    {
      key: 'actions',
      header: '',
      render: (e) => (
        <div className="flex justify-end">
          {e.status === 'succeeded' ? (
            <button
              type="button"
              onClick={(ev) => {
                ev.stopPropagation()
                setSelectedEval(e.id)
              }}
              className="rounded-md border border-input px-2 py-1 text-xs hover:bg-muted"
            >
              View report
            </button>
          ) : e.status === 'failed' ? (
            <span className="text-xs text-destructive" title={e.error}>
              {e.error ? 'error' : 'failed'}
            </span>
          ) : null}
        </div>
      ),
    },
  ]

  if (modelQuery.isLoading) return <p className="text-sm text-muted-foreground">Loading model…</p>
  if (modelQuery.isError || !model) {
    return (
      <div
        role="alert"
        className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
      >
        Failed to load model.
      </div>
    )
  }

  const isArchived = model.stage === 'archived'
  const modelStep = MODEL_STEPS.some((s) => s.key === model.stage) ? model.stage : 'candidate'

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav aria-label="Breadcrumb" className="text-sm text-muted-foreground">
            <Link to="/models" className="hover:underline">
              Models
            </Link>{' '}
            / {model.name} v{model.version}
          </nav>
        }
        title={
          <>
            {model.name} <span className="text-muted-foreground">v{model.version}</span>
          </>
        }
        badge={<StatusBadge status={model.stage} />}
        actions={
          <>
            <Button
              onClick={() => setPublishOpen(true)}
              disabled={model.stage === 'production' || model.stage === 'archived'}
            >
              Publish
            </Button>
            <Button
              variant="outline"
              onClick={() => setActivateOpen(true)}
              disabled={model.stage !== 'production'}
              title={model.stage !== 'production' ? 'Only production models can be activated' : undefined}
            >
              Activate
            </Button>
            <Button variant="outline" onClick={() => setRollbackOpen(true)}>
              Rollback
            </Button>
          </>
        }
      />

      {isArchived ? (
        <div
          role="status"
          className="my-5 rounded-lg border border-border bg-muted/50 px-4 py-3 text-sm text-muted-foreground"
        >
          This version is <span className="font-medium text-foreground">archived</span> — it no longer
          serves traffic. A newer version took its place; it is retained for lineage and rollback.
        </div>
      ) : (
        <>
          <LifecycleRail
            stages={MODEL_STEPS}
            current={modelStep}
            interactive={false}
            ariaLabel="Registry promotion"
          />
          <div className="mb-2 rounded-lg border border-border bg-card px-4 py-3">
            <p className="text-sm text-muted-foreground">
              <span className="font-medium text-foreground">Next: </span>
              {modelStep === 'candidate' ? (
                <>
                  Run an evaluation below, then <span className="text-foreground">Publish</span> to
                  promote to Staging — the capability&rsquo;s acceptance criteria gate the publish.
                </>
              ) : modelStep === 'staging' ? (
                <>
                  <span className="text-foreground">Publish</span> to promote to Production once the
                  evaluation clears the acceptance gate.
                </>
              ) : (
                <>
                  <span className="text-foreground">Activate</span> to serve this version for a
                  capability, or <span className="text-foreground">Rollback</span> to the prior
                  version — a pointer switch, never a retrain.
                </>
              )}
            </p>
          </div>
        </>
      )}

      <section className="mt-6 overflow-hidden rounded-xl border border-border bg-card">
        <div className="border-b border-border px-5 py-3.5">
          <h2 className="text-title">Details</h2>
        </div>
        <dl className="divide-y divide-border text-sm">
          <div className="grid grid-cols-1 gap-1 px-5 py-3 sm:grid-cols-4 sm:gap-4">
            <dt className="text-muted-foreground">Algorithm</dt>
            <dd className="sm:col-span-3">
              <code className="rounded bg-muted px-1.5 py-0.5 text-xs text-foreground">
                {model.algorithm}
              </code>
            </dd>
          </div>
          <div className="grid grid-cols-1 gap-1 px-5 py-3 sm:grid-cols-4 sm:gap-4">
            <dt className="text-muted-foreground">Experiment</dt>
            <dd className="sm:col-span-3">
              <Link
                to={`/training/experiments/${model.experiment_id}`}
                className="font-mono text-xs text-primary break-all hover:underline"
              >
                {model.experiment_id}
              </Link>
            </dd>
          </div>
          <div className="grid grid-cols-1 gap-1 px-5 py-3 sm:grid-cols-4 sm:gap-4">
            <dt className="text-muted-foreground">Feature set version</dt>
            <dd className="font-mono text-xs break-all sm:col-span-3">{model.feature_set_version_id}</dd>
          </div>
          <div className="grid grid-cols-1 gap-1 px-5 py-3 sm:grid-cols-4 sm:gap-4">
            <dt className="text-muted-foreground">Artifact</dt>
            <dd className="font-mono text-xs break-all text-muted-foreground sm:col-span-3">
              {model.artifact_ref || '—'}
            </dd>
          </div>
          <div className="grid grid-cols-1 gap-1 px-5 py-3 sm:grid-cols-4 sm:gap-4">
            <dt className="text-muted-foreground">Registered</dt>
            <dd className="sm:col-span-3">{new Date(model.created_at).toLocaleString()}</dd>
          </div>
        </dl>
      </section>

      <section className="mt-8">
        <div className="flex items-center justify-between">
          <h2 className="text-title">Evaluations</h2>
          <Button size="sm" onClick={() => setRunEvalOpen(true)}>
            Run evaluation
          </Button>
        </div>
        <div className="mt-3">
          <DataTable
            columns={evalColumns}
            rows={evalsQuery.data}
            rowKey={(e) => e.id}
            isLoading={evalsQuery.isLoading}
            isError={evalsQuery.isError}
            emptyTitle="No evaluations yet"
            emptyDescription="Run a held-out evaluation to produce a metrics report and confusion matrix."
          />
        </div>
      </section>

      {selectedEval ? (
        <section className="mt-8">
          <h2 className="text-title">Report — {selectedEval.slice(0, 8)}</h2>
          <div className="mt-3">
            {reportQuery.isLoading ? (
              <p className="text-sm text-muted-foreground">Loading report…</p>
            ) : reportQuery.isError || !reportQuery.data ? (
              <p className="text-sm text-destructive">Failed to load report.</p>
            ) : (
              <EvaluationReport report={reportQuery.data} />
            )}
          </div>
        </section>
      ) : null}

      <section className="mt-8">
        <h2 className="text-title">Promotion history</h2>
        <div className="mt-4">
          {promotionsQuery.data?.length ? (
            <TimelineSpine>
              {promotionsQuery.data.map((p, i) => (
                <SpineNode
                  key={p.id}
                  state={i === 0 ? 'active' : 'done'}
                  title={
                    <>
                      <span className="font-medium">{p.action}</span>
                      <span className="text-muted-foreground font-normal">
                        {p.from_stage ?? '—'} → {p.to_stage ?? '—'}
                      </span>
                    </>
                  }
                  time={new Date(p.created_at).toLocaleString()}
                />
              ))}
            </TimelineSpine>
          ) : (
            <p className="rounded-lg border border-border bg-card p-4 text-sm text-muted-foreground">
              No registry actions recorded yet.
            </p>
          )}
        </div>
      </section>

      {/* Run evaluation dialog */}
      <Dialog open={runEvalOpen} onOpenChange={setRunEvalOpen}>
        <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Run evaluation</DialogTitle>
              <DialogDescription>
                Runs a held-out evaluation of this model. Ratios must sum to 1.0.
              </DialogDescription>
            </DialogHeader>
            <form
              className="space-y-3"
              onSubmit={(e) => {
                e.preventDefault()
                runEvalMutation.mutate()
              }}
              noValidate
            >
              <div className="grid grid-cols-2 gap-3">
                {(['train_ratio', 'validation_ratio', 'test_ratio'] as const).map((k) => (
                  <div key={k}>
                    <label htmlFor={`split-${k}`} className="block text-xs font-medium text-foreground">
                      {k.replace('_ratio', '')}
                    </label>
                    <input
                      id={`split-${k}`}
                      type="number"
                      step="0.05"
                      min={0}
                      max={1}
                      value={split[k]}
                      onChange={(e) => setSplit((s) => ({ ...s, [k]: Number(e.target.value) }))}
                      className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                    />
                  </div>
                ))}
                <div>
                  <label htmlFor="split-seed" className="block text-xs font-medium text-foreground">
                    seed
                  </label>
                  <input
                    id="split-seed"
                    type="number"
                    value={split.seed}
                    onChange={(e) => setSplit((s) => ({ ...s, seed: Number(e.target.value) }))}
                    className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  />
                </div>
              </div>
              <DialogFooter className="pt-1">
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button type="submit" disabled={runEvalMutation.isPending}>
                  {runEvalMutation.isPending ? 'Submitting…' : 'Run'}
                </Button>
              </DialogFooter>
            </form>
        </DialogContent>
      </Dialog>

      {/* Publish dialog */}
      <Dialog
        open={publishOpen}
        onOpenChange={(o) => {
          setPublishOpen(o)
          if (!o) setGate(null)
        }}
      >
        <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Publish one stage up</DialogTitle>
              <DialogDescription>
                Promotes {model.stage} → {model.stage === 'candidate' ? 'staging' : 'production'}. A
                capability with acceptance criteria gates the publish.
              </DialogDescription>
            </DialogHeader>
            <div className="space-y-3">
              <CapabilityIdField
                id="publish-cap"
                value={publishCap}
                onChange={(v) => {
                  setPublishCap(v)
                  setGate(null)
                }}
                hint="Leave blank to publish without a gate. Set it to enforce the capability's criteria."
              />
              {gate ? <AcceptanceResult check={gate} /> : null}
              <DialogFooter>
                <Button
                  variant="outline"
                  onClick={() => acceptanceMutation.mutate()}
                  disabled={acceptanceMutation.isPending || !publishCap.trim()}
                >
                  {acceptanceMutation.isPending ? 'Checking…' : 'Preview gate'}
                </Button>
                <Button onClick={() => publishMutation.mutate()} disabled={publishMutation.isPending}>
                  {publishMutation.isPending ? 'Publishing…' : 'Publish'}
                </Button>
              </DialogFooter>
            </div>
        </DialogContent>
      </Dialog>

      {/* Activate dialog */}
      <Dialog open={activateOpen} onOpenChange={setActivateOpen}>
        <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Activate for a capability</DialogTitle>
              <DialogDescription>
                Makes this production model the active version of a capability. The previously active
                version is archived.
              </DialogDescription>
            </DialogHeader>
            <div className="space-y-3">
              <CapabilityIdField
                id="activate-cap"
                value={activateCap}
                onChange={setActivateCap}
                required
                hint="The capability that will serve this model version."
              />
              <DialogFooter>
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button
                  onClick={() => activateMutation.mutate()}
                  disabled={activateMutation.isPending || !activateCap.trim()}
                >
                  {activateMutation.isPending ? 'Activating…' : 'Activate'}
                </Button>
              </DialogFooter>
            </div>
        </DialogContent>
      </Dialog>

      {/* Rollback dialog */}
      <Dialog open={rollbackOpen} onOpenChange={setRollbackOpen}>
        <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Roll back</DialogTitle>
              <DialogDescription>
                Re-activates the version that was active for the capability before this model.
              </DialogDescription>
            </DialogHeader>
            <div className="space-y-3">
              <CapabilityIdField
                id="rollback-cap"
                value={rollbackCap}
                onChange={setRollbackCap}
                required
                hint="The capability to roll back to its prior active version."
              />
              <DialogFooter>
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button
                  onClick={() => rollbackMutation.mutate()}
                  disabled={rollbackMutation.isPending || !rollbackCap.trim()}
                >
                  {rollbackMutation.isPending ? 'Rolling back…' : 'Rollback'}
                </Button>
              </DialogFooter>
            </div>
        </DialogContent>
      </Dialog>
    </div>
  )
}

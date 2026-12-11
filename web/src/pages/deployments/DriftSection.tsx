import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, errorMessage } from '../../api/client'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import {
  DATASET_SCORE_LABEL,
  formatPSI,
  formatSamples,
  formatWindow,
  hasModelDrift,
  hasScores,
  SEVERITY_CLASSES,
  skippedReason,
  sortByDrift,
  type DriftRun,
  type DriftSeverity,
  type FeatureDrift,
} from '../../features/drift/run'
import { toast } from '../../stores/toast'
import { Button } from '../../components/ui/button'

// Three distinct states, deliberately not collapsed into one error path:
//   ok          — a run exists
//   none        — 404: drift has never been evaluated for this deployment.
//                 Different from "evaluated, found no drift" — the distinction
//                 is the whole point of P-082.
//   unavailable — 503: no object storage, so the training CSV can't be read.
//                 A disabled feature, not a failure.
type LatestResult =
  | { kind: 'ok'; run: DriftRun }
  | { kind: 'none' }
  | { kind: 'unavailable' }
  | { kind: 'error' }

async function fetchLatest(deploymentId: string): Promise<LatestResult> {
  const { data, error, response } = await api.GET('/api/v1/deployments/{id}/drift', {
    params: { path: { id: deploymentId } },
  })
  if (response?.status === 404) return { kind: 'none' }
  if (response?.status === 503) return { kind: 'unavailable' }
  if (error || !data) return { kind: 'error' }
  return { kind: 'ok', run: data.data }
}

function SeverityBadge({ severity }: { severity: DriftSeverity }) {
  return (
    <span
      className={`rounded-full px-2 py-0.5 text-xs font-medium ${SEVERITY_CLASSES[severity] ?? SEVERITY_CLASSES.low}`}
    >
      {severity}
    </span>
  )
}

function StatTile({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="bg-muted rounded-md p-3">
      <dt className="text-muted-foreground text-xs">{label}</dt>
      <dd className="mt-1 text-base font-semibold tabular-nums">{value}</dd>
      {hint ? <p className="text-muted-foreground mt-1 text-xs">{hint}</p> : null}
    </div>
  )
}

const featureColumns: Column<FeatureDrift>[] = [
  { key: 'name', header: 'Feature', render: (f) => <span className="font-medium">{f.name}</span> },
  {
    key: 'kind',
    header: 'Kind',
    render: (f) => <span className="text-muted-foreground">{f.kind}</span>,
  },
  { key: 'psi', header: 'PSI', render: (f) => <span className="tabular-nums">{formatPSI(f.psi)}</span> },
  { key: 'kl', header: 'KL', render: (f) => <span className="tabular-nums">{formatPSI(f.kl)}</span> },
  { key: 'severity', header: 'Severity', render: (f) => <SeverityBadge severity={f.severity} /> },
]

/**
 * A run that measured nothing. Showing its `dataset_drift_score` of 0 here
 * would assert "no drift" on no evidence — the exact claim the backend refuses
 * to make by deleting the gauge instead of publishing a zero.
 */
function NoScores({ run }: { run: DriftRun }) {
  return (
    <div className="border-border bg-card rounded-md border p-4">
      <div className="flex items-center gap-2">
        <StatusBadge status={run.status} />
        <span className="text-sm font-medium">No drift score</span>
      </div>
      <p className="text-muted-foreground mt-2 text-sm">
        {run.status === 'skipped' ? skippedReason(run) : run.error || 'The drift run failed.'}
      </p>
    </div>
  )
}

function LatestRunView({ run }: { run: DriftRun }) {
  if (!hasScores(run)) return <NoScores run={run} />

  const features = sortByDrift(run.features)
  return (
    <div className="space-y-4">
      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <StatTile
          label={DATASET_SCORE_LABEL}
          value={formatPSI(run.dataset_drift_score)}
          hint="max across features, not the mean"
        />
        <StatTile
          label="Model drift (PSI)"
          // Absent means the capability has no target column, or too few
          // samples carried a prediction. It does not mean zero.
          value={hasModelDrift(run) ? formatPSI(run.prediction_drift_score as number) : 'Not measured'}
          hint={hasModelDrift(run) ? 'predictions vs training target' : 'no target column'}
        />
        <StatTile label="Samples" value={formatSamples(run.sample_count)} hint={formatWindow(run)} />
        <div className="bg-muted rounded-md p-3">
          <dt className="text-muted-foreground text-xs">Severity</dt>
          <dd className="mt-1">
            <SeverityBadge severity={run.severity} />
          </dd>
          <p className="text-muted-foreground mt-1 text-xs">
            {new Date(run.created_at).toLocaleString()}
          </p>
        </div>
      </dl>

      <div>
        <h3 className="text-sm font-medium">Per-feature drift</h3>
        <div className="mt-2">
          <DataTable
            columns={featureColumns}
            rows={features}
            rowKey={(f) => f.name}
            emptyTitle="No features scored"
            emptyDescription="The capability contract declares no input fields present in the training data."
          />
        </div>
      </div>
    </div>
  )
}

const runColumns: Column<DriftRun>[] = [
  {
    key: 'created_at',
    header: 'When',
    render: (r) => new Date(r.created_at).toLocaleString(),
  },
  { key: 'status', header: 'Status', render: (r) => <StatusBadge status={r.status} /> },
  {
    key: 'score',
    // Shorter than the stat tile's label, which carries the "max, not mean"
    // caveat. Same number, less room.
    header: 'Drift score (max PSI)',
    render: (r) =>
      hasScores(r) ? (
        <span className="tabular-nums">{formatPSI(r.dataset_drift_score)}</span>
      ) : (
        <span className="text-muted-foreground">—</span>
      ),
  },
  {
    key: 'severity',
    header: 'Severity',
    render: (r) =>
      hasScores(r) ? (
        <SeverityBadge severity={r.severity} />
      ) : (
        <span className="text-muted-foreground">—</span>
      ),
  },
  {
    key: 'samples',
    header: 'Samples',
    render: (r) => <span className="tabular-nums">{r.sample_count.toLocaleString()}</span>,
  },
]

export function DriftSection({ deploymentId }: { deploymentId: string }) {
  const queryClient = useQueryClient()
  const [page, setPage] = useState(1)

  // No refetchInterval: the backend sweep scores drift once an hour. Polling a
  // value that changes hourly only loads the API.
  const latestQuery = useQuery({
    queryKey: ['deployment-drift', deploymentId],
    queryFn: () => fetchLatest(deploymentId),
  })

  const runsQuery = useQuery({
    queryKey: ['deployment-drift-runs', deploymentId, page],
    queryFn: async () => {
      const { data, error, response } = await api.GET('/api/v1/deployments/{id}/drift-runs', {
        params: { path: { id: deploymentId }, query: { page, page_size: 10 } },
      })
      if (response?.status === 503) return null
      if (error || !data) throw new Error('Failed to load drift runs')
      return data
    },
  })

  // The first run for a model builds the baseline by reading the training CSV,
  // which can take seconds on a large dataset. It is synchronous and returns
  // 201 with the run — no job id, nothing to poll.
  const evaluate = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST('/api/v1/deployments/{id}/drift-runs', {
        params: { path: { id: deploymentId } },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Drift evaluation failed'))
      return data.data
    },
    onSuccess: (run) => {
      if (run.status === 'skipped') {
        toast.info('Drift not evaluated', skippedReason(run))
      } else {
        toast.success('Drift evaluated', `Severity ${run.severity}.`)
      }
      void queryClient.invalidateQueries({ queryKey: ['deployment-drift', deploymentId] })
      void queryClient.invalidateQueries({ queryKey: ['deployment-drift-runs', deploymentId] })
    },
    onError: (err: Error) => toast.error('Drift evaluation failed', err.message),
  })

  const latest = latestQuery.data
  const unavailable = latest?.kind === 'unavailable'

  return (
    <section className="mt-8">
      <div className="flex items-center justify-between">
        <h2 className="text-title">Drift</h2>
        {!unavailable ? (
          <Button
            size="sm"
            variant="outline"
            onClick={() => evaluate.mutate()}
            disabled={evaluate.isPending}
          >
            {evaluate.isPending ? 'Evaluating…' : 'Evaluate drift now'}
          </Button>
        ) : null}
      </div>

      <div className="mt-3">
        {latestQuery.isLoading ? (
          <p className="text-muted-foreground text-sm">Loading drift…</p>
        ) : unavailable ? (
          <p className="text-muted-foreground text-sm">
            Drift detection isn't configured for this environment.
          </p>
        ) : latest?.kind === 'none' ? (
          <p className="text-muted-foreground text-sm">
            Drift has never been evaluated for this deployment.
          </p>
        ) : latest?.kind === 'error' ? (
          <div
            role="alert"
            className="border-destructive/30 bg-destructive/10 text-destructive rounded-md border p-3 text-sm"
          >
            Failed to load drift data.
          </div>
        ) : latest?.kind === 'ok' ? (
          <LatestRunView run={latest.run} />
        ) : null}
      </div>

      {!unavailable ? (
        <div className="mt-6">
          <h3 className="text-sm font-medium">Run history</h3>
          <div className="mt-2">
            <DataTable
              columns={runColumns}
              rows={runsQuery.data?.data}
              rowKey={(r) => r.id}
              isLoading={runsQuery.isLoading}
              isError={runsQuery.isError}
              emptyTitle="No drift runs yet"
              emptyDescription="Runs appear here after the hourly sweep, or when you evaluate manually."
            />
            <PaginationBar page={runsQuery.data?.page} onPageChange={setPage} />
          </div>
        </div>
      ) : null}
    </section>
  )
}

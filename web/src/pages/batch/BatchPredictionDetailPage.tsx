import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api, errorMessage } from '../../api/client'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { StatusBadge } from '../../components/ui/StatusBadge'
import {
  canCancel,
  canDownload,
  fetchBatchJob,
  fetchDownloadUrl,
  hasRowFailures,
  pollInterval,
  progressLabel,
  progressPercent,
} from '../../features/batch/job'
import { toast } from '../../stores/toast'
import { PageHeader } from '../../components/layout/PageHeader'
import { Button } from '../../components/ui/button'

export function BatchPredictionDetailPage() {
  const { jobId = '' } = useParams()
  const queryClient = useQueryClient()
  const [cancelOpen, setCancelOpen] = useState(false)

  const jobQuery = useQuery({
    queryKey: ['batch-prediction', jobId],
    queryFn: () => fetchBatchJob(jobId),
    refetchInterval: (query) => pollInterval(query.state.data?.status),
  })
  const job = jobQuery.data

  const cancelMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST('/api/v1/batch-predictions/{id}/cancel', {
        params: { path: { id: jobId } },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to cancel job'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Batch job cancelled')
      setCancelOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['batch-prediction', jobId] })
    },
    onError: (err: Error) => {
      setCancelOpen(false)
      toast.error('Cancel failed', err.message)
    },
  })

  // The presigned link points at the storage host, not at this app, so it is
  // opened directly rather than fetched. See fetchDownloadUrl for why that host
  // may not resolve from a dev container.
  const downloadMutation = useMutation({
    mutationFn: () => fetchDownloadUrl(jobId),
    onSuccess: (url) => window.open(url, '_blank', 'noopener,noreferrer'),
    onError: (err: Error) => toast.error('Download failed', err.message),
  })

  if (jobQuery.isLoading) {
    return <p className="text-muted-foreground text-sm">Loading…</p>
  }
  if (jobQuery.isError || !job) {
    return (
      <div role="alert" className="text-destructive text-sm">
        Failed to load batch job.
      </div>
    )
  }

  const percent = progressPercent(job)

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav className="text-muted-foreground text-sm">
            <Link to="/batch-predictions" className="hover:underline">
              Batch predictions
            </Link>
            <span aria-hidden="true"> / </span>
            <span className="font-mono text-xs">{job.id.slice(0, 8)}</span>
          </nav>
        }
        title="Batch job"
        badge={<StatusBadge status={job.status} />}
        actions={
          <>
            {canDownload(job) ? (
              <Button
                variant="outline"
                disabled={downloadMutation.isPending}
                onClick={() => downloadMutation.mutate()}
              >
                {downloadMutation.isPending ? 'Preparing…' : 'Download results'}
              </Button>
            ) : null}
            {canCancel(job) ? (
              <Button variant="outline" onClick={() => setCancelOpen(true)}>
                Cancel job
              </Button>
            ) : null}
          </>
        }
      />

      {job.error ? (
        <div
          role="alert"
          className="mt-4 rounded-md border border-danger/40 bg-danger-bg p-3 text-sm text-danger-fg"
        >
          {job.error}
        </div>
      ) : null}

      {hasRowFailures(job) ? (
        <div className="mt-4 rounded-md border border-warning/40 bg-warning-bg p-3 text-sm text-warning-fg">
          {job.failed_rows.toLocaleString()} of {job.processed_rows.toLocaleString()} rows could not
          be scored. Those rows carry an <code>error</code> cell in the result file instead of a
          prediction; the rest were scored normally.
        </div>
      ) : null}

      <section className="mt-6 grid gap-6 lg:grid-cols-2">
        <div className="border-border bg-card rounded-lg border p-4">
          <h2 className="text-title">Progress</h2>
          <p className="mt-2 text-2xl font-semibold">{progressLabel(job)}</p>
          {percent === null ? (
            // total_rows is 0 until an uploaded file has been read through, so
            // there is no denominator to draw a bar against. Saying so beats a
            // bar stuck at 0% for the length of the job.
            <p className="text-muted-foreground mt-1 text-xs">
              Total row count is known once the input file has been read.
            </p>
          ) : (
            <div className="bg-muted mt-3 h-2 w-full overflow-hidden rounded-full">
              <div
                role="progressbar"
                aria-valuenow={percent}
                aria-valuemin={0}
                aria-valuemax={100}
                className="bg-primary h-full"
                style={{ width: `${percent}%` }}
              />
            </div>
          )}
        </div>

        <dl className="border-border bg-card grid grid-cols-2 gap-x-4 gap-y-3 rounded-lg border p-4 text-sm">
          <dt className="text-muted-foreground">Capability</dt>
          <dd className="font-mono text-xs">{job.capability_id}</dd>

          <dt className="text-muted-foreground">Deployment</dt>
          <dd>
            <Link
              to={`/deployments/${job.deployment_id}`}
              className="font-mono text-xs hover:underline"
            >
              {job.deployment_id.slice(0, 8)}
            </Link>
          </dd>

          <dt className="text-muted-foreground">Input format</dt>
          <dd>{job.input_format}</dd>

          <dt className="text-muted-foreground">Reference time</dt>
          <dd title="Frozen at submit so derived features resolve identically for every row.">
            {new Date(job.reference_time).toLocaleString()}
          </dd>

          <dt className="text-muted-foreground">Submitted</dt>
          <dd>{new Date(job.created_at).toLocaleString()}</dd>

          <dt className="text-muted-foreground">Finished</dt>
          <dd>{job.finished_at ? new Date(job.finished_at).toLocaleString() : '—'}</dd>
        </dl>
      </section>

      <ConfirmDialog
        open={cancelOpen}
        onOpenChange={setCancelOpen}
        title="Cancel this batch job?"
        description="The job stops after the chunk it is scoring and no result file is written. Rows already scored are discarded."
        confirmLabel="Confirm cancel"
        danger
        pending={cancelMutation.isPending}
        onConfirm={() => cancelMutation.mutate()}
      />
    </div>
  )
}

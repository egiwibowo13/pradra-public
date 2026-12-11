import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '../../api/client'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { type BatchJob, hasRowFailures, isTerminal, progressLabel } from '../../features/batch/job'
import { BatchSubmitDialog } from '../batch/BatchSubmitDialog'
import { Button } from '../../components/ui/button'

interface BatchSectionProps {
  workspaceId: string
  capabilityId: string
}

const RECENT_LIMIT = 5

/**
 * Batch prediction entry point on a deployment's page: submit against this
 * deployment's capability, and see its most recent jobs. The full history lives
 * at /batch-predictions.
 */
export function BatchSection({ workspaceId, capabilityId }: BatchSectionProps) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [submitOpen, setSubmitOpen] = useState(false)

  const jobsQuery = useQuery({
    queryKey: ['batch-predictions', workspaceId, 'capability', capabilityId],
    enabled: !!workspaceId && !!capabilityId,
    refetchInterval: (query) =>
      query.state.data?.some((j) => !isTerminal(j.status)) ? 3000 : false,
    queryFn: async (): Promise<BatchJob[]> => {
      const { data, error } = await api.GET('/api/v1/batch-predictions', {
        params: {
          query: {
            workspace_id: workspaceId,
            capability_id: capabilityId,
            page: 1,
            page_size: RECENT_LIMIT,
          },
        },
      })
      if (error || !data) throw new Error('Failed to load batch jobs')
      return data.data
    },
  })

  const jobs = jobsQuery.data ?? []

  return (
    <section className="mt-8">
      <div className="flex items-center justify-between">
        <h2 className="text-title">Batch predictions</h2>
        <Button size="sm" variant="outline" onClick={() => setSubmitOpen(true)}>
          New batch job
        </Button>
      </div>
      <p className="text-muted-foreground mt-1 text-sm">
        Score many records at once against this capability. Jobs run in the background and write a
        downloadable CSV.
      </p>

      <div className="border-border bg-card mt-3 rounded-lg border">
        {jobsQuery.isLoading ? (
          <p className="text-muted-foreground p-4 text-sm">Loading…</p>
        ) : jobsQuery.isError ? (
          <div role="alert" className="text-destructive p-4 text-sm">
            Failed to load batch jobs.
          </div>
        ) : jobs.length === 0 ? (
          <p className="text-muted-foreground p-6 text-center text-sm">No batch jobs yet.</p>
        ) : (
          <ul>
            {jobs.map((job) => (
              <li
                key={job.id}
                className="border-border/60 flex items-center justify-between border-b px-4 py-3 text-sm last:border-0"
              >
                <div className="flex items-center gap-3">
                  <Link
                    to={`/batch-predictions/${job.id}`}
                    className="font-mono text-xs hover:underline"
                  >
                    {job.id.slice(0, 8)}
                  </Link>
                  <StatusBadge status={job.status} />
                </div>
                <div className="text-muted-foreground flex items-center gap-4 text-xs">
                  <span>{progressLabel(job)}</span>
                  {hasRowFailures(job) ? (
                    <span className="rounded-full bg-warning-bg px-2 py-0.5 font-medium text-warning-fg">
                      {job.failed_rows.toLocaleString()} failed
                    </span>
                  ) : null}
                  <span>{new Date(job.created_at).toLocaleString()}</span>
                </div>
              </li>
            ))}
          </ul>
        )}
      </div>

      {jobs.length > 0 ? (
        <Link
          to="/batch-predictions"
          className="text-muted-foreground mt-2 inline-block text-sm hover:underline"
        >
          View all batch jobs
        </Link>
      ) : null}

      <BatchSubmitDialog
        open={submitOpen}
        onOpenChange={setSubmitOpen}
        workspaceId={workspaceId}
        capabilityId={capabilityId}
        onSubmitted={(jobId) => {
          void queryClient.invalidateQueries({ queryKey: ['batch-predictions', workspaceId] })
          navigate(`/batch-predictions/${jobId}`)
        }}
      />
    </section>
  )
}

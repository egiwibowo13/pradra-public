import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '../../api/client'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import {
  BATCH_STATUSES,
  type BatchJob,
  type BatchStatus,
  hasRowFailures,
  isTerminal,
  progressLabel,
} from '../../features/batch/job'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { BatchSubmitDialog } from './BatchSubmitDialog'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'

export function BatchPredictionsPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const workspaceId = useRequiredWorkspace()
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState<BatchStatus | ''>('')
  const [submitOpen, setSubmitOpen] = useState(false)

  const jobsQuery = useQuery({
    queryKey: ['batch-predictions', workspaceId, page, status],
    enabled: !!workspaceId,
    // Only poll while something on this page is still moving.
    refetchInterval: (query) =>
      query.state.data?.data?.some((j) => !isTerminal(j.status)) ? 3000 : false,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/batch-predictions', {
        params: {
          query: {
            workspace_id: workspaceId,
            page,
            page_size: 20,
            ...(status ? { status } : {}),
          },
        },
      })
      if (error || !data) throw new Error('Failed to load batch jobs')
      return data
    },
  })

  const columns: Column<BatchJob>[] = [
    {
      key: 'capability',
      header: 'Capability',
      render: (j) => <span className="font-mono text-xs">{j.capability_id.slice(0, 8)}</span>,
    },
    { key: 'status', header: 'Status', render: (j) => <StatusBadge status={j.status} /> },
    {
      key: 'progress',
      header: 'Rows',
      className: 'text-muted-foreground',
      render: (j) => progressLabel(j),
    },
    {
      key: 'failed',
      header: 'Failed rows',
      render: (j) =>
        hasRowFailures(j) ? (
          // A succeeded job with failed rows is normal, and easy to miss: those
          // rows carry an `error` cell in the result file instead of a
          // prediction. Amber, not green, so nobody downloads a half-broken
          // file believing it is clean.
          <span className="rounded-full bg-warning-bg px-2 py-0.5 text-xs font-medium text-warning-fg">
            {j.failed_rows.toLocaleString()}
          </span>
        ) : (
          <span className="text-muted-foreground text-xs">—</span>
        ),
    },
    {
      key: 'input_format',
      header: 'Input',
      className: 'text-muted-foreground',
      render: (j) => j.input_format,
    },
    {
      key: 'created_at',
      header: 'Submitted',
      className: 'text-muted-foreground',
      render: (j) => new Date(j.created_at).toLocaleString(),
    },
  ]

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select an organization and workspace in the top bar to see batch predictions." />
    )
  }

  return (
    <div>
      <PageHeader
        title="Batch predictions"
        description={
          <>
            Scores many records asynchronously against a capability&rsquo;s running deployment.
            Every row of a job is scored by the deployment that was live when it was submitted.
          </>
        }
        actions={<Button onClick={() => setSubmitOpen(true)}>New batch job</Button>}
      />

      <div className="mt-6 flex flex-wrap items-center gap-2">
        <Select
          value={status || 'all'}
          onValueChange={(v) => {
            setStatus(v === 'all' ? '' : (v as BatchStatus))
            setPage(1)
          }}
        >
          <SelectTrigger aria-label="Status" size="sm" className="w-40">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">All statuses</SelectItem>
            {BATCH_STATUSES.map((s) => (
              <SelectItem key={s} value={s}>
                {s}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <div className="mt-3">
        <DataTable
          columns={columns}
          rows={jobsQuery.data?.data}
          rowKey={(j) => j.id}
          onRowClick={(j) => navigate(`/batch-predictions/${j.id}`)}
          isLoading={jobsQuery.isLoading}
          isError={jobsQuery.isError}
          emptyTitle="No batch jobs yet"
          emptyDescription="Submit a batch to score many records against a deployed capability."
        />
        <PaginationBar page={jobsQuery.data?.page} onPageChange={setPage} />
      </div>

      <BatchSubmitDialog
        open={submitOpen}
        onOpenChange={setSubmitOpen}
        workspaceId={workspaceId}
        onSubmitted={(jobId) => {
          void queryClient.invalidateQueries({ queryKey: ['batch-predictions', workspaceId] })
          navigate(`/batch-predictions/${jobId}`)
        }}
      />
    </div>
  )
}

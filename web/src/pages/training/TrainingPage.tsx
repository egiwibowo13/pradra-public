import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../../components/ui/dialog'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import { ALGORITHMS } from '../../features/training/algorithms'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { toast } from '../../stores/toast'
import { ExperimentsSection } from './ExperimentsSection'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'

type TrainingJob = components['schemas']['TrainingJob']

const ACTIVE_STATUSES = new Set(['queued', 'running'])

function duration(job: TrainingJob): string {
  if (!job.started_at) return '—'
  const end = job.finished_at ? new Date(job.finished_at) : new Date()
  const secs = Math.max(0, Math.round((end.getTime() - new Date(job.started_at).getTime()) / 1000))
  if (secs < 60) return `${secs}s`
  return `${Math.floor(secs / 60)}m ${secs % 60}s`
}

export function TrainingPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const workspaceId = useRequiredWorkspace()
  const [page, setPage] = useState(1)
  const [submitOpen, setSubmitOpen] = useState(false)

  // Submit form state (cascading selects: dataset -> feature set -> version).
  const [datasetId, setDatasetId] = useState('')
  const [featureSetId, setFeatureSetId] = useState('')
  const [fsVersionId, setFsVersionId] = useState('')
  const [algorithm, setAlgorithm] = useState(ALGORITHMS[0].name)
  const [paramsText, setParamsText] = useState(JSON.stringify(ALGORITHMS[0].defaults, null, 2))
  const [maxAttempts, setMaxAttempts] = useState(1)

  const jobsQuery = useQuery({
    queryKey: ['training-jobs', workspaceId, page],
    enabled: !!workspaceId,
    // Poll while any job on the page is still queued or running.
    refetchInterval: (query) =>
      query.state.data?.data?.some((j) => ACTIVE_STATUSES.has(j.status)) ? 3000 : false,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/jobs', {
        params: { query: { workspace_id: workspaceId, page, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load training jobs')
      return data
    },
  })

  const datasetsQuery = useQuery({
    queryKey: ['datasets', workspaceId, 'all'],
    enabled: submitOpen && !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/datasets', {
        params: { query: { workspace_id: workspaceId, page: 1, page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load datasets')
      return data.data
    },
  })

  const featureSetsQuery = useQuery({
    queryKey: ['feature-sets', datasetId, 'all'],
    enabled: submitOpen && !!datasetId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/datasets/{id}/feature-sets', {
        params: { path: { id: datasetId }, query: { page: 1, page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load feature sets')
      return data.data
    },
  })

  const fsVersionsQuery = useQuery({
    queryKey: ['feature-set-versions', datasetId, featureSetId, 'all'],
    enabled: submitOpen && !!datasetId && !!featureSetId,
    queryFn: async () => {
      const { data, error } = await api.GET(
        '/api/v1/datasets/{id}/feature-sets/{featureSetID}/versions',
        {
          params: {
            path: { id: datasetId, featureSetID: featureSetId },
            query: { page: 1, page_size: 100 },
          },
        },
      )
      if (error || !data) throw new Error('Failed to load feature set versions')
      return data.data
    },
  })

  const submitMutation = useMutation({
    mutationFn: async () => {
      let hyperparams: Record<string, unknown>
      try {
        hyperparams = paramsText.trim() ? (JSON.parse(paramsText) as Record<string, unknown>) : {}
      } catch {
        throw new Error('Hyperparams must be valid JSON')
      }
      if (!fsVersionId) throw new Error('Pick a feature set version')
      const { data, error } = await api.POST('/api/v1/jobs', {
        body: {
          workspace_id: workspaceId,
          feature_set_version_id: fsVersionId,
          algorithm,
          hyperparams,
          max_attempts: maxAttempts,
        },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to submit job'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Training job queued')
      setSubmitOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['training-jobs', workspaceId] })
    },
    onError: (err) => toast.error('Submit failed', err.message),
  })

  const cancelMutation = useMutation({
    mutationFn: async (id: string) => {
      const { data, error } = await api.POST('/api/v1/jobs/{id}/cancel', {
        params: { path: { id } },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to cancel job'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Job cancelled')
      void queryClient.invalidateQueries({ queryKey: ['training-jobs', workspaceId] })
    },
    onError: (err) => toast.error('Cancel failed', err.message),
  })

  const retryMutation = useMutation({
    mutationFn: async (id: string) => {
      const { data, error } = await api.POST('/api/v1/jobs/{id}/retry', {
        params: { path: { id } },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to retry job'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Job re-queued')
      void queryClient.invalidateQueries({ queryKey: ['training-jobs', workspaceId] })
    },
    onError: (err) => toast.error('Retry failed', err.message),
  })

  function selectAlgorithm(name: string) {
    setAlgorithm(name)
    const info = ALGORITHMS.find((a) => a.name === name)
    setParamsText(JSON.stringify(info?.defaults ?? {}, null, 2))
  }

  const jobColumns: Column<TrainingJob>[] = [
    {
      key: 'algorithm',
      header: 'Algorithm',
      render: (j) => <span className="font-medium">{j.algorithm}</span>,
    },
    { key: 'status', header: 'Status', render: (j) => <StatusBadge status={j.status} /> },
    {
      key: 'attempt',
      header: 'Attempt',
      className: 'text-muted-foreground',
      render: (j) => `${j.attempt}/${j.max_attempts}`,
    },
    {
      key: 'created_at',
      header: 'Submitted',
      className: 'text-muted-foreground',
      render: (j) => new Date(j.created_at).toLocaleString(),
    },
    {
      key: 'duration',
      header: 'Duration',
      className: 'text-muted-foreground',
      render: (j) => duration(j),
    },
    {
      key: 'error',
      header: 'Error',
      className: 'max-w-xs truncate text-destructive',
      render: (j) => j.error || '',
    },
    {
      key: 'actions',
      header: '',
      render: (j) => (
        <div className="flex justify-end gap-2">
          {ACTIVE_STATUSES.has(j.status) ? (
            <button
              type="button"
              disabled={cancelMutation.isPending}
              onClick={() => cancelMutation.mutate(j.id)}
              className="rounded-md border border-input px-2 py-1 text-xs hover:bg-muted disabled:opacity-50"
            >
              Cancel
            </button>
          ) : null}
          {j.status === 'failed' && j.attempt < j.max_attempts ? (
            <button
              type="button"
              disabled={retryMutation.isPending}
              onClick={() => retryMutation.mutate(j.id)}
              className="rounded-md border border-input px-2 py-1 text-xs hover:bg-muted disabled:opacity-50"
            >
              Retry
            </button>
          ) : null}
        </div>
      ),
    },
  ]

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select an organization and workspace in the top bar to see training jobs." />
    )
  }

  const algoInfo = ALGORITHMS.find((a) => a.name === algorithm)

  return (
    <div>
      <PageHeader
        title="Training"
        description="Submit a job against a materialized feature set version; each run records an experiment and produces one candidate model."
        actions={<Button onClick={() => setSubmitOpen(true)}>Submit training job</Button>}
      />

      <section className="mt-6">
        <h2 className="text-title">Jobs</h2>
        <div className="mt-3">
          <DataTable
            columns={jobColumns}
            rows={jobsQuery.data?.data}
            rowKey={(j) => j.id}
            isLoading={jobsQuery.isLoading}
            isError={jobsQuery.isError}
            emptyTitle="No training jobs yet"
            emptyDescription="Submit a job against a materialized feature set version to train a model."
          />
          <PaginationBar page={jobsQuery.data?.page} onPageChange={setPage} />
        </div>
      </section>

      <ExperimentsSection
        workspaceId={workspaceId}
        onOpen={(id) => navigate(`/training/experiments/${id}`)}
      />

      <Dialog open={submitOpen} onOpenChange={setSubmitOpen}>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
            <DialogHeader>
              <DialogTitle>Submit training job</DialogTitle>
            </DialogHeader>
            <form
              className="space-y-4"
              onSubmit={(e) => {
                e.preventDefault()
                submitMutation.mutate()
              }}
              noValidate
            >
              <div>
                <span className="block text-sm font-medium text-foreground">
                  Dataset <span aria-hidden="true">*</span>
                </span>
                <Select
                  value={datasetId}
                  onValueChange={(v) => {
                    setDatasetId(v)
                    setFeatureSetId('')
                    setFsVersionId('')
                  }}
                >
                  <SelectTrigger aria-label="Dataset" className="mt-2 w-full">
                    <SelectValue placeholder="Select a dataset…" />
                  </SelectTrigger>
                  <SelectContent>
                    {(datasetsQuery.data ?? []).map((d) => (
                      <SelectItem key={d.id} value={d.id}>
                        {d.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div>
                <span className="block text-sm font-medium text-foreground">
                  Feature set <span aria-hidden="true">*</span>
                </span>
                <Select
                  value={featureSetId}
                  disabled={!datasetId}
                  onValueChange={(v) => {
                    setFeatureSetId(v)
                    setFsVersionId('')
                  }}
                >
                  <SelectTrigger aria-label="Feature set" className="mt-2 w-full">
                    <SelectValue placeholder="Select a feature set…" />
                  </SelectTrigger>
                  <SelectContent>
                    {(featureSetsQuery.data ?? []).map((f) => (
                      <SelectItem key={f.id} value={f.id}>
                        {f.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div>
                <span className="block text-sm font-medium text-foreground">
                  Feature set version <span aria-hidden="true">*</span>
                </span>
                <Select value={fsVersionId} disabled={!featureSetId} onValueChange={setFsVersionId}>
                  <SelectTrigger aria-label="Feature set version" className="mt-2 w-full">
                    <SelectValue placeholder="Select a materialized version…" />
                  </SelectTrigger>
                  <SelectContent>
                    {(fsVersionsQuery.data ?? []).map((v) => (
                      <SelectItem key={v.id} value={v.id}>
                        v{v.version_number} — {v.row_count.toLocaleString()} rows
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {featureSetId && fsVersionsQuery.data?.length === 0 ? (
                  <p className="mt-1 text-xs text-warning-fg">
                    This feature set has no materialized versions yet.
                  </p>
                ) : null}
              </div>
              <div>
                <span className="block text-sm font-medium text-foreground">
                  Algorithm <span aria-hidden="true">*</span>
                </span>
                <Select value={algorithm} onValueChange={selectAlgorithm}>
                  <SelectTrigger aria-label="Algorithm" className="mt-2 w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {ALGORITHMS.map((a) => (
                      <SelectItem key={a.name} value={a.name}>
                        {a.name} ({a.problems.join(', ')})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div>
                <label htmlFor="job-params" className="block text-sm font-medium text-foreground">
                  Hyperparams (JSON)
                </label>
                <textarea
                  id="job-params"
                  rows={5}
                  value={paramsText}
                  onChange={(e) => setParamsText(e.target.value)}
                  spellCheck={false}
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 font-mono text-xs focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                />
                {algoInfo ? (
                  <p className="mt-1 text-xs text-muted-foreground">{algoInfo.paramHint}</p>
                ) : null}
              </div>
              <div>
                <label htmlFor="job-attempts" className="block text-sm font-medium text-foreground">
                  Max attempts
                </label>
                <input
                  id="job-attempts"
                  type="number"
                  min={1}
                  max={10}
                  value={maxAttempts}
                  onChange={(e) => setMaxAttempts(Math.max(1, Number(e.target.value) || 1))}
                  className="mt-2 w-24 rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                />
              </div>
              <DialogFooter>
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button type="submit" disabled={submitMutation.isPending || !fsVersionId}>
                  {submitMutation.isPending ? 'Submitting…' : 'Submit job'}
                </Button>
              </DialogFooter>
            </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}

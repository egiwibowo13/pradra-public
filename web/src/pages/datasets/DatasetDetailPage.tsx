import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { z } from 'zod'
import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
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
import {
  formatBytes,
  parseStats,
  parseValidation,
  type ValidationIssue,
} from '../../features/datasets/stats'
import { toast } from '../../stores/toast'
import { DatasetStatsSection } from './DatasetStatsSection'
import { LifecycleRail, TimelineSpine, SpineNode, type RailStage } from '../../components/lifecycle'
import { PageHeader } from '../../components/layout/PageHeader'

// Dataset lifecycle stepper (CLAUDE.md §3), read-only and DERIVED from real
// work — mirrors the capability pattern (P-198). There is no stored `versioned`
// status: reaching it is derived from having ≥1 frozen version. Deprecated is a
// terminal off-ramp (soft-delete), shown as a banner, never a progress step.
const DS_STEPS: RailStage[] = [
  { key: 'uploaded', label: 'Uploaded' },
  { key: 'validated', label: 'Validated' },
  { key: 'versioned', label: 'Versioned' },
]

type FeatureSet = components['schemas']['FeatureSet']

const fsCreateSchema = z.object({
  name: z.string().min(1, 'Name is required'),
  description: z.string().optional(),
  dataset_version_id: z.string().min(1, 'Pick a dataset version'),
})
type FsCreateForm = z.infer<typeof fsCreateSchema>

export function DatasetDetailPage() {
  const { datasetId = '' } = useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [versionPage, setVersionPage] = useState(1)
  const [fsPage, setFsPage] = useState(1)
  const [fsCreateOpen, setFsCreateOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)

  const dsQuery = useQuery({
    queryKey: ['dataset', datasetId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/datasets/{id}', {
        params: { path: { id: datasetId } },
      })
      if (error || !data) throw new Error('Failed to load dataset')
      return data.data
    },
  })
  const ds = dsQuery.data

  const versionsQuery = useQuery({
    queryKey: ['dataset-versions', datasetId, versionPage],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/datasets/{id}/versions', {
        params: { path: { id: datasetId }, query: { page: versionPage, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load versions')
      return data
    },
  })

  const featureSetsQuery = useQuery({
    queryKey: ['feature-sets', datasetId, fsPage],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/datasets/{id}/feature-sets', {
        params: { path: { id: datasetId }, query: { page: fsPage, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load feature sets')
      return data
    },
  })

  const validateMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST('/api/v1/datasets/{id}/validate', {
        params: { path: { id: datasetId } },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Validation failed'))
      return data.data
    },
    onSuccess: (updated) => {
      toast.success('Validation finished', `Status: ${updated.status}`)
      void queryClient.invalidateQueries({ queryKey: ['dataset', datasetId] })
      void queryClient.invalidateQueries({ queryKey: ['datasets'] })
    },
    onError: (err) => toast.error('Validation failed', err.message),
  })

  const freezeMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST('/api/v1/datasets/{id}/versions', {
        params: { path: { id: datasetId } },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to freeze version'))
      return data.data
    },
    onSuccess: (v) => {
      toast.success('Version frozen', `v${v.version_number}`)
      void queryClient.invalidateQueries({ queryKey: ['dataset-versions', datasetId] })
    },
    onError: (err) => toast.error('Freeze failed', err.message),
  })

  const deleteMutation = useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/api/v1/datasets/{id}', {
        params: { path: { id: datasetId } },
      })
      if (error || !response.ok) throw new Error(errorMessage(error, 'Failed to delete dataset'))
    },
    onSuccess: () => {
      toast.success('Dataset deleted')
      void queryClient.invalidateQueries({ queryKey: ['datasets'] })
      navigate('/datasets')
    },
    onError: (err) => toast.error('Delete failed', err.message),
  })

  const fsForm = useForm<FsCreateForm>({ resolver: zodResolver(fsCreateSchema), mode: 'onBlur' })

  const fsCreateMutation = useMutation({
    mutationFn: async (values: FsCreateForm) => {
      const { data, error } = await api.POST('/api/v1/datasets/{id}/feature-sets', {
        params: { path: { id: datasetId } },
        body: values,
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to create feature set'))
      return data.data
    },
    onSuccess: (fs) => {
      toast.success('Feature set created', fs.name)
      setFsCreateOpen(false)
      fsForm.reset()
      void queryClient.invalidateQueries({ queryKey: ['feature-sets', datasetId] })
    },
    onError: (err) => toast.error('Create failed', err.message),
  })

  const fsColumns: Column<FeatureSet>[] = [
    { key: 'name', header: 'Name', render: (f) => <span className="font-medium">{f.name}</span> },
    {
      key: 'target',
      header: 'Target',
      render: (f) =>
        f.target_column ? (
          <code className="text-xs">{f.target_column}</code>
        ) : (
          <span className="text-muted-foreground">—</span>
        ),
    },
    {
      key: 'problem_type',
      header: 'Problem',
      className: 'text-muted-foreground',
      render: (f) => f.problem_type || '—',
    },
    {
      key: 'features',
      header: 'Features',
      className: 'text-muted-foreground',
      render: (f) => f.features.length,
    },
    { key: 'status', header: 'Status', render: (f) => <StatusBadge status={f.status} /> },
    {
      key: 'version',
      header: 'Version',
      className: 'text-muted-foreground',
      render: (f) => `v${f.version}`,
    },
  ]

  if (dsQuery.isLoading) return <p className="text-sm text-muted-foreground">Loading dataset…</p>
  if (dsQuery.isError || !ds) {
    return (
      <div
        role="alert"
        className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
      >
        Failed to load dataset.
      </div>
    )
  }

  const stats = parseStats(ds.statistics)
  const validation = parseValidation(ds.validation)
  const versions = versionsQuery.data?.data ?? []
  const canValidate = ds.status === 'uploaded' || ds.status === 'failed'
  const canFreeze = ds.status === 'validated'
  // Derived lifecycle step (P-198): Versioned is reached from having ≥1 frozen
  // version (there is no stored `versioned` status), Validated from the status,
  // else Uploaded. Deprecated is a terminal off-ramp handled as a banner.
  const isDeprecated = ds.status === 'deprecated'
  const dsStep = versions.length > 0 ? 'versioned' : ds.status === 'validated' ? 'validated' : 'uploaded'

  const overview: Array<[string, string]> = [
    ['Rows', ds.row_count.toLocaleString()],
    ['Columns', String(stats?.column_count ?? ds.schema_snapshot.length)],
    ['Size', formatBytes(ds.size_bytes)],
    [
      'Duplicate rows',
      stats
        ? `${stats.duplicate_row_count.toLocaleString()} (${(stats.duplicate_ratio * 100).toFixed(1)}%)`
        : '—',
    ],
  ]

  const issueColumns: Column<ValidationIssue>[] = [
    { key: 'check', header: 'Check', render: (i) => <code className="text-xs">{i.check}</code> },
    {
      key: 'column',
      header: 'Column',
      className: 'text-muted-foreground',
      render: (i) => i.column || '—',
    },
    { key: 'row', header: 'Row', className: 'text-muted-foreground', render: (i) => i.row ?? '—' },
    { key: 'message', header: 'Message', render: (i) => i.message },
  ]

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav aria-label="Breadcrumb" className="text-sm text-muted-foreground">
            <Link to="/datasets" className="hover:underline">
              Datasets
            </Link>{' '}
            / {ds.name}
          </nav>
        }
        title={ds.name}
        badge={
          <>
            {/* Badge shows the derived milestone so it agrees with the stepper:
                a dataset with frozen versions reads "versioned", not "validated". */}
            <StatusBadge status={isDeprecated ? 'deprecated' : dsStep === 'versioned' ? 'versioned' : ds.status} />
            <code className="text-xs text-muted-foreground">{ds.format}</code>
          </>
        }
        description={ds.description || undefined}
        actions={
          <Button
            variant="outline"
            onClick={() => setDeleteOpen(true)}
            className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
          >
            Delete
          </Button>
        }
      />

      {isDeprecated ? (
        <div
          role="status"
          className="my-5 rounded-lg border border-border bg-muted/50 px-4 py-3 text-sm text-muted-foreground"
        >
          This dataset is <span className="font-medium text-foreground">deprecated</span> — discouraged
          for new work. Its frozen versions remain usable for reproducibility.
        </div>
      ) : (
        <>
          {/* Read-only stepper — the stage is earned by real work (validate,
              freeze), never a button that fakes it. */}
          <LifecycleRail
            stages={DS_STEPS}
            current={dsStep}
            interactive={false}
            ariaLabel="Dataset lifecycle"
          />
          <div className="mb-6 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-card px-4 py-3">
            <p className="text-sm text-muted-foreground">
              <span className="font-medium text-foreground">Next: </span>
              {ds.status === 'failed' ? (
                <>Validation failed — fix the source file, then run validation again.</>
              ) : dsStep === 'uploaded' ? (
                <>Run validation to profile the data and check its quality.</>
              ) : dsStep === 'validated' ? (
                <>Freeze a version in Versions below to snapshot it for feature sets and training.</>
              ) : (
                <>
                  Ready — create feature sets below, then train a model in{' '}
                  <Link to="/training" className="text-primary hover:underline">
                    Training
                  </Link>
                  .
                </>
              )}
            </p>
            {canValidate ? (
              <Button disabled={validateMutation.isPending} onClick={() => validateMutation.mutate()}>
                {validateMutation.isPending ? 'Validating…' : 'Run validation'}
              </Button>
            ) : null}
          </div>
        </>
      )}

      <dl className="mt-6 grid grid-cols-2 gap-3 sm:grid-cols-4">
        {overview.map(([label, value]) => (
          <div key={label} className="rounded-lg border border-border bg-card p-4">
            <dt className="text-xs text-muted-foreground">{label}</dt>
            <dd className="mt-1 text-heading-3 tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>

      <section className="mt-8">
        <h2 className="text-title">Statistics</h2>
        <div className="mt-3">
          {stats ? (
            <DatasetStatsSection stats={stats} />
          ) : (
            <div className="rounded-md border border-border bg-card p-4 text-sm text-muted-foreground">
              No statistics yet. Run validation to profile the dataset.
            </div>
          )}
        </div>
      </section>

      <section className="mt-8">
        <h2 className="text-title">Validation</h2>
        <div className="mt-3">
          {!validation ? (
            <div className="rounded-md border border-border bg-card p-4 text-sm text-muted-foreground">
              No validation report yet. Run validation to check dataset quality.
            </div>
          ) : validation.passed ? (
            <div className="rounded-md border border-success/40 bg-success-bg p-4 text-sm text-success-fg">
              All quality checks passed.
            </div>
          ) : (
            <div className="space-y-3">
              <div
                role="alert"
                className="rounded-md border border-destructive/30 bg-destructive/10 p-4 text-sm text-destructive"
              >
                Validation found {validation.issues?.length ?? 0} issue(s).
              </div>
              <DataTable
                columns={issueColumns}
                rows={validation.issues ?? []}
                rowKey={(i) => `${i.check}-${i.column ?? ''}-${i.row ?? 0}-${i.message}`}
                emptyTitle="No issues"
              />
            </div>
          )}
        </div>
      </section>

      <section className="mt-8">
        <div className="flex items-center justify-between">
          <h2 className="text-title">Versions</h2>
          <Button
            size="sm"
            disabled={!canFreeze || freezeMutation.isPending}
            title={canFreeze ? undefined : 'Dataset must be validated before freezing a version'}
            onClick={() => freezeMutation.mutate()}
          >
            {freezeMutation.isPending ? 'Freezing…' : 'Freeze version'}
          </Button>
        </div>
        <div className="mt-4">
          {versionsQuery.isLoading ? (
            <p className="text-sm text-muted-foreground">Loading versions…</p>
          ) : versions.length === 0 ? (
            <div className="rounded-lg border border-border bg-card p-4 text-sm text-muted-foreground">
              No versions yet. Freeze a version to create an immutable snapshot for feature sets and
              training.
            </div>
          ) : (
            <TimelineSpine>
              {versions.map((v, i) => (
                <SpineNode
                  key={v.id}
                  state={i === 0 ? 'active' : 'done'}
                  title={
                    <>
                      <span className="font-semibold">v{v.version_number}</span>
                      {i === 0 ? (
                        <span className="text-muted-foreground font-normal">current</span>
                      ) : null}
                      <span className="text-muted-foreground font-normal tabular-nums">
                        {v.row_count.toLocaleString()} rows · {v.schema_snapshot.length} cols ·{' '}
                        {formatBytes(v.size_bytes)}
                      </span>
                    </>
                  }
                  time={new Date(v.created_at).toLocaleString()}
                />
              ))}
            </TimelineSpine>
          )}
          <PaginationBar page={versionsQuery.data?.page} onPageChange={setVersionPage} />
        </div>
      </section>

      <section className="mt-8">
        <div className="flex items-center justify-between">
          <h2 className="text-title">Feature sets</h2>
          <Button
            size="sm"
            disabled={versions.length === 0}
            title={versions.length === 0 ? 'Freeze a dataset version first' : undefined}
            onClick={() => setFsCreateOpen(true)}
          >
            Create feature set
          </Button>
        </div>
        <div className="mt-3">
          <DataTable
            columns={fsColumns}
            rows={featureSetsQuery.data?.data}
            rowKey={(f) => f.id}
            onRowClick={(f) => navigate(`/datasets/${datasetId}/feature-sets/${f.id}`)}
            isLoading={featureSetsQuery.isLoading}
            isError={featureSetsQuery.isError}
            emptyTitle="No feature sets yet"
            emptyDescription="A feature set maps dataset columns to model-ready features with encoding and scaling."
          />
          <PaginationBar page={featureSetsQuery.data?.page} onPageChange={setFsPage} />
        </div>
      </section>

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={`Delete dataset “${ds.name}”?`}
        description="The dataset will be soft-deleted (status → deprecated). Frozen versions remain."
        confirmLabel="Delete"
        danger
        pending={deleteMutation.isPending}
        onConfirm={() => deleteMutation.mutate()}
      />

      <Dialog open={fsCreateOpen} onOpenChange={setFsCreateOpen}>
        <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Create feature set</DialogTitle>
            </DialogHeader>
            <form
              className="space-y-4"
              onSubmit={fsForm.handleSubmit((values) => fsCreateMutation.mutate(values))}
              noValidate
            >
              <div>
                <label htmlFor="fs-name" className="block text-sm font-medium text-foreground">
                  Name <span aria-hidden="true">*</span>
                </label>
                <input
                  id="fs-name"
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...fsForm.register('name')}
                />
                {fsForm.formState.errors.name ? (
                  <p role="alert" className="mt-1 text-xs text-destructive">
                    {fsForm.formState.errors.name.message}
                  </p>
                ) : null}
              </div>
              <div>
                <label htmlFor="fs-desc" className="block text-sm font-medium text-foreground">
                  Description
                </label>
                <textarea
                  id="fs-desc"
                  rows={2}
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...fsForm.register('description')}
                />
              </div>
              <div>
                <span className="block text-sm font-medium text-foreground">
                  Dataset version <span aria-hidden="true">*</span>
                </span>
                <Controller
                  control={fsForm.control}
                  name="dataset_version_id"
                  defaultValue=""
                  render={({ field }) => (
                    <Select value={field.value} onValueChange={field.onChange}>
                      <SelectTrigger aria-label="Dataset version" className="mt-2 w-full">
                        <SelectValue placeholder="Select a version…" />
                      </SelectTrigger>
                      <SelectContent>
                        {versions.map((v) => (
                          <SelectItem key={v.id} value={v.id}>
                            v{v.version_number} — {v.row_count.toLocaleString()} rows
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  )}
                />
                {fsForm.formState.errors.dataset_version_id ? (
                  <p role="alert" className="mt-1 text-xs text-destructive">
                    {fsForm.formState.errors.dataset_version_id.message}
                  </p>
                ) : null}
              </div>
              <DialogFooter>
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button type="submit" disabled={fsCreateMutation.isPending}>
                  {fsCreateMutation.isPending ? 'Creating…' : 'Create'}
                </Button>
              </DialogFooter>
            </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}

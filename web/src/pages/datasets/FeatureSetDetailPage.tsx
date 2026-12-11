import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, errorDetails, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import { formatBytes } from '../../features/datasets/stats'
import { useAuthStore } from '../../stores/auth'
import { toast } from '../../stores/toast'
import { PageHeader } from '../../components/layout/PageHeader'
import { Button } from '../../components/ui/button'

type Feature = components['schemas']['Feature']
type FeatureSetVersion = components['schemas']['FeatureSetVersion']
type FeatureSetPreview = components['schemas']['FeatureSetPreview']
type FeatureEncoding = components['schemas']['FeatureEncoding']
type FeatureScaling = components['schemas']['FeatureScaling']
type ProblemType = components['schemas']['ProblemType']

const ROLES = ['numerical', 'categorical', 'datetime', 'boolean', 'text'] as const
const ENCODINGS: FeatureEncoding[] = ['none', 'one_hot', 'label', 'frequency']
const SCALINGS: FeatureScaling[] = ['none', 'standard', 'min_max', 'robust']

// Default feature role from the profiled column type.
function roleForType(colType: string): string {
  switch (colType) {
    case 'number':
      return 'numerical'
    case 'boolean':
      return 'boolean'
    case 'datetime':
      return 'datetime'
    default:
      return 'categorical'
  }
}

// One editable row per source column.
interface FeatureRow {
  column: string
  colType: string
  included: boolean
  role: string
  encoding: FeatureEncoding
  scaling: FeatureScaling
}

// A derived feature has no source column: it is an expression over other
// columns, computed identically at materialize and serve time (P-088).
interface DerivedRow {
  key: number
  name: string
  transform: string
}

let derivedKeySeq = 0

export function FeatureSetDetailPage() {
  const { datasetId = '', featureSetId = '' } = useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [rows, setRows] = useState<FeatureRow[] | null>(null)
  const [derived, setDerived] = useState<DerivedRow[]>([])
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [targetColumn, setTargetColumn] = useState('')
  const [problemType, setProblemType] = useState<ProblemType>('')
  const [versionPage, setVersionPage] = useState(1)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [preview, setPreview] = useState<FeatureSetPreview | null>(null)

  const fsQuery = useQuery({
    queryKey: ['feature-set', datasetId, featureSetId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/datasets/{id}/feature-sets/{featureSetID}', {
        params: { path: { id: datasetId, featureSetID: featureSetId } },
      })
      if (error || !data) throw new Error('Failed to load feature set')
      return data.data
    },
  })
  const fs = fsQuery.data

  const versionQuery = useQuery({
    queryKey: ['dataset-version', datasetId, fs?.dataset_version_id],
    enabled: !!fs?.dataset_version_id,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/datasets/{id}/versions/{versionID}', {
        params: { path: { id: datasetId, versionID: fs!.dataset_version_id } },
      })
      if (error || !data) throw new Error('Failed to load dataset version')
      return data.data
    },
  })
  const datasetVersion = versionQuery.data

  const fsVersionsQuery = useQuery({
    queryKey: ['feature-set-versions', datasetId, featureSetId, versionPage],
    queryFn: async () => {
      const { data, error } = await api.GET(
        '/api/v1/datasets/{id}/feature-sets/{featureSetID}/versions',
        {
          params: {
            path: { id: datasetId, featureSetID: featureSetId },
            query: { page: versionPage, page_size: 20 },
          },
        },
      )
      if (error || !data) throw new Error('Failed to load feature set versions')
      return data
    },
  })

  // Seed the editor once both the feature set and the source schema are loaded.
  useEffect(() => {
    if (!fs || !datasetVersion || rows !== null) return
    const mapped = fs.features.filter((f) => !f.transform)
    const byColumn = new Map(mapped.map((f) => [f.column, f]))
    setRows(
      datasetVersion.schema_snapshot.map((col) => {
        const existing = byColumn.get(col.name)
        return {
          column: col.name,
          colType: col.type,
          included: !!existing,
          role: existing?.role ?? roleForType(col.type),
          encoding: existing?.encoding ?? 'none',
          scaling: existing?.scaling ?? 'none',
        }
      }),
    )
    setDerived(
      fs.features
        .filter((f) => !!f.transform)
        .map((f) => ({ key: derivedKeySeq++, name: f.name ?? '', transform: f.transform ?? '' })),
    )
    setName(fs.name)
    setDescription(fs.description ?? '')
    setTargetColumn(fs.target_column)
    setProblemType(fs.problem_type)
  }, [fs, datasetVersion, rows])

  function patchRow(column: string, patch: Partial<FeatureRow>) {
    setRows((prev) => prev?.map((r) => (r.column === column ? { ...r, ...patch } : r)) ?? prev)
  }

  function patchDerived(key: number, patch: Partial<DerivedRow>) {
    setDerived((prev) => prev.map((d) => (d.key === key ? { ...d, ...patch } : d)))
  }

  function buildFeatures(): Feature[] {
    const mapped: Feature[] = (rows ?? [])
      .filter((r) => r.included && r.column !== targetColumn)
      .map((r) => ({ column: r.column, role: r.role, encoding: r.encoding, scaling: r.scaling }))
    // Derived features are always numerical: the expression grammar only
    // produces numbers. The server rejects anything else.
    const expressions: Feature[] = derived
      .filter((d) => d.name.trim() !== '' || d.transform.trim() !== '')
      .map((d) => ({
        name: d.name.trim(),
        transform: d.transform.trim(),
        role: 'numerical',
        encoding: 'none' as FeatureEncoding,
        scaling: 'none' as FeatureScaling,
      }))
    return [...mapped, ...expressions]
  }

  const updateMutation = useMutation({
    mutationFn: async (body: components['schemas']['FeatureSetUpdate']) => {
      const { data, error } = await api.PATCH('/api/v1/datasets/{id}/feature-sets/{featureSetID}', {
        params: { path: { id: datasetId, featureSetID: featureSetId } },
        body,
      })
      if (error || !data) {
        // A rejected transform expression comes back as details[]; surfacing
        // only the envelope message would hide which expression failed.
        const issues = errorDetails(error)
        const message = errorMessage(error, 'Failed to update feature set')
        throw new Error(issues.length > 0 ? `${message}: ${issues.join('; ')}` : message)
      }
      return data.data
    },
    onSuccess: (updated) => {
      toast.success('Feature set saved', `v${updated.version}`)
      setPreview(null)
      void queryClient.invalidateQueries({ queryKey: ['feature-set', datasetId, featureSetId] })
      void queryClient.invalidateQueries({ queryKey: ['feature-sets', datasetId] })
    },
    onError: (err) => toast.error('Save failed', err.message),
  })

  function saveDefinition() {
    updateMutation.mutate({
      name,
      description,
      features: buildFeatures(),
      target_column: targetColumn,
      problem_type: problemType,
    })
  }

  const previewMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST(
        '/api/v1/datasets/{id}/feature-sets/{featureSetID}/preview',
        { params: { path: { id: datasetId, featureSetID: featureSetId } } },
      )
      if (error || !data) throw new Error(errorMessage(error, 'Preview failed'))
      return data.data
    },
    onSuccess: (p) => setPreview(p),
    onError: (err) => toast.error('Preview failed', err.message),
  })

  const freezeMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST(
        '/api/v1/datasets/{id}/feature-sets/{featureSetID}/versions',
        { params: { path: { id: datasetId, featureSetID: featureSetId } } },
      )
      if (error || !data) throw new Error(errorMessage(error, 'Failed to materialize version'))
      return data.data
    },
    onSuccess: (v) => {
      toast.success('Version materialized', `v${v.version_number}`)
      void queryClient.invalidateQueries({
        queryKey: ['feature-set-versions', datasetId, featureSetId],
      })
    },
    onError: (err) => toast.error('Freeze failed', err.message),
  })

  const deleteMutation = useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE(
        '/api/v1/datasets/{id}/feature-sets/{featureSetID}',
        { params: { path: { id: datasetId, featureSetID: featureSetId } } },
      )
      if (error || !response.ok) {
        throw new Error(errorMessage(error, 'Failed to delete feature set'))
      }
    },
    onSuccess: () => {
      toast.success('Feature set deleted')
      void queryClient.invalidateQueries({ queryKey: ['feature-sets', datasetId] })
      navigate(`/datasets/${datasetId}`)
    },
    onError: (err) => toast.error('Delete failed', err.message),
  })

  async function downloadVersion(v: FeatureSetVersion) {
    const token = useAuthStore.getState().accessToken
    const res = await fetch(
      `/api/v1/datasets/${datasetId}/feature-sets/${featureSetId}/versions/${v.id}/download`,
      { headers: token ? { Authorization: `Bearer ${token}` } : undefined },
    )
    if (!res.ok) {
      toast.error('Download failed')
      return
    }
    const blob = await res.blob()
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${fs?.name ?? 'feature-set'}-v${v.version_number}.csv`
    a.click()
    URL.revokeObjectURL(url)
  }

  const fsVersionColumns: Column<FeatureSetVersion>[] = [
    {
      key: 'version',
      header: 'Version',
      render: (v) => <span className="font-medium">v{v.version_number}</span>,
    },
    {
      key: 'rows',
      header: 'Rows',
      className: 'text-muted-foreground',
      render: (v) => v.row_count.toLocaleString(),
    },
    {
      key: 'size',
      header: 'Size',
      className: 'text-muted-foreground',
      render: (v) => formatBytes(v.size_bytes),
    },
    {
      key: 'created_at',
      header: 'Materialized',
      className: 'text-muted-foreground',
      render: (v) => new Date(v.created_at).toLocaleString(),
    },
    {
      key: 'download',
      header: '',
      render: (v) => (
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation()
            void downloadVersion(v)
          }}
          className="text-sm text-muted-foreground underline hover:text-foreground"
        >
          Download CSV
        </button>
      ),
    },
  ]

  if (fsQuery.isLoading) return <p className="text-sm text-muted-foreground">Loading feature set…</p>
  if (fsQuery.isError || !fs) {
    return (
      <div
        role="alert"
        className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
      >
        Failed to load feature set.
      </div>
    )
  }

  const includedCount = (rows ?? []).filter((r) => r.included && r.column !== targetColumn).length

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav aria-label="Breadcrumb" className="text-sm text-muted-foreground">
            <Link to="/datasets" className="hover:underline">
              Datasets
            </Link>{' '}
            /{' '}
            <Link to={`/datasets/${datasetId}`} className="hover:underline">
              Dataset
            </Link>{' '}
            / {fs.name}
          </nav>
        }
        title={fs.name}
        badge={
          <>
            <StatusBadge status={fs.status} />
            {datasetVersion ? (
              <span className="text-xs text-muted-foreground">
                source: dataset v{datasetVersion.version_number}
              </span>
            ) : null}
          </>
        }
        actions={
          <>
            {fs.status === 'draft' ? (
              <Button
                variant="outline"
                disabled={updateMutation.isPending}
                onClick={() => updateMutation.mutate({ status: 'active' })}
              >
                Activate
              </Button>
            ) : null}
            {fs.status === 'active' ? (
              <Button
                variant="outline"
                disabled={updateMutation.isPending}
                onClick={() => updateMutation.mutate({ status: 'deprecated' })}
              >
                Deprecate
              </Button>
            ) : null}
            <Button
              variant="outline"
              onClick={() => setDeleteOpen(true)}
              className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
            >
              Delete
            </Button>
          </>
        }
      />

      <section className="mt-6">
        <h2 className="text-title">Definition</h2>
        <div className="mt-3 space-y-4 rounded-lg border border-border bg-card p-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <div>
              <label htmlFor="fs-name" className="block text-sm font-medium text-foreground">
                Name <span aria-hidden="true">*</span>
              </label>
              <input
                id="fs-name"
                value={name}
                onChange={(e) => setName(e.target.value)}
                className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
              />
            </div>
            <div>
              <label htmlFor="fs-desc" className="block text-sm font-medium text-foreground">
                Description
              </label>
              <input
                id="fs-desc"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
              />
            </div>
            <div>
              <span className="block text-sm font-medium text-foreground">Target column</span>
              <Select
                value={targetColumn || 'none'}
                onValueChange={(v) => setTargetColumn(v === 'none' ? '' : v)}
              >
                <SelectTrigger aria-label="Target column" className="mt-2 w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">None</SelectItem>
                  {(datasetVersion?.schema_snapshot ?? []).map((c) => (
                    <SelectItem key={c.name} value={c.name}>
                      {c.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <p className="mt-1 text-xs text-muted-foreground">
                The target is excluded from input features automatically (leakage check).
              </p>
            </div>
            <div>
              <span className="block text-sm font-medium text-foreground">Problem type</span>
              <Select
                value={problemType || 'none'}
                onValueChange={(v) => setProblemType(v === 'none' ? '' : (v as ProblemType))}
              >
                <SelectTrigger aria-label="Problem type" className="mt-2 w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">Unspecified</SelectItem>
                  <SelectItem value="classification">classification</SelectItem>
                  <SelectItem value="regression">regression</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <div>
            <p className="text-sm font-medium text-foreground">
              Features{' '}
              <span className="font-normal text-muted-foreground">({includedCount} selected)</span>
            </p>
            {rows === null ? (
              <p className="mt-2 text-sm text-muted-foreground">Loading source schema…</p>
            ) : (
              <div className="mt-2 overflow-x-auto rounded-md border border-border">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b border-border text-left text-xs text-muted-foreground uppercase">
                      <th className="px-3 py-2 font-medium">Include</th>
                      <th className="px-3 py-2 font-medium">Column</th>
                      <th className="px-3 py-2 font-medium">Role</th>
                      <th className="px-3 py-2 font-medium">Encoding</th>
                      <th className="px-3 py-2 font-medium">Scaling</th>
                    </tr>
                  </thead>
                  <tbody>
                    {rows.map((r) => {
                      const isTarget = r.column === targetColumn
                      return (
                        <tr
                          key={r.column}
                          className={`border-b border-border last:border-0 ${
                            isTarget ? 'bg-muted text-muted-foreground' : ''
                          }`}
                        >
                          <td className="px-3 py-2">
                            <input
                              type="checkbox"
                              aria-label={`Include ${r.column}`}
                              checked={r.included && !isTarget}
                              disabled={isTarget}
                              onChange={(e) => patchRow(r.column, { included: e.target.checked })}
                            />
                          </td>
                          <td className="px-3 py-2">
                            <span className="font-medium">{r.column}</span>{' '}
                            <code className="text-xs text-muted-foreground">{r.colType}</code>
                            {isTarget ? (
                              <span className="ml-2 rounded-full bg-border px-2 py-0.5 text-xs text-muted-foreground">
                                target
                              </span>
                            ) : null}
                          </td>
                          <td className="px-3 py-2">
                            <Select
                              value={r.role}
                              disabled={isTarget}
                              onValueChange={(v) => patchRow(r.column, { role: v })}
                            >
                              <SelectTrigger aria-label={`Role for ${r.column}`} size="sm" className="w-32">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                {ROLES.map((role) => (
                                  <SelectItem key={role} value={role}>
                                    {role}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          </td>
                          <td className="px-3 py-2">
                            <Select
                              value={r.encoding}
                              disabled={isTarget}
                              onValueChange={(v) =>
                                patchRow(r.column, { encoding: v as FeatureEncoding })
                              }
                            >
                              <SelectTrigger aria-label={`Encoding for ${r.column}`} size="sm" className="w-32">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                {ENCODINGS.map((enc) => (
                                  <SelectItem key={enc} value={enc}>
                                    {enc}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          </td>
                          <td className="px-3 py-2">
                            <Select
                              value={r.scaling}
                              disabled={isTarget}
                              onValueChange={(v) =>
                                patchRow(r.column, { scaling: v as FeatureScaling })
                              }
                            >
                              <SelectTrigger aria-label={`Scaling for ${r.column}`} size="sm" className="w-32">
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                {SCALINGS.map((sc) => (
                                  <SelectItem key={sc} value={sc}>
                                    {sc}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          </td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </div>

          <div>
            <p className="text-sm font-medium text-foreground">
              Derived features{' '}
              <span className="font-normal text-muted-foreground">({derived.length})</span>
            </p>
            <p className="mt-1 text-xs text-muted-foreground">
              Computed from an expression over source columns, identically at training and serving
              time. Allowed: <code>+ - * /</code>, parentheses, numbers, column names, and{' '}
              <code>days_since</code> / <code>months_since</code> / <code>years_since</code>.{' '}
              <code>reference_time</code> is the dataset version's creation time when materializing,
              and the request time when serving.
            </p>
            {derived.length > 0 ? (
              <div className="mt-2 overflow-x-auto rounded-md border border-border">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b border-border text-left text-xs text-muted-foreground uppercase">
                      <th className="px-3 py-2 font-medium">Feature name</th>
                      <th className="px-3 py-2 font-medium">Expression</th>
                      <th className="px-3 py-2 font-medium"></th>
                    </tr>
                  </thead>
                  <tbody>
                    {derived.map((d) => (
                      <tr key={d.key} className="border-b border-border last:border-0">
                        <td className="px-3 py-2">
                          <input
                            aria-label={`Derived feature ${d.key + 1} name`}
                            value={d.name}
                            placeholder="customer_age_days"
                            onChange={(e) => patchDerived(d.key, { name: e.target.value })}
                            className="w-full rounded-md border border-input px-2 py-1 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                          />
                        </td>
                        <td className="px-3 py-2">
                          <input
                            aria-label={`Derived feature ${d.key + 1} expression`}
                            value={d.transform}
                            placeholder="days_since(reference_time, signup_date)"
                            onChange={(e) => patchDerived(d.key, { transform: e.target.value })}
                            className="w-full rounded-md border border-input px-2 py-1 font-mono text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                          />
                        </td>
                        <td className="px-3 py-2">
                          <button
                            type="button"
                            onClick={() => setDerived((prev) => prev.filter((x) => x.key !== d.key))}
                            className="text-sm text-muted-foreground underline hover:text-destructive"
                          >
                            Remove
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : null}
            <button
              type="button"
              onClick={() =>
                setDerived((prev) => [...prev, { key: derivedKeySeq++, name: '', transform: '' }])
              }
              className="mt-2 rounded-md border border-input px-3 py-1.5 text-sm hover:bg-muted"
            >
              Add derived feature
            </button>
          </div>

          <div className="flex gap-2">
            <button
              type="button"
              disabled={updateMutation.isPending || rows === null}
              onClick={saveDefinition}
              className="rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50"
            >
              {updateMutation.isPending ? 'Saving…' : 'Save definition'}
            </button>
            <button
              type="button"
              disabled={previewMutation.isPending}
              onClick={() => previewMutation.mutate()}
              className="rounded-md border border-input px-3 py-2 text-sm hover:bg-muted disabled:opacity-50"
            >
              {previewMutation.isPending ? 'Previewing…' : 'Preview transform'}
            </button>
          </div>
          <p className="text-xs text-muted-foreground">
            Preview runs the saved definition — save your changes first.
          </p>
        </div>
      </section>

      {preview ? (
        <section className="mt-8">
          <h2 className="text-title">Transform preview</h2>
          <p className="mt-1 text-sm text-muted-foreground">
            Up to 10 sample rows transformed with the saved definition.
          </p>
          <div className="mt-3 overflow-x-auto rounded-lg border border-border bg-card">
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b border-border text-left text-xs text-muted-foreground uppercase">
                  {preview.columns.map((c) => (
                    <th key={c} className="px-3 py-2 font-medium whitespace-nowrap">
                      {c}
                    </th>
                  ))}
                  {targetColumn ? (
                    <th className="px-3 py-2 font-medium whitespace-nowrap">
                      {targetColumn} (target)
                    </th>
                  ) : null}
                </tr>
              </thead>
              <tbody>
                {preview.rows.map((row, i) => (
                  <tr key={i} className="border-b border-border last:border-0">
                    {preview.columns.map((c) => (
                      <td key={c} className="px-3 py-2 whitespace-nowrap tabular-nums">
                        {String(row.features?.[c] ?? '')}
                      </td>
                    ))}
                    {targetColumn ? (
                      <td className="px-3 py-2 whitespace-nowrap tabular-nums">
                        {row.target === undefined ? '' : String(row.target)}
                      </td>
                    ) : null}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      ) : null}

      <section className="mt-8">
        <div className="flex items-center justify-between">
          <h2 className="text-title">Materialized versions</h2>
          <Button
            size="sm"
            disabled={freezeMutation.isPending}
            onClick={() => freezeMutation.mutate()}
          >
            {freezeMutation.isPending ? 'Materializing…' : 'Materialize version'}
          </Button>
        </div>
        <div className="mt-3">
          <DataTable
            columns={fsVersionColumns}
            rows={fsVersionsQuery.data?.data}
            rowKey={(v) => v.id}
            isLoading={fsVersionsQuery.isLoading}
            isError={fsVersionsQuery.isError}
            emptyTitle="No materialized versions yet"
            emptyDescription="Materialize a version to produce the model-ready CSV used by training jobs."
          />
          <PaginationBar page={fsVersionsQuery.data?.page} onPageChange={setVersionPage} />
        </div>
      </section>

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={`Delete feature set “${fs.name}”?`}
        description="The feature set will be soft-deleted. Materialized versions remain."
        confirmLabel="Delete"
        danger
        pending={deleteMutation.isPending}
        onConfirm={() => deleteMutation.mutate()}
      />
    </div>
  )
}

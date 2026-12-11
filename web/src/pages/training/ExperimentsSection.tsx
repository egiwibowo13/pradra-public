import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '../../api/client'
import type { components } from '../../api/schema'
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
import { ALGORITHMS } from '../../features/training/algorithms'

type Experiment = components['schemas']['Experiment']
type ExperimentStatus = components['schemas']['ExperimentStatus']

const STATUSES: ExperimentStatus[] = ['running', 'succeeded', 'failed', 'cancelled']

// Pull the headline metric out of the free-form metrics blob for the list view.
function headlineMetric(metrics: Record<string, unknown>): string {
  for (const key of ['accuracy', 'f1', 'rmse', 'mae', 'r2']) {
    const v = metrics[key]
    if (typeof v === 'number') return `${key}: ${v.toFixed(4)}`
  }
  return '—'
}

export function ExperimentsSection({
  workspaceId,
  onOpen,
}: {
  workspaceId: string
  onOpen: (id: string) => void
}) {
  const navigate = useNavigate()
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState<ExperimentStatus | ''>('')
  const [algorithm, setAlgorithm] = useState('')
  const [selected, setSelected] = useState<string[]>([])

  const query = useQuery({
    queryKey: ['experiments', workspaceId, page, status, algorithm],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/experiments', {
        params: {
          query: {
            workspace_id: workspaceId,
            page,
            page_size: 20,
            ...(status ? { status } : {}),
            ...(algorithm ? { algorithm } : {}),
          },
        },
      })
      if (error || !data) throw new Error('Failed to load experiments')
      return data
    },
  })

  function toggle(id: string, checked: boolean) {
    setSelected((prev) => {
      const next = prev.filter((x) => x !== id)
      // Keep at most two: the previous pick plus the new one.
      if (checked) return [...next.slice(-1), id]
      return next
    })
  }

  const columns: Column<Experiment>[] = [
    {
      key: 'select',
      header: 'Compare',
      render: (e) => (
        <input
          type="checkbox"
          aria-label={`Select run ${e.id.slice(0, 8)}`}
          checked={selected.includes(e.id)}
          onClick={(ev) => ev.stopPropagation()}
          onChange={(ev) => toggle(e.id, ev.target.checked)}
        />
      ),
    },
    {
      key: 'algorithm',
      header: 'Algorithm',
      render: (e) => <span className="font-medium">{e.algorithm}</span>,
    },
    { key: 'status', header: 'Status', render: (e) => <StatusBadge status={e.status} /> },
    {
      key: 'metric',
      header: 'Headline metric',
      className: 'text-muted-foreground tabular-nums',
      render: (e) => headlineMetric(e.metrics),
    },
    {
      key: 'created_at',
      header: 'Started',
      className: 'text-muted-foreground',
      render: (e) => new Date(e.created_at).toLocaleString(),
    },
  ]

  return (
    <section className="mt-8">
      <div className="flex items-center justify-between">
        <h2 className="text-title">Experiments</h2>
        <div className="flex items-center gap-2">
          <Select
            value={status || 'all'}
            onValueChange={(v) => {
              setStatus(v === 'all' ? '' : (v as ExperimentStatus))
              setPage(1)
            }}
          >
            <SelectTrigger aria-label="Status" size="sm" className="w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All statuses</SelectItem>
              {STATUSES.map((s) => (
                <SelectItem key={s} value={s}>
                  {s}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select
            value={algorithm || 'all'}
            onValueChange={(v) => {
              setAlgorithm(v === 'all' ? '' : v)
              setPage(1)
            }}
          >
            <SelectTrigger aria-label="Algorithm" size="sm" className="w-44">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All algorithms</SelectItem>
              {ALGORITHMS.map((a) => (
                <SelectItem key={a.name} value={a.name}>
                  {a.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button
            variant="outline"
            size="sm"
            disabled={selected.length !== 2}
            title={selected.length !== 2 ? 'Select exactly two runs to compare' : undefined}
            onClick={() => navigate(`/training/compare?a=${selected[0]}&b=${selected[1]}`)}
          >
            Compare ({selected.length}/2)
          </Button>
        </div>
      </div>
      <div className="mt-3">
        <DataTable
          columns={columns}
          rows={query.data?.data}
          rowKey={(e) => e.id}
          onRowClick={(e) => onOpen(e.id)}
          isLoading={query.isLoading}
          isError={query.isError}
          emptyTitle="No experiments yet"
          emptyDescription="Each training job records a run with its params, metrics, and artifacts."
        />
        <PaginationBar page={query.data?.page} onPageChange={setPage} />
      </div>
    </section>
  )
}

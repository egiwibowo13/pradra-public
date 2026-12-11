import { useQuery } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import { api } from '../../api/client'
import type { components } from '../../api/schema'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { PageHeader } from '../../components/layout/PageHeader'

type Experiment = components['schemas']['Experiment']
type FieldDiff = components['schemas']['FieldDiff']

function fmtValue(v: unknown): string {
  if (v === undefined) return '(absent)'
  if (typeof v === 'object' && v !== null) return JSON.stringify(v)
  return String(v)
}

function DiffTable({ diffs, emptyLabel }: { diffs: FieldDiff[]; emptyLabel: string }) {
  if (diffs.length === 0) {
    return <p className="p-4 text-sm text-muted-foreground">{emptyLabel}</p>
  }
  return (
    <table className="w-full text-sm">
      <thead>
        <tr className="border-b border-border text-left text-xs text-muted-foreground uppercase">
          <th className="px-4 py-2 font-medium">Field</th>
          <th className="px-4 py-2 font-medium">Run A</th>
          <th className="px-4 py-2 font-medium">Run B</th>
        </tr>
      </thead>
      <tbody>
        {diffs.map((d) => (
          <tr key={d.field} className="border-b border-border last:border-0">
            <td className="px-4 py-2 font-medium">{d.field}</td>
            <td className="px-4 py-2 font-mono text-xs tabular-nums">{fmtValue(d.a)}</td>
            <td className="px-4 py-2 font-mono text-xs tabular-nums">{fmtValue(d.b)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function RunCard({ label, exp }: { label: string; exp: Experiment }) {
  return (
    <div className="rounded-lg border border-border bg-card p-4">
      <div className="flex items-center gap-2">
        <span className="rounded-full bg-primary px-2 py-0.5 text-xs font-medium text-primary-foreground">
          {label}
        </span>
        <span className="font-medium">{exp.algorithm}</span>
        <StatusBadge status={exp.status} />
      </div>
      <dl className="mt-3 space-y-1 text-sm">
        <div className="flex gap-2">
          <dt className="text-muted-foreground">Run:</dt>
          <dd>
            <Link
              to={`/training/experiments/${exp.id}`}
              className="font-mono text-xs hover:underline"
            >
              {exp.id.slice(0, 8)}
            </Link>
          </dd>
        </div>
        <div className="flex gap-2">
          <dt className="text-muted-foreground">Started:</dt>
          <dd>{new Date(exp.created_at).toLocaleString()}</dd>
        </div>
      </dl>
    </div>
  )
}

export function ExperimentComparePage() {
  const [searchParams] = useSearchParams()
  const a = searchParams.get('a') ?? ''
  const b = searchParams.get('b') ?? ''

  const query = useQuery({
    queryKey: ['experiment-compare', a, b],
    enabled: !!a && !!b,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/experiments/compare', {
        params: { query: { a, b } },
      })
      if (error || !data) throw new Error('Failed to compare experiments')
      return data.data
    },
  })

  if (!a || !b) {
    return (
      <div
        role="alert"
        className="rounded-md border border-warning/40 bg-warning-bg p-3 text-sm text-warning-fg"
      >
        Pick two runs on the{' '}
        <Link to="/training" className="underline">
          Training
        </Link>{' '}
        page to compare.
      </div>
    )
  }
  if (query.isLoading) return <p className="text-sm text-muted-foreground">Comparing runs…</p>
  if (query.isError || !query.data) {
    return (
      <div
        role="alert"
        className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
      >
        Failed to compare experiments.
      </div>
    )
  }

  const cmp = query.data

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav aria-label="Breadcrumb" className="text-sm text-muted-foreground">
            <Link to="/training" className="hover:underline">
              Training
            </Link>{' '}
            / Compare runs
          </nav>
        }
        title="Compare runs"
      />

      <div className="mt-6 grid gap-4 sm:grid-cols-2">
        <RunCard label="A" exp={cmp.a} />
        <RunCard label="B" exp={cmp.b} />
      </div>

      <section className="mt-8">
        <h2 className="text-title">Param differences</h2>
        <div className="mt-3 overflow-x-auto rounded-lg border border-border bg-card">
          <DiffTable diffs={cmp.param_diff} emptyLabel="Params are identical." />
        </div>
      </section>

      <section className="mt-8">
        <h2 className="text-title">Metric differences</h2>
        <div className="mt-3 overflow-x-auto rounded-lg border border-border bg-card">
          <DiffTable diffs={cmp.metric_diff} emptyLabel="Metrics are identical." />
        </div>
      </section>
    </div>
  )
}

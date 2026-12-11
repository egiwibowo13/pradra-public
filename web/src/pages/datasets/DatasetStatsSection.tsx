import { useState } from 'react'
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { DataTable, type Column } from '../../components/ui/DataTable'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import type { ColumnStats, DatasetStats } from '../../features/datasets/stats'

// Single-series charts: one hue (blue), recessive grid/axes, tooltip on hover.
const SERIES = 'var(--chart-1)'
const GRID = 'var(--chart-grid)'
const INK_MUTED = 'var(--muted-foreground)'
const CURSOR = 'var(--accent)'

function fmtNum(n: number | undefined): string {
  if (n === undefined) return '—'
  return n.toLocaleString(undefined, { maximumFractionDigits: 4 })
}

function MissingValuesChart({ columns }: { columns: ColumnStats[] }) {
  const data = columns.map((c) => ({
    name: c.name,
    missing: Number((c.missing_ratio * 100).toFixed(2)),
  }))
  const height = Math.max(120, data.length * 30 + 40)
  return (
    <ResponsiveContainer width="100%" height={height}>
      <BarChart data={data} layout="vertical" margin={{ top: 4, right: 24, bottom: 4, left: 8 }}>
        <CartesianGrid horizontal={false} stroke={GRID} />
        <XAxis
          type="number"
          domain={[0, 100]}
          unit="%"
          tick={{ fontSize: 12, fill: INK_MUTED }}
          axisLine={false}
          tickLine={false}
        />
        <YAxis
          type="category"
          dataKey="name"
          width={130}
          tick={{ fontSize: 12, fill: INK_MUTED }}
          axisLine={false}
          tickLine={false}
        />
        <Tooltip
          formatter={(v) => [`${String(v)}%`, 'Missing']}
          cursor={{ fill: CURSOR }}
          contentStyle={{ fontSize: 12, borderRadius: 6, borderColor: 'var(--border)', background: 'var(--popover)', color: 'var(--popover-foreground)' }}
        />
        <Bar
          dataKey="missing"
          fill={SERIES}
          barSize={14}
          radius={[0, 4, 4, 0]}
          background={{ fill: 'var(--muted)', radius: 4 }}
        />
      </BarChart>
    </ResponsiveContainer>
  )
}

function TopValuesChart({ col }: { col: ColumnStats }) {
  const data = (col.top_values ?? []).map((tv) => ({ name: tv.value, count: tv.count }))
  if (data.length === 0) {
    return <p className="text-sm text-muted-foreground">No value frequencies for this column.</p>
  }
  const height = Math.max(120, data.length * 30 + 40)
  return (
    <ResponsiveContainer width="100%" height={height}>
      <BarChart data={data} layout="vertical" margin={{ top: 4, right: 24, bottom: 4, left: 8 }}>
        <CartesianGrid horizontal={false} stroke={GRID} />
        <XAxis
          type="number"
          allowDecimals={false}
          tick={{ fontSize: 12, fill: INK_MUTED }}
          axisLine={false}
          tickLine={false}
        />
        <YAxis
          type="category"
          dataKey="name"
          width={130}
          tick={{ fontSize: 12, fill: INK_MUTED }}
          axisLine={false}
          tickLine={false}
        />
        <Tooltip
          formatter={(v) => [Number(v).toLocaleString(), 'Rows']}
          cursor={{ fill: CURSOR }}
          contentStyle={{ fontSize: 12, borderRadius: 6, borderColor: 'var(--border)', background: 'var(--popover)', color: 'var(--popover-foreground)' }}
        />
        <Bar
          dataKey="count"
          fill={SERIES}
          barSize={14}
          radius={[0, 4, 4, 0]}
          background={{ fill: 'var(--muted)', radius: 4 }}
        />
      </BarChart>
    </ResponsiveContainer>
  )
}

function NumericSummary({ col }: { col: ColumnStats }) {
  const entries: Array<[string, string]> = [
    ['Min', fmtNum(col.min)],
    ['Max', fmtNum(col.max)],
    ['Mean', fmtNum(col.mean)],
    ['Std dev', fmtNum(col.std)],
  ]
  return (
    <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
      {entries.map(([label, value]) => (
        <div key={label} className="rounded-md bg-muted p-3">
          <dt className="text-xs text-muted-foreground">{label}</dt>
          <dd className="mt-1 text-base font-semibold tabular-nums">{value}</dd>
        </div>
      ))}
    </dl>
  )
}

export function DatasetStatsSection({ stats }: { stats: DatasetStats }) {
  const [selected, setSelected] = useState(stats.columns[0]?.name ?? '')
  const col = stats.columns.find((c) => c.name === selected) ?? stats.columns[0]

  const statColumns: Column<ColumnStats>[] = [
    { key: 'name', header: 'Column', render: (c) => <span className="font-medium">{c.name}</span> },
    { key: 'type', header: 'Type', render: (c) => <code className="text-xs">{c.type}</code> },
    {
      key: 'missing',
      header: 'Missing',
      className: 'text-muted-foreground',
      render: (c) => `${c.missing_count.toLocaleString()} (${(c.missing_ratio * 100).toFixed(1)}%)`,
    },
    {
      key: 'distinct',
      header: 'Distinct',
      className: 'text-muted-foreground',
      render: (c) => c.distinct_count.toLocaleString(),
    },
    { key: 'min', header: 'Min', className: 'text-muted-foreground', render: (c) => fmtNum(c.min) },
    { key: 'max', header: 'Max', className: 'text-muted-foreground', render: (c) => fmtNum(c.max) },
    { key: 'mean', header: 'Mean', className: 'text-muted-foreground', render: (c) => fmtNum(c.mean) },
    { key: 'std', header: 'Std dev', className: 'text-muted-foreground', render: (c) => fmtNum(c.std) },
  ]

  return (
    <div className="space-y-4">
      <div className="grid gap-4 lg:grid-cols-2">
        <figure className="rounded-lg border border-border bg-card p-4">
          <figcaption className="text-sm font-medium">Missing values by column</figcaption>
          <div className="mt-3">
            <MissingValuesChart columns={stats.columns} />
          </div>
        </figure>

        <div className="rounded-lg border border-border bg-card p-4">
          <div className="flex items-center justify-between gap-3">
            <p className="text-sm font-medium">Column explorer</p>
            <Select value={col?.name ?? ''} onValueChange={setSelected}>
              <SelectTrigger aria-label="Column" size="sm" className="w-56">
                <SelectValue placeholder="Column" />
              </SelectTrigger>
              <SelectContent>
                {stats.columns.map((c) => (
                  <SelectItem key={c.name} value={c.name}>
                    {c.name} ({c.type})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="mt-3">
            {col ? (
              col.type === 'number' ? (
                <NumericSummary col={col} />
              ) : (
                <TopValuesChart col={col} />
              )
            ) : (
              <p className="text-sm text-muted-foreground">No columns profiled.</p>
            )}
          </div>
        </div>
      </div>

      <DataTable
        columns={statColumns}
        rows={stats.columns}
        rowKey={(c) => c.name}
        emptyTitle="No column statistics"
      />
    </div>
  )
}

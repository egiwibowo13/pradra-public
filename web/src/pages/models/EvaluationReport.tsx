import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'

// Theme-token single series over recessive hairline grid, matching the
// dataset stats charts. CSS vars resolve inside SVG, so both themes work.
const SERIES = 'var(--chart-1)'
const GRID = 'var(--chart-grid)'
const INK_MUTED = 'var(--muted-foreground)'
const CURSOR = 'var(--accent)'

// Metrics that live on a 0..1 scale and read well as a bar chart. roc_auc is
// included but skipped when null (e.g. a class missing from the test split).
const RATIO_METRICS = ['accuracy', 'precision', 'recall', 'f1', 'roc_auc'] as const

interface ReportShape {
  problem_type?: string
  target_column?: string
  row_count?: number
  test_row_count?: number
  metrics?: Record<string, unknown>
  confusion_matrix?: number[][]
  labels?: string[]
}

function fmt(n: number): string {
  return n.toLocaleString(undefined, { maximumFractionDigits: 4 })
}

function MetricTiles({ metrics }: { metrics: Record<string, number> }) {
  const entries = Object.entries(metrics)
  if (entries.length === 0) {
    return <p className="text-sm text-muted-foreground">No metrics recorded.</p>
  }
  return (
    <dl className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
      {entries.map(([key, value]) => (
        <div key={key} className="rounded-md bg-muted p-3">
          <dt className="text-xs text-muted-foreground">{key}</dt>
          <dd className="mt-1 text-base font-semibold tabular-nums">{fmt(value)}</dd>
        </div>
      ))}
    </dl>
  )
}

function MetricsBarChart({ metrics }: { metrics: Record<string, number> }) {
  const data = RATIO_METRICS.filter((k) => typeof metrics[k] === 'number').map((k) => ({
    name: k,
    value: Number(metrics[k].toFixed(4)),
  }))
  if (data.length === 0) return null
  return (
    <ResponsiveContainer width="100%" height={data.length * 34 + 40}>
      <BarChart data={data} layout="vertical" margin={{ top: 4, right: 32, bottom: 4, left: 8 }}>
        <CartesianGrid horizontal={false} stroke={GRID} />
        <XAxis
          type="number"
          domain={[0, 1]}
          tick={{ fontSize: 12, fill: INK_MUTED }}
          axisLine={false}
          tickLine={false}
        />
        <YAxis
          type="category"
          dataKey="name"
          width={90}
          tick={{ fontSize: 12, fill: INK_MUTED }}
          axisLine={false}
          tickLine={false}
        />
        <Tooltip
          formatter={(v) => [fmt(Number(v)), 'Score']}
          cursor={{ fill: CURSOR }}
          contentStyle={{ fontSize: 12, borderRadius: 6, borderColor: 'var(--border)', background: 'var(--popover)', color: 'var(--popover-foreground)' }}
        />
        <Bar
          dataKey="value"
          fill={SERIES}
          barSize={16}
          radius={[0, 4, 4, 0]}
          background={{ fill: 'var(--muted)', radius: 4 }}
        />
      </BarChart>
    </ResponsiveContainer>
  )
}

// CSS-grid heatmap: cell shade scales with count relative to the busiest cell.
// Rows are the true class, columns the predicted class (sklearn convention).
function ConfusionMatrix({ matrix, labels }: { matrix: number[][]; labels: string[] }) {
  const max = Math.max(1, ...matrix.flat())
  return (
    <div className="overflow-x-auto">
      <table className="border-separate border-spacing-1 text-xs">
        <thead>
          <tr>
            <th className="p-1" />
            <th
              className="text-muted-foreground p-1 font-medium"
              colSpan={labels.length}
              scope="colgroup"
            >
              Predicted
            </th>
          </tr>
          <tr>
            <th className="p-1" />
            {labels.map((l) => (
              <th key={l} scope="col" className="text-muted-foreground p-1 font-medium">
                {l}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {matrix.map((row, i) => (
            <tr key={labels[i] ?? i}>
              <th scope="row" className="text-muted-foreground p-1 text-right font-medium">
                {labels[i] ?? i}
              </th>
              {row.map((count, j) => {
                const ratio = count / max
                return (
                  <td
                    key={j}
                    className="h-10 w-12 rounded-sm text-center align-middle tabular-nums"
                    style={{
                      // Tint capped at ~63% so the foreground token stays
                      // readable on every cell in both themes.
                      backgroundColor: `color-mix(in srgb, var(--chart-1) ${(8 + ratio * 55).toFixed(0)}%, var(--card))`,
                      color: 'var(--foreground)',
                    }}
                    title={`actual ${labels[i] ?? i} → predicted ${labels[j] ?? j}: ${count}`}
                  >
                    {count}
                  </td>
                )
              })}
            </tr>
          ))}
        </tbody>
      </table>
      <p className="text-muted-foreground mt-2 text-xs">
        Rows = actual class · columns = predicted class. The diagonal is correct predictions.
      </p>
    </div>
  )
}

export function EvaluationReport({ report }: { report: Record<string, unknown> }) {
  const r = report as ReportShape
  const rawMetrics = r.metrics ?? {}
  // Keep only finite numeric metrics; drop nulls (e.g. roc_auc when undefined).
  const metrics: Record<string, number> = {}
  for (const [k, v] of Object.entries(rawMetrics)) {
    if (typeof v === 'number' && Number.isFinite(v)) metrics[k] = v
  }

  if (Object.keys(metrics).length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        No report yet — the metrics report is written when the evaluation succeeds.
      </p>
    )
  }

  const isClassification = r.problem_type === 'classification'
  const hasMatrix =
    Array.isArray(r.confusion_matrix) && Array.isArray(r.labels) && r.labels.length > 0

  return (
    <div className="space-y-6">
      <div className="text-muted-foreground flex flex-wrap gap-x-4 gap-y-1 text-xs">
        {r.problem_type ? <span>Problem: {r.problem_type}</span> : null}
        {r.target_column ? <span>Target: {r.target_column}</span> : null}
        {typeof r.test_row_count === 'number' ? (
          <span>Test rows: {r.test_row_count.toLocaleString()}</span>
        ) : null}
      </div>

      <MetricTiles metrics={metrics} />

      {isClassification ? (
        <div className="grid gap-6 lg:grid-cols-2">
          <figure className="border-border bg-card rounded-lg border p-4">
            <figcaption className="text-sm font-medium">Metrics</figcaption>
            <div className="mt-3">
              <MetricsBarChart metrics={metrics} />
            </div>
          </figure>
          {hasMatrix ? (
            <figure className="border-border bg-card rounded-lg border p-4">
              <figcaption className="text-sm font-medium">Confusion matrix</figcaption>
              <div className="mt-3">
                <ConfusionMatrix matrix={r.confusion_matrix!} labels={r.labels!} />
              </div>
            </figure>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

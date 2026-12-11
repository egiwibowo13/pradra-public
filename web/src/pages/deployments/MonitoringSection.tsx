import { useQuery } from '@tanstack/react-query'
import {
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { api } from '../../api/client'
import type { components } from '../../api/schema'

type DeploymentMetrics = components['schemas']['DeploymentMetrics']
type Alert = components['schemas']['Alert']

// Notion-blue for the primary series, matching EvaluationReport/DatasetStats.
// Error rate gets a distinct warm color so the two lines read apart at a
// glance on the dual-axis chart.
const REQUEST_COLOR = 'var(--chart-1)'
const ERROR_COLOR = 'var(--danger)'
const GRID = 'var(--chart-grid)'
const INK_MUTED = 'var(--muted-foreground)'
const CURSOR = 'var(--accent)'

type QueryResult<T> =
  | { kind: 'ok'; value: T }
  | { kind: 'unavailable' }
  | { kind: 'error' }

async function fetchMetrics(deploymentId: string): Promise<QueryResult<DeploymentMetrics>> {
  const { data, error, response } = await api.GET('/api/v1/deployments/{id}/metrics', {
    params: { path: { id: deploymentId }, query: { range: '1h' } },
  })
  if (response?.status === 503) return { kind: 'unavailable' }
  if (error || !data) return { kind: 'error' }
  return { kind: 'ok', value: data.data }
}

async function fetchAlerts(deploymentId: string): Promise<QueryResult<Alert[]>> {
  const { data, error, response } = await api.GET('/api/v1/deployments/{id}/alerts', {
    params: { path: { id: deploymentId } },
  })
  if (response?.status === 503) return { kind: 'unavailable' }
  if (error || !data) return { kind: 'error' }
  return { kind: 'ok', value: data.data }
}

function formatRate(v: number): string {
  return `${v.toFixed(2)} req/s`
}
function formatPercent(v: number): string {
  return `${(v * 100).toFixed(2)}%`
}
function formatMs(v: number): string {
  return `${v.toFixed(0)} ms`
}
function formatTick(iso: string): string {
  return new Date(iso).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
}

function StatTile({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-md bg-muted p-3">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-1 text-base font-semibold tabular-nums">{value}</dd>
    </div>
  )
}

const SEVERITY_CLASSES: Record<string, string> = {
  critical: 'bg-danger-bg text-danger-fg',
  warning: 'bg-warning-bg text-warning-fg',
  info: 'bg-muted text-muted-foreground',
}

function SeverityBadge({ severity }: { severity: string }) {
  const cls = SEVERITY_CLASSES[severity] ?? 'bg-muted text-muted-foreground'
  return (
    <span className={`rounded-full px-2 py-0.5 text-xs font-medium ${cls}`}>{severity}</span>
  )
}

function AlertList({ alerts }: { alerts: Alert[] }) {
  if (alerts.length === 0) {
    return <p className="text-sm text-muted-foreground">No active alerts.</p>
  }
  return (
    <ul className="space-y-2">
      {alerts.map((a) => (
        <li
          key={a.fingerprint}
          className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border border-border bg-card p-3 text-sm"
        >
          <SeverityBadge severity={a.severity} />
          <span className="font-medium">{a.name}</span>
          {a.summary ? <span className="text-muted-foreground">{a.summary}</span> : null}
          <span className="ml-auto text-xs text-muted-foreground">
            since {new Date(a.starts_at).toLocaleString()}
          </span>
        </li>
      ))}
    </ul>
  )
}

// Unavailable is a disabled-feature state (Prometheus/Alertmanager not
// configured for this environment), not a failure — no red error box.
function UnavailableNotice({ what }: { what: string }) {
  return (
    <p className="text-sm text-muted-foreground">
      {what} isn't configured for this environment.
    </p>
  )
}

function ErrorNotice() {
  return (
    <div
      role="alert"
      className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
    >
      Failed to load monitoring data.
    </div>
  )
}

export function MonitoringSection({ deploymentId }: { deploymentId: string }) {
  const metricsQuery = useQuery({
    queryKey: ['deployment-metrics', deploymentId],
    queryFn: () => fetchMetrics(deploymentId),
    refetchInterval: 30000,
  })
  const alertsQuery = useQuery({
    queryKey: ['deployment-alerts', deploymentId],
    queryFn: () => fetchAlerts(deploymentId),
    refetchInterval: 30000,
  })

  const metricsResult = metricsQuery.data
  const alertsResult = alertsQuery.data

  return (
    <section className="mt-8">
      <div className="flex items-center justify-between">
        <h2 className="text-title">Monitoring</h2>
        {metricsResult?.kind === 'ok' && metricsResult.value.grafana_url ? (
          <a
            href={metricsResult.value.grafana_url}
            target="_blank"
            rel="noopener noreferrer"
            className="text-sm font-medium text-primary hover:underline"
          >
            Open in Grafana ↗
          </a>
        ) : null}
      </div>

      <div className="mt-3">
        {metricsQuery.isLoading ? (
          <p className="text-sm text-muted-foreground">Loading metrics…</p>
        ) : metricsResult?.kind === 'unavailable' ? (
          <UnavailableNotice what="Metrics" />
        ) : metricsResult?.kind === 'error' ? (
          <ErrorNotice />
        ) : metricsResult?.kind === 'ok' ? (
          <MetricsView metrics={metricsResult.value} />
        ) : null}
      </div>

      <div className="mt-6">
        <h3 className="text-sm font-medium">Active alerts</h3>
        <div className="mt-2">
          {alertsQuery.isLoading ? (
            <p className="text-sm text-muted-foreground">Loading alerts…</p>
          ) : alertsResult?.kind === 'unavailable' ? (
            <UnavailableNotice what="Alerting" />
          ) : alertsResult?.kind === 'error' ? (
            <ErrorNotice />
          ) : alertsResult?.kind === 'ok' ? (
            <AlertList alerts={alertsResult.value} />
          ) : null}
        </div>
      </div>
    </section>
  )
}

function MetricsView({ metrics }: { metrics: DeploymentMetrics }) {
  const chartData = metrics.series.map((p) => ({
    timestamp: p.timestamp,
    request_rate: Number(p.request_rate.toFixed(3)),
    error_rate: Number((p.error_rate * 100).toFixed(3)),
    latency_p95_ms: Number(p.latency_p95_ms.toFixed(1)),
  }))

  return (
    <div className="space-y-6">
      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
        <StatTile label="Request rate" value={formatRate(metrics.request_rate)} />
        <StatTile label="Error rate" value={formatPercent(metrics.error_rate)} />
        <StatTile label="Latency p50" value={formatMs(metrics.latency_p50_ms)} />
        <StatTile label="Latency p95" value={formatMs(metrics.latency_p95_ms)} />
        <StatTile label="Latency p99" value={formatMs(metrics.latency_p99_ms)} />
      </dl>

      {chartData.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          No traffic in the last hour — the chart fills in once predictions are served.
        </p>
      ) : (
        <div className="grid gap-6 lg:grid-cols-2">
          <figure className="rounded-lg border border-border bg-card p-4">
            <figcaption className="text-sm font-medium">Request rate &amp; error rate</figcaption>
            <div className="mt-3">
              <ResponsiveContainer width="100%" height={220}>
                <LineChart data={chartData} margin={{ top: 4, right: 8, bottom: 4, left: 0 }}>
                  <CartesianGrid stroke={GRID} vertical={false} />
                  <XAxis
                    dataKey="timestamp"
                    tickFormatter={formatTick}
                    tick={{ fontSize: 11, fill: INK_MUTED }}
                    axisLine={false}
                    tickLine={false}
                    minTickGap={32}
                  />
                  <YAxis
                    yAxisId="rate"
                    tick={{ fontSize: 11, fill: INK_MUTED }}
                    axisLine={false}
                    tickLine={false}
                    width={40}
                  />
                  <YAxis
                    yAxisId="error"
                    orientation="right"
                    unit="%"
                    tick={{ fontSize: 11, fill: INK_MUTED }}
                    axisLine={false}
                    tickLine={false}
                    width={40}
                  />
                  <Tooltip
                    labelFormatter={(v) => new Date(v as string).toLocaleString()}
                    contentStyle={{ fontSize: 12, borderRadius: 6, borderColor: 'var(--border)', background: 'var(--popover)', color: 'var(--popover-foreground)' }}
                    cursor={{ stroke: CURSOR }}
                  />
                  <Line
                    yAxisId="rate"
                    type="monotone"
                    dataKey="request_rate"
                    name="Request rate (req/s)"
                    stroke={REQUEST_COLOR}
                    strokeWidth={2}
                    dot={false}
                  />
                  <Line
                    yAxisId="error"
                    type="monotone"
                    dataKey="error_rate"
                    name="Error rate (%)"
                    stroke={ERROR_COLOR}
                    strokeWidth={2}
                    dot={false}
                  />
                </LineChart>
              </ResponsiveContainer>
            </div>
          </figure>

          <figure className="rounded-lg border border-border bg-card p-4">
            <figcaption className="text-sm font-medium">Latency p95</figcaption>
            <div className="mt-3">
              <ResponsiveContainer width="100%" height={220}>
                <LineChart data={chartData} margin={{ top: 4, right: 8, bottom: 4, left: 0 }}>
                  <CartesianGrid stroke={GRID} vertical={false} />
                  <XAxis
                    dataKey="timestamp"
                    tickFormatter={formatTick}
                    tick={{ fontSize: 11, fill: INK_MUTED }}
                    axisLine={false}
                    tickLine={false}
                    minTickGap={32}
                  />
                  <YAxis
                    unit="ms"
                    tick={{ fontSize: 11, fill: INK_MUTED }}
                    axisLine={false}
                    tickLine={false}
                    width={48}
                  />
                  <Tooltip
                    labelFormatter={(v) => new Date(v as string).toLocaleString()}
                    contentStyle={{ fontSize: 12, borderRadius: 6, borderColor: 'var(--border)', background: 'var(--popover)', color: 'var(--popover-foreground)' }}
                    cursor={{ stroke: CURSOR }}
                  />
                  <Line
                    type="monotone"
                    dataKey="latency_p95_ms"
                    name="p95 latency (ms)"
                    stroke={REQUEST_COLOR}
                    strokeWidth={2}
                    dot={false}
                  />
                </LineChart>
              </ResponsiveContainer>
            </div>
          </figure>
        </div>
      )}
    </div>
  )
}

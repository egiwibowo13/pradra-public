import { useQuery } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { api } from '../../api/client'
import type { components } from '../../api/schema'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PageHeader } from '../../components/layout/PageHeader'

type Alert = components['schemas']['Alert']

const SEVERITY_CLASSES: Record<string, string> = {
  critical: 'bg-danger-bg text-danger-fg',
  warning: 'bg-warning-bg text-warning-fg',
  info: 'bg-muted text-muted-foreground',
}

function SeverityBadge({ severity }: { severity: string }) {
  const cls = SEVERITY_CLASSES[severity] ?? 'bg-muted text-muted-foreground'
  return <span className={`rounded-full px-2 py-0.5 text-xs font-medium ${cls}`}>{severity}</span>
}

export function MonitoringPage() {
  const navigate = useNavigate()

  const alertsQuery = useQuery({
    queryKey: ['monitoring-alerts'],
    refetchInterval: 30000,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/api/v1/monitoring/alerts')
      if (response?.status === 503) return { unavailable: true as const, alerts: [] as Alert[] }
      if (error || !data) throw new Error('Failed to load alerts')
      return { unavailable: false as const, alerts: data.data }
    },
  })

  const columns: Column<Alert>[] = [
    { key: 'severity', header: 'Severity', render: (a) => <SeverityBadge severity={a.severity} /> },
    { key: 'name', header: 'Alert', render: (a) => a.name },
    {
      key: 'summary',
      header: 'Summary',
      className: 'text-muted-foreground',
      render: (a) => a.summary ?? '',
    },
    {
      key: 'deployment',
      header: 'Deployment',
      className: 'font-mono text-xs text-muted-foreground',
      render: (a) => (a.deployment_id ? a.deployment_id.slice(0, 8) : '—'),
    },
    {
      key: 'starts_at',
      header: 'Since',
      className: 'text-muted-foreground',
      render: (a) => new Date(a.starts_at).toLocaleString(),
    },
  ]

  return (
    <div>
      <PageHeader
        title="Monitoring"
        description="Active alerts across every deployment (P-072). Open a deployment to see its live operational metrics."
      />

      <div className="mt-6">
        {alertsQuery.data?.unavailable ? (
          <p className="text-sm text-muted-foreground">
            Alerting isn't configured for this environment.
          </p>
        ) : (
          <DataTable
            columns={columns}
            rows={alertsQuery.data?.alerts}
            rowKey={(a) => a.fingerprint}
            onRowClick={(a) => (a.deployment_id ? navigate(`/deployments/${a.deployment_id}`) : undefined)}
            isLoading={alertsQuery.isLoading}
            isError={alertsQuery.isError}
            emptyTitle="No active alerts"
            emptyDescription="Error-rate and latency alerts (P-072) will show up here while they're firing."
          />
        )}
      </div>
    </div>
  )
}

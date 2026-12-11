import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from 'react-router-dom'
import { api } from '../../api/client'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { DetailList } from '../../components/ui/DetailList'
import { LifecycleRail, LineageFlow, FlowNode, type RailStage } from '../../components/lifecycle'
import { PageHeader } from '../../components/layout/PageHeader'

// The training-run lifecycle, terminal segment coloured by outcome.
function runStages(status: string): { stages: RailStage[]; current: string } {
  const terminal = status === 'queued' || status === 'running'
  const stages: RailStage[] = [
    { key: 'queued', label: 'Queued', state: 'done' },
    {
      key: 'running',
      label: 'Running',
      state: status === 'queued' ? 'pending' : status === 'running' ? 'current' : 'done',
    },
    {
      key: 'terminal',
      label: terminal ? 'Complete' : status === 'failed' ? 'Failed' : status === 'cancelled' ? 'Cancelled' : 'Succeeded',
      state: terminal ? 'pending' : status === 'failed' ? 'failed' : status === 'cancelled' ? 'blocked' : 'done',
    },
  ]
  return { stages, current: status === 'queued' ? 'queued' : status === 'running' ? 'running' : 'terminal' }
}

function KeyValueTable({
  data,
  emptyLabel,
}: {
  data: Record<string, unknown>
  emptyLabel: string
}) {
  const entries = Object.entries(data)
  if (entries.length === 0) {
    return <p className="p-4 text-sm text-muted-foreground">{emptyLabel}</p>
  }
  return (
    <table className="w-full text-sm">
      <tbody>
        {entries.map(([key, value]) => (
          <tr key={key} className="border-b border-border last:border-0">
            <td className="w-1/3 px-4 py-2 font-medium">{key}</td>
            <td className="px-4 py-2 font-mono text-xs whitespace-pre-wrap text-muted-foreground">
              {typeof value === 'object' && value !== null
                ? JSON.stringify(value, null, 2)
                : String(value)}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

export function ExperimentDetailPage() {
  const { experimentId = '' } = useParams()

  const query = useQuery({
    queryKey: ['experiment', experimentId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/experiments/{id}', {
        params: { path: { id: experimentId } },
      })
      if (error || !data) throw new Error('Failed to load experiment')
      return data.data
    },
  })
  const exp = query.data

  if (query.isLoading) return <p className="text-sm text-muted-foreground">Loading experiment…</p>
  if (query.isError || !exp) {
    return (
      <div
        role="alert"
        className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
      >
        Failed to load experiment.
      </div>
    )
  }

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav aria-label="Breadcrumb" className="text-sm text-muted-foreground">
            <Link to="/training" className="hover:underline">
              Training
            </Link>{' '}
            / Experiment {exp.id.slice(0, 8)}
          </nav>
        }
        title={exp.algorithm}
        badge={<StatusBadge status={exp.status} />}
      />

      {(() => {
        const { stages, current } = runStages(exp.status)
        return <LifecycleRail stages={stages} current={current} ariaLabel="Run lifecycle" />
      })()}

      {exp.error ? (
        <div
          role="alert"
          className="mt-3 rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
        >
          {exp.error}
        </div>
      ) : null}

      <section className="mt-6">
        <h2 className="text-title">Lineage</h2>
        <div className="mt-3 rounded-xl border border-border bg-card p-4">
          <LineageFlow>
            <FlowNode
              kind="Feature set ver"
              title={exp.feature_set_version_id.slice(0, 8)}
              meta="input data"
            />
            <FlowNode kind="Experiment" title={exp.id.slice(0, 8)} meta="this run" highlight />
            <FlowNode kind="Candidate" title="Model registry" meta="register from this run" to="/models" />
          </LineageFlow>
        </div>
      </section>

      <div className="mt-6">
        <DetailList
          rows={[
            { label: 'Job', value: exp.job_id, mono: true },
            { label: 'Feature set version', value: exp.feature_set_version_id, mono: true },
            { label: 'Started', value: new Date(exp.created_at).toLocaleString() },
            { label: 'Ended', value: exp.ended_at ? new Date(exp.ended_at).toLocaleString() : '—' },
            { label: 'Artifact', value: exp.artifact_ref || '—', mono: true },
            { label: 'Logs', value: exp.logs_ref || '—', mono: true },
          ]}
        />
      </div>

      <div className="mt-8 grid gap-6 lg:grid-cols-2">
        <section>
          <h2 className="text-title">Params</h2>
          <div className="mt-3 rounded-lg border border-border bg-card">
            <KeyValueTable data={exp.params} emptyLabel="No params recorded." />
          </div>
        </section>
        <section>
          <h2 className="text-title">Metrics</h2>
          <div className="mt-3 rounded-lg border border-border bg-card">
            <KeyValueTable
              data={exp.metrics}
              emptyLabel="No metrics yet — populated when the run succeeds."
            />
          </div>
        </section>
      </div>
    </div>
  )
}

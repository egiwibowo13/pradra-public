import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { DetailList } from '../../components/ui/DetailList'
import { formatTokens, formatUSD } from '../../features/budget/budget'
import { toast } from '../../stores/toast'
import { BatchSection } from './BatchSection'
import { DriftSection } from './DriftSection'
import { MonitoringSection } from './MonitoringSection'
import { PageHeader } from '../../components/layout/PageHeader'

type HistoryEvent = components['schemas']['PredictionHistoryEvent']

interface PlaygroundResult {
  outputs: Record<string, unknown>
  latencyMs: number
}

export function DeploymentDetailPage() {
  const { deploymentId = '' } = useParams()
  const [historyPage, setHistoryPage] = useState(1)
  const [inputsText, setInputsText] = useState('{\n  \n}')
  const [result, setResult] = useState<PlaygroundResult | null>(null)

  const deploymentQuery = useQuery({
    queryKey: ['deployment', deploymentId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/deployments/{id}', {
        params: { path: { id: deploymentId } },
      })
      if (error || !data) throw new Error('Failed to load deployment')
      return data.data
    },
  })
  const deployment = deploymentQuery.data

  const healthQuery = useQuery({
    queryKey: ['deployment-health', deploymentId],
    enabled: !!deployment,
    refetchInterval: 10000,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/deployments/{id}/health', {
        params: { path: { id: deploymentId } },
      })
      if (error || !data) throw new Error('Failed to load health')
      return data.data
    },
  })

  const historyQuery = useQuery({
    queryKey: ['deployment-history', deploymentId, historyPage],
    enabled: !!deployment,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/deployments/{id}/history', {
        params: { path: { id: deploymentId }, query: { page: historyPage, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load history')
      return data
    },
  })

  // Playground: post the JSON inputs to the capability's prediction route and
  // measure round-trip latency client-side.
  const predictMutation = useMutation({
    mutationFn: async () => {
      if (!deployment) throw new Error('Deployment not loaded')
      let inputs: Record<string, unknown>
      try {
        inputs = inputsText.trim() ? (JSON.parse(inputsText) as Record<string, unknown>) : {}
      } catch {
        throw new Error('Inputs must be valid JSON')
      }
      const start = performance.now()
      const { data, error } = await api.POST('/api/v1/predict/{capability}', {
        params: { path: { capability: deployment.capability_id } },
        body: { inputs },
      })
      const latencyMs = Math.round(performance.now() - start)
      if (error || !data) throw new Error(errorMessage(error, 'Prediction failed'))
      return { outputs: data.data.outputs as Record<string, unknown>, latencyMs }
    },
    onSuccess: (res) => {
      setResult(res)
      void historyQuery.refetch()
    },
    onError: (err) => {
      setResult(null)
      toast.error('Prediction failed', err.message)
    },
  })

  const historyColumns: Column<HistoryEvent>[] = [
    { key: 'status', header: 'Status', render: (h) => <StatusBadge status={h.status} /> },
    {
      key: 'latency',
      header: 'Latency',
      className: 'text-muted-foreground tabular-nums',
      render: (h) => `${h.latency_ms} ms`,
    },
    {
      key: 'cost',
      header: 'Cost',
      className: 'text-muted-foreground tabular-nums',
      // Generative predictions meter tokens/USD (P-145); classic ML rows carry
      // none of the three, so a dash there is "not applicable", not "free".
      render: (h) =>
        !h.input_tokens && !h.output_tokens && !h.cost_usd
          ? '—'
          : `${formatTokens((h.input_tokens ?? 0) + (h.output_tokens ?? 0))} tok · ${formatUSD(h.cost_usd)}`,
    },
    {
      key: 'error',
      header: 'Error',
      className: 'max-w-xs truncate text-destructive',
      render: (h) => h.error || '',
    },
    {
      key: 'created_at',
      header: 'When',
      className: 'text-muted-foreground',
      render: (h) => new Date(h.created_at).toLocaleString(),
    },
  ]

  if (deploymentQuery.isLoading) {
    return <p className="text-sm text-muted-foreground">Loading deployment…</p>
  }
  if (deploymentQuery.isError || !deployment) {
    return (
      <div
        role="alert"
        className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
      >
        Failed to load deployment.
      </div>
    )
  }

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav aria-label="Breadcrumb" className="text-sm text-muted-foreground">
            <Link to="/deployments" className="hover:underline">
              Deployments
            </Link>{' '}
            / {deployment.id.slice(0, 8)}
          </nav>
        }
        title={`Deployment ${deployment.id.slice(0, 8)}`}
        badge={
          <>
            <StatusBadge status={deployment.status} />
            {healthQuery.data ? (
              <span
                className={`text-xs ${healthQuery.data.healthy ? 'text-success-fg' : 'text-destructive'}`}
              >
                ● {healthQuery.data.healthy ? 'healthy' : healthQuery.data.status || 'unhealthy'}
              </span>
            ) : null}
          </>
        }
      />

      {/* Endpoint display */}
      <div className="mt-4 rounded-lg border border-border bg-card p-3">
        <p className="text-xs text-muted-foreground">Inference endpoint</p>
        <code className="mt-1 block font-mono text-sm break-all">{deployment.endpoint}</code>
      </div>

      <div className="mt-4">
        <DetailList
          rows={[
            { label: 'Capability', value: deployment.capability_id, mono: true },
            { label: 'Model version', value: deployment.model_version_id, mono: true },
            { label: 'Environment', value: deployment.environment },
            { label: 'Created', value: new Date(deployment.created_at).toLocaleString() },
          ]}
        />
      </div>

      {/* Try-it playground */}
      <section className="mt-8 grid gap-6 lg:grid-cols-2">
        <div>
          <h2 className="text-title">Try it</h2>
          <p className="mt-1 text-sm text-muted-foreground">
            Send a JSON payload keyed by the capability's input contract.
          </p>
          <form
            className="mt-3"
            onSubmit={(e) => {
              e.preventDefault()
              predictMutation.mutate()
            }}
          >
            <label htmlFor="pg-inputs" className="sr-only">
              Inputs JSON
            </label>
            <textarea
              id="pg-inputs"
              rows={8}
              spellCheck={false}
              value={inputsText}
              onChange={(e) => setInputsText(e.target.value)}
              className="w-full rounded-md border border-input px-3 py-2 font-mono text-xs focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
            />
            <button
              type="submit"
              disabled={predictMutation.isPending || deployment.status !== 'running'}
              title={
                deployment.status !== 'running'
                  ? 'Deployment must be running to predict'
                  : undefined
              }
              className="mt-2 rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50"
            >
              {predictMutation.isPending ? 'Predicting…' : 'Run prediction'}
            </button>
          </form>
        </div>
        <div>
          <h2 className="text-title">Response</h2>
          <div className="mt-3 rounded-lg border border-border bg-card p-3">
            {result ? (
              <>
                <p className="text-xs text-muted-foreground">
                  Latency: <span className="tabular-nums">{result.latencyMs} ms</span>
                </p>
                <pre className="mt-2 overflow-x-auto text-xs">
                  {JSON.stringify(result.outputs, null, 2)}
                </pre>
              </>
            ) : (
              <p className="text-sm text-muted-foreground">
                Run a prediction to see the shaped output and round-trip latency.
              </p>
            )}
          </div>
        </div>
      </section>

      <MonitoringSection deploymentId={deployment.id} />

      <DriftSection deploymentId={deployment.id} />

      <BatchSection workspaceId={deployment.workspace_id} capabilityId={deployment.capability_id} />

      {/* Prediction history */}
      <section className="mt-8">
        <h2 className="text-title">Prediction history</h2>
        <div className="mt-3">
          <DataTable
            columns={historyColumns}
            rows={historyQuery.data?.data}
            rowKey={(h) => h.id}
            isLoading={historyQuery.isLoading}
            isError={historyQuery.isError}
            emptyTitle="No predictions yet"
            emptyDescription="Served predictions are recorded here with their status and latency."
          />
          <PaginationBar page={historyQuery.data?.page} onPageChange={setHistoryPage} />
        </div>
      </section>
    </div>
  )
}

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, errorMessage } from '../../api/client'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { LineageFlow, FlowNode, TimelineSpine, SpineNode } from '../../components/lifecycle'
import type { SpineState } from '../../components/lifecycle'
import {
  TYPE_LABELS,
  fetchConnector,
  formatInterval,
  hasSyncInFlight,
  isSqlType,
  syncConnector,
} from '../../features/connectors/connector'
import { toast } from '../../stores/toast'
import { ConnectorFormDialog } from './ConnectorFormDialog'
import { PageHeader } from '../../components/layout/PageHeader'
import { Button } from '../../components/ui/button'

export function ConnectorDetailPage() {
  const { connectorId = '' } = useParams()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [editOpen, setEditOpen] = useState(false)
  const [syncOpen, setSyncOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)

  const connectorQuery = useQuery({
    queryKey: ['connector', connectorId],
    queryFn: () => fetchConnector(connectorId),
  })
  const connector = connectorQuery.data

  const syncsQuery = useQuery({
    queryKey: ['connector-syncs', connectorId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/connectors/{id}/syncs', {
        params: { path: { id: connectorId }, query: { page: 1, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load syncs')
      return data
    },
    // Poll while any sync is still moving; stop once all are terminal (trap #4).
    refetchInterval: (query) =>
      query.state.data?.data?.some((s) => !['succeeded', 'failed'].includes(s.status))
        ? 3000
        : false,
  })

  const latest = syncsQuery.data?.data?.[0]
  const syncing = hasSyncInFlight(latest)

  // When a sync reaches a terminal state the connector's target_dataset_id /
  // last_sync fields change — refetch it once so the header catches up.
  const [lastSeenTerminal, setLastSeenTerminal] = useState<string | undefined>()
  if (latest && ['succeeded', 'failed'].includes(latest.status) && latest.id !== lastSeenTerminal) {
    setLastSeenTerminal(latest.id)
    void queryClient.invalidateQueries({ queryKey: ['connector', connectorId] })
  }

  const syncMutation = useMutation({
    mutationFn: () => syncConnector(connectorId),
    onSuccess: () => {
      toast.success('Sync started', 'Pulling in the background.')
      setSyncOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['connector-syncs', connectorId] })
    },
    onError: (err: Error) => {
      setSyncOpen(false)
      toast.error('Sync failed to start', err.message)
    },
  })

  const deleteMutation = useMutation({
    mutationFn: async () => {
      const { error } = await api.DELETE('/api/v1/connectors/{id}', {
        params: { path: { id: connectorId } },
      })
      if (error) throw new Error(errorMessage(error, 'Failed to delete connector'))
    },
    onSuccess: () => {
      toast.success('Connector deleted')
      if (connector) {
        void queryClient.invalidateQueries({ queryKey: ['connectors', connector.workspace_id] })
      }
      navigate('/connectors')
    },
    onError: (err: Error) => {
      setDeleteOpen(false)
      toast.error('Delete failed', err.message)
    },
  })

  if (connectorQuery.isLoading) {
    return <p className="text-muted-foreground text-sm">Loading…</p>
  }
  if (connectorQuery.isError || !connector) {
    return (
      <div role="alert" className="text-destructive text-sm">
        Failed to load connector.
      </div>
    )
  }

  const cfg = connector.config ?? {}
  const sql = isSqlType(connector.type)

  // A failed sync records its error and advances the schedule — surfaced red,
  // but the connector itself is not broken (trap #5).
  const syncSpineState = (status: string): SpineState =>
    status === 'succeeded' ? 'done' : status === 'failed' ? 'fail' : 'active'

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav className="text-muted-foreground text-sm">
            <Link to="/connectors" className="hover:underline">
              Connectors
            </Link>
            <span aria-hidden="true"> / </span>
            <span>{connector.name}</span>
          </nav>
        }
        title={connector.name}
        badge={<StatusBadge status={connector.status} />}
        description={connector.description || undefined}
        actions={
          <>
            <Button disabled={syncing || syncMutation.isPending} onClick={() => setSyncOpen(true)}>
              {syncing ? 'Sync running…' : 'Sync now'}
            </Button>
            <Button variant="outline" onClick={() => setEditOpen(true)}>
              Edit
            </Button>
            <Button
              variant="outline"
              onClick={() => setDeleteOpen(true)}
              className="text-danger-fg"
            >
              Delete
            </Button>
          </>
        }
      />

      <section className="mt-6 grid gap-6 lg:grid-cols-2">
        <dl className="border-border bg-card grid grid-cols-[auto_1fr] gap-x-4 gap-y-3 rounded-lg border p-4 text-sm">
          <dt className="text-muted-foreground">Type</dt>
          <dd>{TYPE_LABELS[connector.type]}</dd>

          {sql ? (
            <>
              <dt className="text-muted-foreground">Host</dt>
              <dd className="font-mono text-xs">
                {cfg.host}
                {cfg.port ? `:${cfg.port}` : ''}
              </dd>
              <dt className="text-muted-foreground">Database</dt>
              <dd className="font-mono text-xs">{cfg.database ?? '—'}</dd>
              <dt className="text-muted-foreground">Source</dt>
              <dd className="font-mono text-xs break-all">
                {cfg.query ? cfg.query : [cfg.schema, cfg.table].filter(Boolean).join('.') || '—'}
              </dd>
            </>
          ) : (
            <>
              <dt className="text-muted-foreground">Endpoint</dt>
              <dd className="font-mono text-xs">{cfg.endpoint ?? '—'}</dd>
              <dt className="text-muted-foreground">Object</dt>
              <dd className="font-mono text-xs break-all">
                {cfg.bucket}/{cfg.object_key}
              </dd>
              {cfg.region ? (
                <>
                  <dt className="text-muted-foreground">Region</dt>
                  <dd>{cfg.region}</dd>
                </>
              ) : null}
            </>
          )}

          <dt className="text-muted-foreground">Credential</dt>
          <dd>{connector.has_secret ? 'Stored' : 'None'}</dd>
        </dl>

        <dl className="border-border bg-card grid grid-cols-[auto_1fr] gap-x-4 gap-y-3 rounded-lg border p-4 text-sm">
          <dt className="text-muted-foreground">Schedule</dt>
          <dd>{connector.enabled ? formatInterval(connector.schedule_interval_seconds) : 'Manual only'}</dd>

          <dt className="text-muted-foreground">Next sync</dt>
          <dd>{connector.next_sync_at ? new Date(connector.next_sync_at).toLocaleString() : '—'}</dd>

          <dt className="text-muted-foreground">Last sync</dt>
          <dd>{connector.last_sync_at ? new Date(connector.last_sync_at).toLocaleString() : 'Never'}</dd>

          <dt className="text-muted-foreground">Dataset</dt>
          <dd>
            {/* target_dataset_id is null until the first successful sync adopts a
                dataset family (trap #7) — no dead link before then. */}
            {connector.target_dataset_id ? (
              <Link
                to={`/datasets/${connector.target_dataset_id}`}
                className="text-primary hover:underline"
              >
                {connector.dataset_name}
              </Link>
            ) : (
              <span className="text-muted-foreground">
                {connector.dataset_name} · created on first sync
              </span>
            )}
          </dd>
        </dl>
      </section>

      <section className="mt-8">
        <h2 className="text-title">Pipeline</h2>
        <div className="border-border bg-card mt-3 rounded-xl border p-4">
          <LineageFlow>
            <FlowNode kind="Configure" title={TYPE_LABELS[connector.type]} meta={connector.has_secret ? 'credential stored' : 'no credential'} />
            <FlowNode
              kind="Sync"
              title={connector.enabled ? 'Scheduled' : 'Manual'}
              meta={connector.last_sync_at ? `last ${new Date(connector.last_sync_at).toLocaleDateString()}` : 'never run'}
            />
            <FlowNode
              kind="Dataset"
              title={connector.dataset_name ?? '—'}
              meta={connector.target_dataset_id ? 'linked' : 'created on first sync'}
              to={connector.target_dataset_id ? `/datasets/${connector.target_dataset_id}` : undefined}
              highlight={!!connector.target_dataset_id}
            />
          </LineageFlow>
        </div>
      </section>

      <section className="mt-8" aria-label="Sync history">
        <h2 className="text-title">Sync runs</h2>
        <div className="mt-4">
          {syncsQuery.isLoading ? (
            <p className="text-muted-foreground text-sm">Loading syncs…</p>
          ) : !syncsQuery.data?.data?.length ? (
            <div className="border-border bg-card text-muted-foreground rounded-lg border p-4 text-sm">
              No syncs yet. Run a sync to pull the source into a dataset version.
            </div>
          ) : (
            <TimelineSpine>
              {syncsQuery.data.data.map((s) => (
                <SpineNode
                  key={s.id}
                  state={syncSpineState(s.status)}
                  time={s.started_at ? new Date(s.started_at).toLocaleString() : undefined}
                  title={
                    <>
                      <StatusBadge status={s.status} />
                      <span className="text-muted-foreground font-normal">{s.trigger}</span>
                      {s.row_count ? (
                        <span className="text-muted-foreground font-normal tabular-nums">
                          {s.row_count.toLocaleString()} rows
                        </span>
                      ) : null}
                      {s.dataset_id && s.dataset_version_id ? (
                        <Link
                          to={`/datasets/${s.dataset_id}`}
                          className="text-primary font-mono text-xs font-normal hover:underline"
                        >
                          {s.dataset_version_id.slice(0, 8)}
                        </Link>
                      ) : null}
                      {s.status === 'failed' && s.error ? (
                        <span className="text-danger-fg font-normal" title={s.error}>
                          {truncate(s.error)}
                        </span>
                      ) : null}
                    </>
                  }
                />
              ))}
            </TimelineSpine>
          )}
        </div>
      </section>

      <ConnectorFormDialog
        open={editOpen}
        onOpenChange={setEditOpen}
        workspaceId={connector.workspace_id}
        connector={connector}
        onSaved={() => {
          void queryClient.invalidateQueries({ queryKey: ['connector', connectorId] })
        }}
      />

      <ConfirmDialog
        open={syncOpen}
        onOpenChange={setSyncOpen}
        title="Sync now?"
        description="Pulls the source and writes a new immutable dataset version. Not destructive, but it does grow the dataset family."
        confirmLabel="Start sync"
        pending={syncMutation.isPending}
        onConfirm={() => syncMutation.mutate()}
      />

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title="Delete this connector?"
        description="The connector and its schedule are removed. Dataset versions it already produced are kept."
        confirmLabel="Delete connector"
        danger
        pending={deleteMutation.isPending}
        onConfirm={() => deleteMutation.mutate()}
      />
    </div>
  )
}

function truncate(s: string, max = 80): string {
  return s.length > max ? `${s.slice(0, max)}…` : s
}

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '../../api/client'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import {
  TYPE_LABELS,
  formatInterval,
  type Connector,
} from '../../features/connectors/connector'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { ConnectorFormDialog } from './ConnectorFormDialog'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'
import { Button } from '../../components/ui/button'

export function ConnectorsPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const workspaceId = useRequiredWorkspace()
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)

  const connectorsQuery = useQuery({
    queryKey: ['connectors', workspaceId, page],
    enabled: !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/connectors', {
        params: { query: { workspace_id: workspaceId, page, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load connectors')
      return data
    },
  })

  const columns: Column<Connector>[] = [
    { key: 'name', header: 'Name', render: (c) => <span className="font-medium">{c.name}</span> },
    { key: 'type', header: 'Type', className: 'text-muted-foreground', render: (c) => TYPE_LABELS[c.type] },
    { key: 'status', header: 'Status', render: (c) => <StatusBadge status={c.status} /> },
    {
      key: 'schedule',
      header: 'Schedule',
      className: 'text-muted-foreground',
      // A disabled connector still accepts manual syncs — "Manual" is not an
      // error state, so it reads gray, not red.
      render: (c) => (c.enabled ? formatInterval(c.schedule_interval_seconds) : 'Manual'),
    },
    {
      key: 'last_sync',
      header: 'Last sync',
      render: (c) =>
        c.last_sync_status ? (
          <span className="flex items-center gap-2">
            <StatusBadge status={c.last_sync_status} />
            {c.last_sync_at ? (
              <span className="text-muted-foreground text-xs">
                {new Date(c.last_sync_at).toLocaleDateString()}
              </span>
            ) : null}
          </span>
        ) : (
          <span className="text-muted-foreground text-xs">Never</span>
        ),
    },
  ]

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select an organization and workspace in the top bar to see connectors." />
    )
  }

  return (
    <div>
      <PageHeader
        title="Connectors"
        description="Pull from a Postgres, MySQL or S3 source into a dataset. Each sync produces a new, immutable dataset version."
        actions={<Button onClick={() => setCreateOpen(true)}>New connector</Button>}
      />

      <div className="mt-6">
        <DataTable
          columns={columns}
          rows={connectorsQuery.data?.data}
          rowKey={(c) => c.id}
          onRowClick={(c) => navigate(`/connectors/${c.id}`)}
          isLoading={connectorsQuery.isLoading}
          isError={connectorsQuery.isError}
          emptyTitle="No connectors yet"
          emptyDescription="Register a source to ingest data into a dataset on a schedule."
        />
        <PaginationBar page={connectorsQuery.data?.page} onPageChange={setPage} />
      </div>

      <ConnectorFormDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        workspaceId={workspaceId}
        onSaved={(saved) => {
          void queryClient.invalidateQueries({ queryKey: ['connectors', workspaceId] })
          navigate(`/connectors/${saved.id}`)
        }}
      />
    </div>
  )
}

import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '../../api/client'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import { formatInterval, type Workflow } from '../../features/workflows/workflow'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'

export function WorkflowsPage() {
  const navigate = useNavigate()
  const workspaceId = useRequiredWorkspace()
  const [page, setPage] = useState(1)

  const workflowsQuery = useQuery({
    queryKey: ['workflows', workspaceId, page],
    enabled: !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/workflows', {
        params: { query: { workspace_id: workspaceId, page, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load workflows')
      return data
    },
  })

  const columns: Column<Workflow>[] = [
    { key: 'name', header: 'Name', render: (w) => <span className="font-medium">{w.name}</span> },
    { key: 'status', header: 'Status', render: (w) => <StatusBadge status={w.status} /> },
    {
      key: 'version',
      header: 'Definition',
      // A workflow whose current version failed validation cannot run until it
      // is re-saved (trap #2) — surface that here, not just on the detail page.
      render: (w) =>
        w.current_version ? (
          <span className="flex items-center gap-2">
            <StatusBadge status={w.current_version.validation_status} />
            <span className="text-muted-foreground text-xs">v{w.current_version.version}</span>
          </span>
        ) : (
          <span className="text-muted-foreground text-xs">—</span>
        ),
    },
    {
      key: 'schedule',
      header: 'Schedule',
      className: 'text-muted-foreground',
      render: (w) => (w.schedule_enabled ? formatInterval(w.schedule_interval_seconds) : 'Manual only'),
    },
    {
      key: 'last_run',
      header: 'Last run',
      className: 'text-muted-foreground',
      render: (w) =>
        w.last_run_at ? new Date(w.last_run_at).toLocaleString() : <span className="text-xs">Never</span>,
    },
  ]

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select an organization and workspace in the top bar to see workflows." />
    )
  }

  return (
    <div>
      <PageHeader
        title="Workflows"
        description="Orchestrate deployed capabilities into a business process — chain a prediction into a condition, an approval, an external action or a transform. The definition is validated when you save it."
        actions={<Button onClick={() => navigate('/workflows/new')}>New workflow</Button>}
      />

      <div className="mt-6">
        <DataTable
          columns={columns}
          rows={workflowsQuery.data?.data}
          rowKey={(w) => w.id}
          onRowClick={(w) => navigate(`/workflows/${w.id}`)}
          isLoading={workflowsQuery.isLoading}
          isError={workflowsQuery.isError}
          emptyTitle="No workflows yet"
          emptyDescription="Build a workflow to run several capabilities together as one business process."
        />
        <PaginationBar page={workflowsQuery.data?.page} onPageChange={setPage} />
      </div>
    </div>
  )
}

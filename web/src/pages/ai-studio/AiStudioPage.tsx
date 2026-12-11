import { useQuery } from '@tanstack/react-query'
import { Sparkles } from 'lucide-react'
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '../../api/client'
import type { components } from '../../api/schema'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import { GENERATIVE_TYPE_LABELS } from '../../features/generative/generative'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { CreateGenerativeWizard } from './CreateGenerativeWizard'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'

type Capability = components['schemas']['Capability']

// AI Studio (P-147): a flat, LLM-first surface for generative capabilities. It
// lists them across every solution in the workspace, so a user never has to
// navigate Solution → Capability. Underneath they still live in a solution
// (governance intact); this is just the outer entry point.
export function AiStudioPage() {
  const navigate = useNavigate()
  const workspaceId = useRequiredWorkspace()
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)

  const listQuery = useQuery({
    queryKey: ['ai-studio-capabilities', workspaceId, page],
    enabled: !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET(
        '/api/v1/workspaces/{workspace_id}/generative-capabilities',
        { params: { path: { workspace_id: workspaceId }, query: { page, page_size: 20 } } },
      )
      if (error || !data) throw new Error('Failed to load generative capabilities')
      return data
    },
  })

  const columns: Column<Capability>[] = [
    {
      key: 'name',
      header: 'Name',
      render: (c) => <span className="font-medium">{c.name}</span>,
    },
    {
      key: 'type',
      header: 'Type',
      className: 'text-muted-foreground',
      render: (c) => GENERATIVE_TYPE_LABELS[c.type] ?? c.type,
    },
    { key: 'status', header: 'Status', render: (c) => <StatusBadge status={c.status} /> },
    {
      key: 'version',
      header: 'Version',
      className: 'text-muted-foreground',
      render: (c) => `v${c.version}`,
    },
  ]

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select an organization and workspace in the top bar to use AI Studio." />
    )
  }

  return (
    <div>
      <PageHeader
        title={
          <span className="flex items-center gap-2">
            <Sparkles className="size-5 text-primary" />
            AI Studio
          </span>
        }
        description="Build LLM-backed capabilities — configure a model, prompt, evaluate, and deploy."
        actions={<Button onClick={() => setCreateOpen(true)}>New capability</Button>}
      />

      <div className="mt-6">
        <DataTable
          columns={columns}
          rows={listQuery.data?.data}
          rowKey={(c) => c.id}
          onRowClick={(c) => navigate(`/ai-studio/capabilities/${c.id}`)}
          isLoading={listQuery.isLoading}
          isError={listQuery.isError}
          emptyTitle="No generative capabilities yet"
          emptyDescription="Create one to start building with an LLM."
        />
        <PaginationBar page={listQuery.data?.page} onPageChange={setPage} />
      </div>

      <CreateGenerativeWizard
        open={createOpen}
        onOpenChange={setCreateOpen}
        workspaceId={workspaceId}
        onCreated={(id) => navigate(`/ai-studio/capabilities/${id}`)}
      />
    </div>
  )
}

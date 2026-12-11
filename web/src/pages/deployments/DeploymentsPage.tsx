import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../../components/ui/dialog'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { toast } from '../../stores/toast'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'

type Deployment = components['schemas']['Deployment']
type DeploymentStatus = components['schemas']['DeploymentStatus']

const STATUSES: DeploymentStatus[] = ['created', 'starting', 'running', 'stopped', 'failed']
const ACTIVE_STATUSES = new Set<DeploymentStatus>(['starting'])

export function DeploymentsPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const workspaceId = useRequiredWorkspace()
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState<DeploymentStatus | ''>('')

  const [createOpen, setCreateOpen] = useState(false)
  const [solutionId, setSolutionId] = useState('')
  const [capabilityId, setCapabilityId] = useState('')
  const [modelVersionId, setModelVersionId] = useState('')

  const deploymentsQuery = useQuery({
    queryKey: ['deployments', workspaceId, page, status],
    enabled: !!workspaceId,
    refetchInterval: (query) =>
      query.state.data?.data?.some((d) => ACTIVE_STATUSES.has(d.status)) ? 3000 : false,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/deployments', {
        params: {
          query: {
            workspace_id: workspaceId,
            page,
            page_size: 20,
            ...(status ? { status } : {}),
          },
        },
      })
      if (error || !data) throw new Error('Failed to load deployments')
      return data
    },
  })

  // Capability picker is cascading: pick a solution, then one of its
  // capabilities — so the user never has to paste a raw UUID.
  const solutionsQuery = useQuery({
    queryKey: ['solutions', workspaceId, 'all'],
    enabled: createOpen && !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/ai-solutions', {
        params: { query: { workspace_id: workspaceId, page: 1, page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load solutions')
      return data.data
    },
  })

  const capabilitiesQuery = useQuery({
    queryKey: ['capabilities', solutionId, 'all'],
    enabled: createOpen && !!solutionId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/ai-solutions/{solution_id}/capabilities', {
        params: { path: { solution_id: solutionId } },
      })
      if (error || !data) throw new Error('Failed to load capabilities')
      return data.data
    },
  })

  // Production models are the only ones deployable; offer them in the picker.
  const modelsQuery = useQuery({
    queryKey: ['models', workspaceId, 'production'],
    enabled: createOpen && !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/models', {
        params: { query: { workspace_id: workspaceId, page: 1, page_size: 100, stage: 'production' } },
      })
      if (error || !data) throw new Error('Failed to load models')
      return data.data
    },
  })

  const createMutation = useMutation({
    mutationFn: async () => {
      if (!capabilityId.trim()) throw new Error('Capability ID is required')
      if (!modelVersionId) throw new Error('Pick a production model version')
      const { data, error } = await api.POST('/api/v1/deployments', {
        body: {
          capability_id: capabilityId.trim(),
          model_version_id: modelVersionId,
          // MVP deploys production only — the deployment service (P-060) still
          // rejects dev/staging at create time; P-080 built the k8s/staging
          // infra those deploys will target, not this app-level gate.
          environment: 'production',
        },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to create deployment'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Deployment created')
      setCreateOpen(false)
      setSolutionId('')
      setCapabilityId('')
      setModelVersionId('')
      void queryClient.invalidateQueries({ queryKey: ['deployments', workspaceId] })
    },
    onError: (err) => toast.error('Create failed', err.message),
  })

  const stopMutation = useMutation({
    mutationFn: async (id: string) => {
      const { data, error } = await api.POST('/api/v1/deployments/{id}/stop', {
        params: { path: { id } },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to stop deployment'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Deployment stopped')
      void queryClient.invalidateQueries({ queryKey: ['deployments', workspaceId] })
    },
    onError: (err) => toast.error('Stop failed', err.message),
  })

  const startMutation = useMutation({
    mutationFn: async (id: string) => {
      const { data, error } = await api.POST('/api/v1/deployments/{id}/start', {
        params: { path: { id } },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to start deployment'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Deployment starting')
      void queryClient.invalidateQueries({ queryKey: ['deployments', workspaceId] })
    },
    onError: (err) => toast.error('Start failed', err.message),
  })

  const columns: Column<Deployment>[] = [
    {
      key: 'capability',
      header: 'Capability',
      render: (d) => <span className="font-mono text-xs">{d.capability_id.slice(0, 8)}</span>,
    },
    { key: 'environment', header: 'Environment', className: 'text-muted-foreground', render: (d) => d.environment },
    { key: 'status', header: 'Status', render: (d) => <StatusBadge status={d.status} /> },
    {
      key: 'endpoint',
      header: 'Endpoint',
      className: 'font-mono text-xs text-muted-foreground',
      render: (d) => d.endpoint,
    },
    {
      key: 'created_at',
      header: 'Created',
      className: 'text-muted-foreground',
      render: (d) => new Date(d.created_at).toLocaleString(),
    },
    {
      key: 'actions',
      header: '',
      render: (d) => (
        <div className="flex justify-end gap-2">
          {d.status === 'running' ? (
            <button
              type="button"
              disabled={stopMutation.isPending}
              onClick={(e) => {
                e.stopPropagation()
                stopMutation.mutate(d.id)
              }}
              className="rounded-md border border-input px-2 py-1 text-xs hover:bg-muted disabled:opacity-50"
            >
              Stop
            </button>
          ) : d.status === 'stopped' || d.status === 'created' || d.status === 'failed' ? (
            <button
              type="button"
              disabled={startMutation.isPending}
              onClick={(e) => {
                e.stopPropagation()
                startMutation.mutate(d.id)
              }}
              className="rounded-md border border-input px-2 py-1 text-xs hover:bg-muted disabled:opacity-50"
            >
              Start
            </button>
          ) : null}
        </div>
      ),
    },
  ]

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select an organization and workspace in the top bar to see deployments." />
    )
  }

  return (
    <div>
      <PageHeader
        title="Deployments"
        description="Each deployment serves one production model version for a capability behind a stable inference endpoint. Open a deployment to test predictions and view history."
        actions={<Button onClick={() => setCreateOpen(true)}>New deployment</Button>}
      />

      <div className="mt-6 flex flex-wrap items-center gap-2">
        <Select
          value={status || 'all'}
          onValueChange={(v) => {
            setStatus(v === 'all' ? '' : (v as DeploymentStatus))
            setPage(1)
          }}
        >
          <SelectTrigger aria-label="Status" size="sm" className="w-40">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">All statuses</SelectItem>
            {STATUSES.map((s) => (
              <SelectItem key={s} value={s}>
                {s}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <div className="mt-3">
        <DataTable
          columns={columns}
          rows={deploymentsQuery.data?.data}
          rowKey={(d) => d.id}
          onRowClick={(d) => navigate(`/deployments/${d.id}`)}
          isLoading={deploymentsQuery.isLoading}
          isError={deploymentsQuery.isError}
          emptyTitle="No deployments yet"
          emptyDescription="Deploy a production model version to a capability to serve real-time predictions."
        />
        <PaginationBar page={deploymentsQuery.data?.page} onPageChange={setPage} />
      </div>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-lg">
            <DialogHeader>
              <DialogTitle>New deployment</DialogTitle>
              <DialogDescription>
                Deploys a production model version for a capability. MVP provisions the production
                environment.
              </DialogDescription>
            </DialogHeader>
            <form
              className="space-y-4"
              onSubmit={(e) => {
                e.preventDefault()
                createMutation.mutate()
              }}
              noValidate
            >
              <div>
                <span className="block text-sm font-medium text-foreground">
                  Solution <span aria-hidden="true">*</span>
                </span>
                <Select
                  value={solutionId}
                  onValueChange={(v) => {
                    setSolutionId(v)
                    setCapabilityId('')
                  }}
                >
                  <SelectTrigger aria-label="Solution" className="mt-2 w-full">
                    <SelectValue placeholder="Select a solution…" />
                  </SelectTrigger>
                  <SelectContent>
                    {(solutionsQuery.data ?? []).map((s) => (
                      <SelectItem key={s.id} value={s.id}>
                        {s.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div>
                <span className="block text-sm font-medium text-foreground">
                  Capability <span aria-hidden="true">*</span>
                </span>
                <Select value={capabilityId} disabled={!solutionId} onValueChange={setCapabilityId}>
                  <SelectTrigger aria-label="Capability" className="mt-2 w-full">
                    <SelectValue placeholder="Select a capability…" />
                  </SelectTrigger>
                  <SelectContent>
                    {(capabilitiesQuery.data ?? []).map((c) => (
                      <SelectItem key={c.id} value={c.id}>
                        {c.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {solutionId && capabilitiesQuery.data?.length === 0 ? (
                  <p className="mt-1 text-xs text-warning-fg">This solution has no capabilities yet.</p>
                ) : null}
              </div>
              <div>
                <span className="block text-sm font-medium text-foreground">
                  Model version <span aria-hidden="true">*</span>
                </span>
                <Select value={modelVersionId} onValueChange={setModelVersionId}>
                  <SelectTrigger aria-label="Model version" className="mt-2 w-full">
                    <SelectValue placeholder="Select a production model…" />
                  </SelectTrigger>
                  <SelectContent>
                    {(modelsQuery.data ?? []).map((m) => (
                      <SelectItem key={m.id} value={m.id}>
                        {m.name} v{m.version}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {modelsQuery.data?.length === 0 ? (
                  <p className="mt-1 text-xs text-warning-fg">
                    No production model versions — publish one to production first.
                  </p>
                ) : null}
              </div>
              <p className="text-xs text-muted-foreground">
                Environment: <span className="font-medium text-foreground">production</span>. MVP
                deploys production only.
              </p>
              <DialogFooter>
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button
                  type="submit"
                  disabled={createMutation.isPending || !capabilityId.trim() || !modelVersionId}
                >
                  {createMutation.isPending ? 'Creating…' : 'Create'}
                </Button>
              </DialogFooter>
            </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}

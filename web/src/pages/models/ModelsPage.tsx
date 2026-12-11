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

type Model = components['schemas']['Model']
type ModelStage = components['schemas']['ModelStage']

const STAGES: ModelStage[] = ['candidate', 'staging', 'production', 'archived']

export function ModelsPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const workspaceId = useRequiredWorkspace()
  const [page, setPage] = useState(1)
  const [stage, setStage] = useState<ModelStage | ''>('')
  const [nameFilter, setNameFilter] = useState('')

  const [registerOpen, setRegisterOpen] = useState(false)
  const [name, setName] = useState('')
  const [experimentId, setExperimentId] = useState('')

  const modelsQuery = useQuery({
    queryKey: ['models', workspaceId, page, stage, nameFilter],
    enabled: !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/models', {
        params: {
          query: {
            workspace_id: workspaceId,
            page,
            page_size: 20,
            ...(stage ? { stage } : {}),
            ...(nameFilter.trim() ? { name: nameFilter.trim() } : {}),
          },
        },
      })
      if (error || !data) throw new Error('Failed to load models')
      return data
    },
  })

  // Only succeeded experiments can be registered as candidate models.
  const experimentsQuery = useQuery({
    queryKey: ['experiments', workspaceId, 'succeeded'],
    enabled: registerOpen && !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/experiments', {
        params: {
          query: { workspace_id: workspaceId, page: 1, page_size: 100, status: 'succeeded' },
        },
      })
      if (error || !data) throw new Error('Failed to load experiments')
      return data.data
    },
  })

  const registerMutation = useMutation({
    mutationFn: async () => {
      if (!name.trim()) throw new Error('Name is required')
      if (!experimentId) throw new Error('Pick a succeeded experiment')
      const { data, error } = await api.POST('/api/v1/models', {
        body: { workspace_id: workspaceId, name: name.trim(), experiment_id: experimentId },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to register model'))
      return data.data
    },
    onSuccess: (model) => {
      toast.success('Candidate model registered', `${model.name} v${model.version}`)
      setRegisterOpen(false)
      setName('')
      setExperimentId('')
      void queryClient.invalidateQueries({ queryKey: ['models', workspaceId] })
    },
    onError: (err) => toast.error('Register failed', err.message),
  })

  const columns: Column<Model>[] = [
    { key: 'name', header: 'Name', render: (m) => <span className="font-medium">{m.name}</span> },
    {
      key: 'version',
      header: 'Version',
      className: 'text-muted-foreground tabular-nums',
      render: (m) => `v${m.version}`,
    },
    { key: 'stage', header: 'Stage', render: (m) => <StatusBadge status={m.stage} /> },
    { key: 'algorithm', header: 'Algorithm', className: 'text-muted-foreground', render: (m) => m.algorithm },
    {
      key: 'created_at',
      header: 'Registered',
      className: 'text-muted-foreground',
      render: (m) => new Date(m.created_at).toLocaleString(),
    },
  ]

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select an organization and workspace in the top bar to see the model registry." />
    )
  }

  return (
    <div>
      <PageHeader
        title="Models"
        description="Registered model versions and their registry stage. Publish promotes a version one stage up; activate binds a production version to a capability."
        actions={<Button onClick={() => setRegisterOpen(true)}>Register candidate</Button>}
      />

      <div className="mt-6 flex flex-wrap items-center gap-2">
        <label className="sr-only" htmlFor="model-name">
          Filter by name
        </label>
        <input
          id="model-name"
          placeholder="Filter by name…"
          value={nameFilter}
          onChange={(e) => {
            setNameFilter(e.target.value)
            setPage(1)
          }}
          className="rounded-md border border-input px-3 py-1.5 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
        />
        <Select
          value={stage || 'all'}
          onValueChange={(v) => {
            setStage(v === 'all' ? '' : (v as ModelStage))
            setPage(1)
          }}
        >
          <SelectTrigger aria-label="Stage" size="sm" className="w-40">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">All stages</SelectItem>
            {STAGES.map((s) => (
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
          rows={modelsQuery.data?.data}
          rowKey={(m) => m.id}
          onRowClick={(m) => navigate(`/models/${m.id}`)}
          isLoading={modelsQuery.isLoading}
          isError={modelsQuery.isError}
          emptyTitle="No models yet"
          emptyDescription="Register a succeeded experiment as a candidate model to start the registry flow."
        />
        <PaginationBar page={modelsQuery.data?.page} onPageChange={setPage} />
      </div>

      <Dialog open={registerOpen} onOpenChange={setRegisterOpen}>
        <DialogContent className="sm:max-w-lg">
            <DialogHeader>
              <DialogTitle>Register candidate model</DialogTitle>
              <DialogDescription>
                Registers a version from a succeeded experiment. Algorithm, feature set version, and
                artifact are pulled from the experiment.
              </DialogDescription>
            </DialogHeader>
            <form
              className="space-y-4"
              onSubmit={(e) => {
                e.preventDefault()
                registerMutation.mutate()
              }}
              noValidate
            >
              <div>
                <label htmlFor="model-reg-name" className="block text-sm font-medium text-foreground">
                  Name <span aria-hidden="true">*</span>
                </label>
                <input
                  id="model-reg-name"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="e.g. churn-classifier"
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                />
                <p className="mt-1 text-xs text-muted-foreground">
                  Version auto-increments per name in this workspace.
                </p>
              </div>
              <div>
                <span className="block text-sm font-medium text-foreground">
                  Experiment <span aria-hidden="true">*</span>
                </span>
                <Select value={experimentId} onValueChange={setExperimentId}>
                  <SelectTrigger aria-label="Experiment" className="mt-2 w-full">
                    <SelectValue placeholder="Select a succeeded experiment…" />
                  </SelectTrigger>
                  <SelectContent>
                    {(experimentsQuery.data ?? []).map((exp) => (
                      <SelectItem key={exp.id} value={exp.id}>
                        {exp.algorithm} — {exp.id.slice(0, 8)} (
                        {new Date(exp.created_at).toLocaleDateString()})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {experimentsQuery.data?.length === 0 ? (
                  <p className="mt-1 text-xs text-warning-fg">
                    No succeeded experiments in this workspace yet.
                  </p>
                ) : null}
              </div>
              <DialogFooter>
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button
                  type="submit"
                  disabled={registerMutation.isPending || !name.trim() || !experimentId}
                >
                  {registerMutation.isPending ? 'Registering…' : 'Register'}
                </Button>
              </DialogFooter>
            </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}

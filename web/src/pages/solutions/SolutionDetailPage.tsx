import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Pencil, Plus } from 'lucide-react'
import { useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { z } from 'zod'
import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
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
import { toast } from '../../stores/toast'
import { PageHeader } from '../../components/layout/PageHeader'

type CapabilityType = components['schemas']['CapabilityType']

const CAPABILITY_TYPES: CapabilityType[] = [
  'classification',
  'regression',
  'forecasting',
  'clustering',
  'recommendation',
  'anomaly_detection',
  'time_series_anomaly',
  // Generative types (P-141): served by an LLM adapter + prompt, not a trained
  // model. Choosing one surfaces the generative authoring UI (P-146) on the
  // capability detail page instead of the training/retraining flow.
  'text_generation',
  'summarization',
  'extraction',
  'embedding',
  // Agent type (P-161): a goal-shaped plan→tool→observe loop over the same
  // pinned adapter. Surfaces the agent authoring UI (config/tools/runs/eval)
  // instead of the training/retraining flow.
  'agent',
]

const settingsSchema = z.object({
  name: z.string().min(1, 'Name is required'),
  description: z.string().optional(),
  business_domain: z.string().optional(),
})
type SettingsForm = z.infer<typeof settingsSchema>

const capCreateSchema = z.object({
  name: z.string().min(1, 'Name is required'),
  description: z.string().optional(),
  type: z.enum([
    'classification',
    'regression',
    'forecasting',
    'clustering',
    'recommendation',
    'anomaly_detection',
    'time_series_anomaly',
    'text_generation',
    'summarization',
    'extraction',
    'embedding',
    'agent',
  ]),
})
type CapCreateForm = z.infer<typeof capCreateSchema>

type LifecycleAction = 'activate' | 'deprecate' | 'archive' | 'revive'

export function SolutionDetailPage() {
  const { solutionId = '' } = useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [capPage, setCapPage] = useState(1)
  const [capCreateOpen, setCapCreateOpen] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)

  const solQuery = useQuery({
    queryKey: ['solution', solutionId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/ai-solutions/{id}', {
        params: { path: { id: solutionId } },
      })
      if (error || !data) throw new Error('Failed to load solution')
      return data.data
    },
  })
  const sol = solQuery.data

  const capsQuery = useQuery({
    queryKey: ['capabilities', solutionId, capPage],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/ai-solutions/{solution_id}/capabilities', {
        params: { path: { solution_id: solutionId }, query: { page: capPage, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load capabilities')
      return data
    },
  })

  const settingsForm = useForm<SettingsForm>({
    resolver: zodResolver(settingsSchema),
    mode: 'onBlur',
    values: sol
      ? { name: sol.name, description: sol.description, business_domain: sol.business_domain }
      : undefined,
  })

  const updateMutation = useMutation({
    mutationFn: async (values: SettingsForm) => {
      const { data, error } = await api.PATCH('/api/v1/ai-solutions/{id}', {
        params: { path: { id: solutionId } },
        body: values,
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to update solution'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Solution updated')
      setSettingsOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['solution', solutionId] })
      void queryClient.invalidateQueries({ queryKey: ['solutions'] })
    },
    onError: (err) => toast.error('Update failed', err.message),
  })

  const lifecyclePaths = {
    activate: '/api/v1/ai-solutions/{id}/activate',
    deprecate: '/api/v1/ai-solutions/{id}/deprecate',
    archive: '/api/v1/ai-solutions/{id}/archive',
    revive: '/api/v1/ai-solutions/{id}/revive',
  } as const

  const lifecycleMutation = useMutation({
    mutationFn: async (action: LifecycleAction) => {
      const { data, error } = await api.POST(lifecyclePaths[action], {
        params: { path: { id: solutionId } },
      })
      if (error || !data) throw new Error(errorMessage(error, `Failed to ${action} solution`))
      return data.data
    },
    onSuccess: (updated) => {
      toast.success(`Solution ${updated.status}`)
      void queryClient.invalidateQueries({ queryKey: ['solution', solutionId] })
      void queryClient.invalidateQueries({ queryKey: ['solutions'] })
    },
    onError: (err) => toast.error('Action failed', err.message),
  })

  const deleteMutation = useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/api/v1/ai-solutions/{id}', {
        params: { path: { id: solutionId } },
      })
      if (error || !response.ok) throw new Error(errorMessage(error, 'Failed to delete solution'))
    },
    onSuccess: () => {
      toast.success('Solution deleted')
      void queryClient.invalidateQueries({ queryKey: ['solutions'] })
      navigate('/solutions')
    },
    onError: (err) => toast.error('Delete failed', err.message),
  })

  const capForm = useForm<CapCreateForm>({ resolver: zodResolver(capCreateSchema), mode: 'onBlur' })

  const capCreateMutation = useMutation({
    mutationFn: async (values: CapCreateForm) => {
      const { data, error } = await api.POST('/api/v1/ai-solutions/{solution_id}/capabilities', {
        params: { path: { solution_id: solutionId } },
        body: values,
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to create capability'))
      return data.data
    },
    onSuccess: (cap) => {
      toast.success('Capability created', cap.name)
      setCapCreateOpen(false)
      capForm.reset()
      void queryClient.invalidateQueries({ queryKey: ['capabilities', solutionId] })
    },
    onError: (err) => toast.error('Create failed', err.message),
  })

  const caps = capsQuery.data?.data ?? []

  if (solQuery.isLoading) return <p className="text-sm text-muted-foreground">Loading solution…</p>
  if (solQuery.isError || !sol) {
    return (
      <div
        role="alert"
        className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
      >
        Failed to load solution.
      </div>
    )
  }

  const lifecycleActions: Array<{ action: LifecycleAction; label: string }> = []
  if (sol.status === 'draft') lifecycleActions.push({ action: 'activate', label: 'Activate' })
  if (sol.status === 'active') lifecycleActions.push({ action: 'deprecate', label: 'Deprecate' })
  if (sol.status === 'deprecated') lifecycleActions.push({ action: 'archive', label: 'Archive' })
  if (sol.status === 'archived') lifecycleActions.push({ action: 'revive', label: 'Revive' })

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav aria-label="Breadcrumb" className="text-sm text-muted-foreground">
            <Link to="/solutions" className="hover:underline">
              Solutions
            </Link>{' '}
            / {sol.name}
          </nav>
        }
        title={sol.name}
        badge={
          <>
            <StatusBadge status={sol.status} />
            {sol.is_default_generative ? (
              <span className="rounded-full bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground">
                System
              </span>
            ) : null}
          </>
        }
        actions={
          sol.is_default_generative ? (
            // The AI Studio system solution is a managed container — it can't be
            // renamed, moved through the lifecycle, or deleted (the backend also
            // enforces this). Point the user at AI Studio instead.
            <Link to="/ai-studio" className="text-sm text-primary hover:underline">
              Open AI Studio →
            </Link>
          ) : (
            <>
              {lifecycleActions.map(({ action, label }) => (
                <Button
                  key={action}
                  variant="outline"
                  disabled={lifecycleMutation.isPending}
                  onClick={() => lifecycleMutation.mutate(action)}
                >
                  {label}
                </Button>
              ))}
              <Button
                variant="outline"
                onClick={() => setDeleteOpen(true)}
                className="border-destructive/30 bg-destructive/10 text-destructive hover:bg-destructive/20 hover:text-destructive"
              >
                Delete
              </Button>
            </>
          )
        }
      />

      <section className="mt-6 overflow-hidden rounded-xl border border-border bg-card shadow-sm">
        <div className="flex items-center justify-between border-b border-border px-5 py-3.5">
          <h2 className="text-title">Details</h2>
          {sol.is_default_generative ? null : (
            <Button
              variant="outline"
              size="sm"
              aria-label="Edit details"
              onClick={() => setSettingsOpen(true)}
            >
              <Pencil /> Edit
            </Button>
          )}
        </div>
        <dl className="divide-y divide-border">
          <div className="grid grid-cols-1 gap-1 px-5 py-4 sm:grid-cols-4 sm:gap-4">
            <dt className="text-sm text-muted-foreground">Name</dt>
            <dd className="text-sm font-medium sm:col-span-3">{sol.name}</dd>
          </div>
          <div className="grid grid-cols-1 gap-1 px-5 py-4 sm:grid-cols-4 sm:gap-4">
            <dt className="text-sm text-muted-foreground">Description</dt>
            <dd className="text-sm whitespace-pre-wrap sm:col-span-3">
              {sol.description || <span className="text-muted-foreground">—</span>}
            </dd>
          </div>
          <div className="grid grid-cols-1 gap-1 px-5 py-4 sm:grid-cols-4 sm:gap-4">
            <dt className="text-sm text-muted-foreground">Business domain</dt>
            <dd className="text-sm sm:col-span-3">
              {sol.business_domain || <span className="text-muted-foreground">—</span>}
            </dd>
          </div>
        </dl>
      </section>

      {/* Edit details dialog */}
      <Dialog open={settingsOpen} onOpenChange={setSettingsOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>Edit solution</DialogTitle>
          </DialogHeader>
          <form
            className="space-y-4"
            onSubmit={settingsForm.handleSubmit((values) => updateMutation.mutate(values))}
            noValidate
          >
            <div>
              <label htmlFor="sol-name" className="block text-sm font-medium text-foreground">
                Name <span aria-hidden="true">*</span>
              </label>
              <input
                id="sol-name"
                className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                {...settingsForm.register('name')}
              />
              {settingsForm.formState.errors.name ? (
                <p role="alert" className="mt-1 text-xs text-destructive">
                  {settingsForm.formState.errors.name.message}
                </p>
              ) : null}
            </div>
            <div>
              <label htmlFor="sol-desc" className="block text-sm font-medium text-foreground">
                Description
              </label>
              <textarea
                id="sol-desc"
                rows={3}
                className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                {...settingsForm.register('description')}
              />
            </div>
            <div>
              <label htmlFor="sol-domain" className="block text-sm font-medium text-foreground">
                Business domain
              </label>
              <input
                id="sol-domain"
                className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                {...settingsForm.register('business_domain')}
              />
            </div>
            <DialogFooter>
              <DialogClose asChild>
                <Button type="button" variant="outline">
                  Cancel
                </Button>
              </DialogClose>
              <Button type="submit" disabled={updateMutation.isPending}>
                {updateMutation.isPending ? 'Saving…' : 'Save changes'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <section className="mt-10">
        <div className="flex items-center justify-between">
          <h2 className="text-title">Capabilities</h2>
          <Button size="sm" onClick={() => setCapCreateOpen(true)}>
            <Plus /> Create capability
          </Button>
        </div>
        <p className="mt-1 text-sm text-muted-foreground">
          The capabilities this solution orchestrates — each carries its own lifecycle.
        </p>
        <div className="mt-4">
          {capsQuery.isLoading ? (
            <p className="text-sm text-muted-foreground">Loading capabilities…</p>
          ) : capsQuery.isError ? (
            <p className="text-sm text-destructive">Failed to load capabilities.</p>
          ) : caps.length === 0 ? (
            <div className="rounded-lg border border-border bg-card p-6 text-center">
              <p className="text-sm font-medium">No capabilities yet</p>
              <p className="mt-1 text-sm text-muted-foreground">
                A capability is a modular, reusable intelligence unit that delivers one specific
                outcome.
              </p>
            </div>
          ) : (
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
              {caps.map((c) => (
                <button
                  key={c.id}
                  type="button"
                  onClick={() => navigate(`/solutions/${solutionId}/capabilities/${c.id}`)}
                  className="group flex flex-col rounded-xl border border-border bg-card p-4 text-left transition-colors hover:border-muted-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                >
                  <div className="flex items-start justify-between gap-2">
                    <span className="font-medium">{c.name}</span>
                    <StatusBadge status={c.status} />
                  </div>
                  <div className="mt-3 flex items-center gap-2 text-xs text-muted-foreground">
                    <code className="rounded bg-muted px-1.5 py-0.5 text-foreground">{c.type}</code>
                    <span>·</span>
                    <span className="tabular-nums">v{c.version}</span>
                  </div>
                </button>
              ))}
              <button
                type="button"
                onClick={() => setCapCreateOpen(true)}
                className="flex min-h-[92px] items-center justify-center gap-2 rounded-xl border border-dashed border-border bg-card/50 p-4 text-sm text-muted-foreground transition-colors hover:border-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
              >
                <Plus className="size-4" /> Add capability
              </button>
            </div>
          )}
          <PaginationBar page={capsQuery.data?.page} onPageChange={setCapPage} />
        </div>
      </section>

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={`Delete solution “${sol.name}”?`}
        description="The solution will be soft-deleted (status → archived). Capabilities under it remain."
        confirmLabel="Delete"
        danger
        pending={deleteMutation.isPending}
        onConfirm={() => deleteMutation.mutate()}
      />

      <Dialog open={capCreateOpen} onOpenChange={setCapCreateOpen}>
        <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Create capability</DialogTitle>
            </DialogHeader>
            <form
              className="space-y-4"
              onSubmit={capForm.handleSubmit((values) => capCreateMutation.mutate(values))}
              noValidate
            >
              <div>
                <label htmlFor="cap-name" className="block text-sm font-medium text-foreground">
                  Name <span aria-hidden="true">*</span>
                </label>
                <input
                  id="cap-name"
                  placeholder="e.g. Predictive Maintenance"
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...capForm.register('name')}
                />
                {capForm.formState.errors.name ? (
                  <p role="alert" className="mt-1 text-xs text-destructive">
                    {capForm.formState.errors.name.message}
                  </p>
                ) : null}
              </div>
              <div>
                <label htmlFor="cap-desc" className="block text-sm font-medium text-foreground">
                  Description
                </label>
                <textarea
                  id="cap-desc"
                  rows={2}
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...capForm.register('description')}
                />
              </div>
              <div>
                <span className="block text-sm font-medium text-foreground">
                  Type <span aria-hidden="true">*</span>
                </span>
                <Controller
                  control={capForm.control}
                  name="type"
                  defaultValue="classification"
                  render={({ field }) => (
                    <Select value={field.value} onValueChange={field.onChange}>
                      <SelectTrigger aria-label="Type" className="mt-2 w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {CAPABILITY_TYPES.map((t) => (
                          <SelectItem key={t} value={t}>
                            {t}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  )}
                />
              </div>
              <DialogFooter>
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button type="submit" disabled={capCreateMutation.isPending}>
                  {capCreateMutation.isPending ? 'Creating…' : 'Create'}
                </Button>
              </DialogFooter>
            </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}

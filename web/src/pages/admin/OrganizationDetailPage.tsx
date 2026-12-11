import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { z } from 'zod'
import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { DataTable, type Column } from '../../components/ui/DataTable'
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
import { usePermission } from '../../features/rbac/usePermission'
import { toast } from '../../stores/toast'
import { PageHeader } from '../../components/layout/PageHeader'

type Workspace = components['schemas']['Workspace']

const slugPattern = /^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$/

const settingsSchema = z.object({
  name: z.string().min(1, 'Name is required'),
})
type SettingsForm = z.infer<typeof settingsSchema>

const wsCreateSchema = z.object({
  name: z.string().min(1, 'Name is required'),
  slug: z
    .string()
    .regex(
      slugPattern,
      'Lowercase letters, digits, and hyphens; 3–64 chars; no leading/trailing hyphen',
    ),
})
type WsCreateForm = z.infer<typeof wsCreateSchema>

type LifecycleAction = 'activate' | 'suspend' | 'reactivate'

export function OrganizationDetailPage() {
  const { orgId = '' } = useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [wsPage, setWsPage] = useState(1)
  const [wsCreateOpen, setWsCreateOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const canManage = usePermission('manage', 'organization', orgId)
  const canDelete = usePermission('delete', 'organization', orgId)

  const orgQuery = useQuery({
    queryKey: ['organization', orgId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/organizations/{id}', {
        params: { path: { id: orgId } },
      })
      if (error || !data) throw new Error('Failed to load organization')
      return data.data
    },
  })
  const org = orgQuery.data

  const workspacesQuery = useQuery({
    queryKey: ['workspaces', orgId, wsPage],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/workspaces', {
        params: { query: { organization_id: orgId, page: wsPage, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load workspaces')
      return data
    },
  })

  const settingsForm = useForm<SettingsForm>({
    resolver: zodResolver(settingsSchema),
    mode: 'onBlur',
    values: org ? { name: org.name } : undefined,
  })

  const updateMutation = useMutation({
    mutationFn: async (values: SettingsForm) => {
      const { data, error } = await api.PATCH('/api/v1/organizations/{id}', {
        params: { path: { id: orgId } },
        body: values,
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to update organization'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Organization updated')
      void queryClient.invalidateQueries({ queryKey: ['organization', orgId] })
      void queryClient.invalidateQueries({ queryKey: ['organizations'] })
    },
    onError: (err) => toast.error('Update failed', err.message),
  })

  const lifecyclePaths = {
    activate: '/api/v1/organizations/{id}/activate',
    suspend: '/api/v1/organizations/{id}/suspend',
    reactivate: '/api/v1/organizations/{id}/reactivate',
  } as const

  const lifecycleMutation = useMutation({
    mutationFn: async (action: LifecycleAction) => {
      const { data, error } = await api.POST(lifecyclePaths[action], {
        params: { path: { id: orgId } },
      })
      if (error || !data) throw new Error(errorMessage(error, `Failed to ${action} organization`))
      return data.data
    },
    onSuccess: (updated) => {
      toast.success(`Organization ${updated.status}`)
      void queryClient.invalidateQueries({ queryKey: ['organization', orgId] })
      void queryClient.invalidateQueries({ queryKey: ['organizations'] })
    },
    onError: (err) => toast.error('Action failed', err.message),
  })

  const deleteMutation = useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/api/v1/organizations/{id}', {
        params: { path: { id: orgId } },
      })
      if (error || !response.ok)
        throw new Error(errorMessage(error, 'Failed to delete organization'))
    },
    onSuccess: () => {
      toast.success('Organization deleted')
      void queryClient.invalidateQueries({ queryKey: ['organizations'] })
      navigate('/administration')
    },
    onError: (err) => toast.error('Delete failed', err.message),
  })

  const wsForm = useForm<WsCreateForm>({ resolver: zodResolver(wsCreateSchema), mode: 'onBlur' })

  const wsCreateMutation = useMutation({
    mutationFn: async (values: WsCreateForm) => {
      const { data, error } = await api.POST('/api/v1/workspaces', {
        body: { organization_id: orgId, ...values },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to create workspace'))
      return data.data
    },
    onSuccess: (ws) => {
      toast.success('Workspace created', ws.name)
      setWsCreateOpen(false)
      wsForm.reset()
      void queryClient.invalidateQueries({ queryKey: ['workspaces', orgId] })
    },
    onError: (err) => toast.error('Create failed', err.message),
  })

  const wsColumns: Column<Workspace>[] = [
    { key: 'name', header: 'Name', render: (w) => <span className="font-medium">{w.name}</span> },
    { key: 'slug', header: 'Slug', render: (w) => <code className="text-xs">{w.slug}</code> },
    { key: 'status', header: 'Status', render: (w) => <StatusBadge status={w.status} /> },
    {
      key: 'created_at',
      header: 'Created',
      className: 'text-muted-foreground',
      render: (w) => new Date(w.created_at).toLocaleDateString(),
    },
  ]

  if (orgQuery.isLoading) {
    return <p className="text-sm text-muted-foreground">Loading organization…</p>
  }
  if (orgQuery.isError || !org) {
    return (
      <div
        role="alert"
        className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
      >
        Failed to load organization.
      </div>
    )
  }

  const lifecycleActions: Array<{ action: LifecycleAction; label: string }> = []
  if (org.status === 'provisioned') lifecycleActions.push({ action: 'activate', label: 'Activate' })
  if (org.status === 'active') lifecycleActions.push({ action: 'suspend', label: 'Suspend' })
  if (org.status === 'suspended')
    lifecycleActions.push({ action: 'reactivate', label: 'Reactivate' })

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav aria-label="Breadcrumb" className="text-sm text-muted-foreground">
            <Link to="/administration" className="hover:underline">
              Organizations
            </Link>{' '}
            / {org.name}
          </nav>
        }
        title={org.name}
        badge={<StatusBadge status={org.status} />}
        actions={
          <>
            {canManage.data
              ? lifecycleActions.map(({ action, label }) => (
                  <Button
                    key={action}
                    variant="outline"
                    disabled={lifecycleMutation.isPending}
                    onClick={() => lifecycleMutation.mutate(action)}
                  >
                    {label}
                  </Button>
                ))
              : null}
            {canDelete.data ? (
              <Button
                variant="outline"
                onClick={() => setDeleteOpen(true)}
                className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
              >
                Delete
              </Button>
            ) : null}
          </>
        }
      />

      <section className="mt-8 max-w-lg">
        <h2 className="text-title">Settings</h2>
        <form
          className="mt-3 space-y-4 rounded-lg border border-border bg-card p-4"
          onSubmit={settingsForm.handleSubmit((values) => updateMutation.mutate(values))}
          noValidate
        >
          <div>
            <label htmlFor="org-name" className="block text-sm font-medium text-foreground">
              Name <span aria-hidden="true">*</span>
            </label>
            <input
              id="org-name"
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
            <span className="block text-sm font-medium text-foreground">Slug</span>
            <p className="mt-1 font-mono text-sm text-muted-foreground">{org.slug}</p>
          </div>
          <button
            type="submit"
            disabled={updateMutation.isPending}
            className="rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50"
          >
            {updateMutation.isPending ? 'Saving…' : 'Save changes'}
          </button>
        </form>
      </section>

      <section className="mt-8">
        <div className="flex items-center justify-between">
          <h2 className="text-title">Workspaces</h2>
          <Button size="sm" onClick={() => setWsCreateOpen(true)}>
            Create workspace
          </Button>
        </div>
        <div className="mt-3">
          <DataTable
            columns={wsColumns}
            rows={workspacesQuery.data?.data}
            rowKey={(w) => w.id}
            onRowClick={(w) => navigate(`/administration/workspaces/${w.id}`)}
            isLoading={workspacesQuery.isLoading}
            isError={workspacesQuery.isError}
            emptyTitle="No workspaces yet"
            emptyDescription="A workspace is the collaboration boundary where solutions, datasets, and models live."
          />
          <PaginationBar page={workspacesQuery.data?.page} onPageChange={setWsPage} />
        </div>
      </section>

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={`Delete organization “${org.name}”?`}
        description="The organization and access to its workspaces will be removed. This is a soft delete performed by the API."
        confirmLabel="Delete"
        danger
        pending={deleteMutation.isPending}
        onConfirm={() => deleteMutation.mutate()}
      />

      <Dialog open={wsCreateOpen} onOpenChange={setWsCreateOpen}>
        <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Create workspace</DialogTitle>
            </DialogHeader>
            <form
              className="space-y-4"
              onSubmit={wsForm.handleSubmit((values) => wsCreateMutation.mutate(values))}
              noValidate
            >
              <div>
                <label htmlFor="ws-name" className="block text-sm font-medium text-foreground">
                  Name <span aria-hidden="true">*</span>
                </label>
                <input
                  id="ws-name"
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...wsForm.register('name')}
                />
                {wsForm.formState.errors.name ? (
                  <p role="alert" className="mt-1 text-xs text-destructive">
                    {wsForm.formState.errors.name.message}
                  </p>
                ) : null}
              </div>
              <div>
                <label htmlFor="ws-slug" className="block text-sm font-medium text-foreground">
                  Slug <span aria-hidden="true">*</span>
                </label>
                <input
                  id="ws-slug"
                  placeholder="e.g. data-team"
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 font-mono text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...wsForm.register('slug')}
                />
                {wsForm.formState.errors.slug ? (
                  <p role="alert" className="mt-1 text-xs text-destructive">
                    {wsForm.formState.errors.slug.message}
                  </p>
                ) : null}
              </div>
              <DialogFooter>
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button type="submit" disabled={wsCreateMutation.isPending}>
                  {wsCreateMutation.isPending ? 'Creating…' : 'Create'}
                </Button>
              </DialogFooter>
            </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}

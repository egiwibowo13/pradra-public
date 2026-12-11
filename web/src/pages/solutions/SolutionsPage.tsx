import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useNavigate } from 'react-router-dom'
import { z } from 'zod'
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
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../../components/ui/dialog'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { SampleBadge } from '../../components/onboarding/SampleBadge'
import { PageHeader } from '../../components/layout/PageHeader'

type Solution = components['schemas']['Solution']

const createSchema = z.object({
  name: z.string().min(1, 'Name is required'),
  description: z.string().optional(),
  business_domain: z.string().optional(),
})
type CreateForm = z.infer<typeof createSchema>

export function SolutionsPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const workspaceId = useRequiredWorkspace()
  const { workspaceName } = useContextStore()
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)

  const { data, isLoading, isError } = useQuery({
    queryKey: ['solutions', workspaceId, page],
    enabled: !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/ai-solutions', {
        params: { query: { workspace_id: workspaceId, page, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load solutions')
      return data
    },
  })

  const form = useForm<CreateForm>({ resolver: zodResolver(createSchema), mode: 'onBlur' })

  const createMutation = useMutation({
    mutationFn: async (values: CreateForm) => {
      const { data, error } = await api.POST('/api/v1/ai-solutions', {
        body: { workspace_id: workspaceId, ...values },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to create solution'))
      return data.data
    },
    onSuccess: (sol) => {
      toast.success('Solution created', sol.name)
      setCreateOpen(false)
      form.reset()
      void queryClient.invalidateQueries({ queryKey: ['solutions', workspaceId] })
    },
    onError: (err) => toast.error('Create failed', err.message),
  })

  const columns: Column<Solution>[] = [
    {
      key: 'name',
      header: 'Name',
      render: (s) => (
        <span className="flex items-center gap-2">
          <span className="font-medium">{s.name}</span>
          {s.is_default_generative ? (
            <span className="rounded-full bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground">
              System
            </span>
          ) : null}
          {s.is_sample ? <SampleBadge /> : null}
        </span>
      ),
    },
    { key: 'domain', header: 'Domain', render: (s) => s.business_domain ?? '—' },
    { key: 'status', header: 'Status', render: (s) => <StatusBadge status={s.status} /> },
    { key: 'version', header: 'Version', className: 'text-muted-foreground', render: (s) => `v${s.version}` },
    {
      key: 'updated_at',
      header: 'Updated',
      className: 'text-muted-foreground',
      render: (s) => new Date(s.updated_at).toLocaleDateString(),
    },
  ]

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select an organization and workspace in the top bar to browse solutions." />
    )
  }

  return (
    <div>
      <PageHeader
        title="Solutions"
        description={workspaceName ? `Workspace: ${workspaceName}` : undefined}
        actions={<Button onClick={() => setCreateOpen(true)}>Create solution</Button>}
      />

      <div className="mt-6">
        <DataTable
          columns={columns}
          rows={data?.data}
          rowKey={(s) => s.id}
          onRowClick={(s) => navigate(`/solutions/${s.id}`)}
          isLoading={isLoading}
          isError={isError}
          emptyTitle="No AI Solutions yet"
          emptyDescription="An AI Solution captures a business problem that is solved through one or more capabilities."
        />
        <PaginationBar page={data?.page} onPageChange={setPage} />
      </div>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Create AI Solution</DialogTitle>
            </DialogHeader>
            <form
              className="space-y-4"
              onSubmit={form.handleSubmit((values) => createMutation.mutate(values))}
              noValidate
            >
              <div>
                <label htmlFor="sol-name" className="block text-sm font-medium text-foreground">
                  Name <span aria-hidden="true">*</span>
                </label>
                <input
                  id="sol-name"
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...form.register('name')}
                />
                {form.formState.errors.name ? (
                  <p role="alert" className="mt-1 text-xs text-destructive">
                    {form.formState.errors.name.message}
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
                  {...form.register('description')}
                />
              </div>
              <div>
                <label htmlFor="sol-domain" className="block text-sm font-medium text-foreground">
                  Business domain
                </label>
                <input
                  id="sol-domain"
                  placeholder="e.g. Manufacturing"
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...form.register('business_domain')}
                />
              </div>
              <DialogFooter>
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button type="submit" disabled={createMutation.isPending}>
                  {createMutation.isPending ? 'Creating…' : 'Create'}
                </Button>
              </DialogFooter>
            </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}

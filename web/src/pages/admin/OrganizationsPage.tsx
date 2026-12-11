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
import { usePermission } from '../../features/rbac/usePermission'
import { countTotal, getPlatformOverview } from '../../features/platform-admin/platformAdmin'
import { toast } from '../../stores/toast'
import { PageHeader } from '../../components/layout/PageHeader'

type Organization = components['schemas']['Organization']

const slugPattern = /^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$/

const createSchema = z.object({
  name: z.string().min(1, 'Name is required'),
  slug: z
    .string()
    .regex(
      slugPattern,
      'Lowercase letters, digits, and hyphens; 3–64 chars; no leading/trailing hyphen',
    ),
})

type CreateForm = z.infer<typeof createSchema>

export function OrganizationsPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const canCreate = usePermission('create', 'organization')
  // A platform_admin holds platform-wide read:organization; use it to decide
  // whether to list EVERY org (/organizations) or just the caller's own
  // (/me/organizations). isPlatformAdmin stays undefined until the check
  // resolves so we don't flash the wrong list.
  const canReadAll = usePermission('read', 'organization')
  const isPlatformAdmin = canReadAll.data === true

  const { data, isLoading, isError } = useQuery({
    queryKey: ['organizations', page, isPlatformAdmin],
    enabled: canReadAll.isSuccess,
    queryFn: async () => {
      // Platform admins see all tenants; everyone else sees only the orgs they
      // hold a role in (org_admin on their own org, P-109) — the plain list
      // requires the platform-wide read:organization permission they lack.
      if (isPlatformAdmin) {
        const { data, error } = await api.GET('/api/v1/organizations', {
          params: { query: { page, page_size: 20 } },
        })
        if (error || !data) throw new Error('Failed to load organizations')
        return data
      }
      const { data, error } = await api.GET('/api/v1/me/organizations', {
        params: { query: { page, page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load organizations')
      return data
    },
  })

  const overview = useQuery({
    queryKey: ['platform-overview'],
    enabled: isPlatformAdmin,
    queryFn: getPlatformOverview,
  })

  const {
    register,
    handleSubmit,
    reset,
    formState: { errors, isSubmitting },
  } = useForm<CreateForm>({ resolver: zodResolver(createSchema), mode: 'onBlur' })

  const createMutation = useMutation({
    mutationFn: async (values: CreateForm) => {
      const { data, error } = await api.POST('/api/v1/organizations', { body: values })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to create organization'))
      return data.data
    },
    onSuccess: (org) => {
      toast.success('Organization created', org.name)
      setCreateOpen(false)
      reset()
      void queryClient.invalidateQueries({ queryKey: ['organizations'] })
    },
    onError: (err) => toast.error('Create failed', err.message),
  })

  const columns: Column<Organization>[] = [
    { key: 'name', header: 'Name', render: (o) => <span className="font-medium">{o.name}</span> },
    { key: 'slug', header: 'Slug', render: (o) => <code className="text-xs">{o.slug}</code> },
    { key: 'status', header: 'Status', render: (o) => <StatusBadge status={o.status} /> },
    {
      key: 'created_at',
      header: 'Created',
      className: 'text-muted-foreground',
      render: (o) => new Date(o.created_at).toLocaleDateString(),
    },
  ]

  const ov = overview.data

  return (
    <div>
      <PageHeader
        title="Organizations"
        description="Top-level tenants. An organization owns its workspaces, members and quotas."
        actions={
          <>
            {isPlatformAdmin ? (
              <Button variant="outline" onClick={() => navigate('/administration/users')}>
                Manage users
              </Button>
            ) : null}
            {canCreate.data ? (
              <Button onClick={() => setCreateOpen(true)}>Create organization</Button>
            ) : null}
          </>
        }
      />

      {ov?.orgs ? (
        <div className="mt-6 grid gap-3 sm:grid-cols-3">
          <OverviewCard title="Organizations" counts={ov.orgs} />
          <OverviewCard title="Users" counts={ov.users ?? {}} />
          <div className="border-border bg-card rounded-lg border p-4">
            <p className="text-muted-foreground text-xs font-semibold tracking-wider uppercase">
              Subscriptions
            </p>
            <div className="mt-2 space-y-1">
              {(ov.subscriptions ?? []).length === 0 ? (
                <p className="text-muted-foreground text-sm">No plans</p>
              ) : (
                (ov.subscriptions ?? []).map((s) => (
                  <div key={s.code} className="flex justify-between text-sm">
                    <span>{s.name}</span>
                    <span className="font-medium tabular-nums">{s.count}</span>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>
      ) : null}

      <div className="mt-6">
        <DataTable
          columns={columns}
          rows={data?.data}
          rowKey={(o) => o.id}
          onRowClick={(o) => navigate(`/administration/organizations/${o.id}`)}
          isLoading={isLoading}
          isError={isError}
          emptyTitle="No organizations yet"
          emptyDescription="An organization is the tenant root that owns workspaces and resources."
        />
        <PaginationBar page={data?.page} onPageChange={setPage} />
      </div>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Create organization</DialogTitle>
            </DialogHeader>
            <form
              className="space-y-4"
              onSubmit={handleSubmit((values) => createMutation.mutate(values))}
              noValidate
            >
              <div>
                <label htmlFor="org-name" className="block text-sm font-medium text-foreground">
                  Name <span aria-hidden="true">*</span>
                </label>
                <input
                  id="org-name"
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...register('name')}
                />
                {errors.name ? (
                  <p role="alert" className="mt-1 text-xs text-destructive">
                    {errors.name.message}
                  </p>
                ) : null}
              </div>
              <div>
                <label htmlFor="org-slug" className="block text-sm font-medium text-foreground">
                  Slug <span aria-hidden="true">*</span>
                </label>
                <input
                  id="org-slug"
                  placeholder="e.g. acme-corp"
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 font-mono text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...register('slug')}
                />
                {errors.slug ? (
                  <p role="alert" className="mt-1 text-xs text-destructive">
                    {errors.slug.message}
                  </p>
                ) : null}
              </div>
              <DialogFooter>
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button type="submit" disabled={isSubmitting || createMutation.isPending}>
                  {createMutation.isPending ? 'Creating…' : 'Create'}
                </Button>
              </DialogFooter>
            </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}

function OverviewCard({ title, counts }: { title: string; counts: Record<string, number> }) {
  const entries = Object.entries(counts)
  const total = countTotal(counts)
  return (
    <div className="border-border bg-card rounded-lg border p-4">
      <p className="text-muted-foreground text-xs font-semibold tracking-wider uppercase">
        {title}
      </p>
      <p className="mt-1 text-2xl font-semibold tabular-nums">{total}</p>
      <div className="mt-2 space-y-1">
        {entries.length === 0 ? (
          <p className="text-muted-foreground text-sm">—</p>
        ) : (
          entries.map(([status, n]) => (
            <div key={status} className="flex items-center justify-between text-sm">
              <StatusBadge status={status} />
              <span className="font-medium tabular-nums">{n}</span>
            </div>
          ))
        )}
      </div>
    </div>
  )
}

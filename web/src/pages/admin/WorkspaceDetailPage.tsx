import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { z } from 'zod'
import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { DataTable, type Column } from '../../components/ui/DataTable'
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
import { toast } from '../../stores/toast'
import { PageHeader } from '../../components/layout/PageHeader'

type Member = components['schemas']['WorkspaceMember']
type Role = components['schemas']['Role']

const addMemberSchema = z.object({
  user_id: z.string().uuid('Enter a valid user id (UUID)'),
  role_id: z.string().optional(),
})
type AddMemberForm = z.infer<typeof addMemberSchema>

export function WorkspaceDetailPage() {
  const { wsId = '' } = useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [addOpen, setAddOpen] = useState(false)
  const [removeTarget, setRemoveTarget] = useState<Member | null>(null)
  const [assignTarget, setAssignTarget] = useState<Member | null>(null)
  const [assignRoleID, setAssignRoleID] = useState('')
  const [archiveAction, setArchiveAction] = useState<'archive' | 'restore' | null>(null)
  const [deleteOpen, setDeleteOpen] = useState(false)

  const wsQuery = useQuery({
    queryKey: ['workspace', wsId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/workspaces/{id}', {
        params: { path: { id: wsId } },
      })
      if (error || !data) throw new Error('Failed to load workspace')
      return data.data
    },
  })
  const ws = wsQuery.data

  const membersQuery = useQuery({
    queryKey: ['workspace-members', wsId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/workspaces/{id}/members', {
        params: { path: { id: wsId } },
      })
      if (error || !data) throw new Error('Failed to load members')
      return data.data
    },
  })

  const rolesQuery = useQuery({
    queryKey: ['roles'],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/roles')
      if (error || !data) throw new Error('Failed to load roles')
      return data.data
    },
  })
  const roles = rolesQuery.data ?? []
  const roleName = (id?: string) => roles.find((r) => r.id === id)?.name ?? id ?? '—'

  const addForm = useForm<AddMemberForm>({
    resolver: zodResolver(addMemberSchema),
    mode: 'onBlur',
  })

  const addMutation = useMutation({
    mutationFn: async (values: AddMemberForm) => {
      const { data, error } = await api.POST('/api/v1/workspaces/{id}/members', {
        params: { path: { id: wsId } },
        body: { user_id: values.user_id, ...(values.role_id ? { role_id: values.role_id } : {}) },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to add member'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Member added')
      setAddOpen(false)
      addForm.reset()
      void queryClient.invalidateQueries({ queryKey: ['workspace-members', wsId] })
    },
    onError: (err) => toast.error('Add member failed', err.message),
  })

  const removeMutation = useMutation({
    mutationFn: async (member: Member) => {
      const { error, response } = await api.DELETE('/api/v1/workspaces/{id}/members/{userID}', {
        params: { path: { id: wsId, userID: member.user_id } },
      })
      if (error || !response.ok) throw new Error(errorMessage(error, 'Failed to remove member'))
    },
    onSuccess: () => {
      toast.success('Member removed')
      setRemoveTarget(null)
      void queryClient.invalidateQueries({ queryKey: ['workspace-members', wsId] })
    },
    onError: (err) => toast.error('Remove failed', err.message),
  })

  const assignMutation = useMutation({
    mutationFn: async ({ member, role }: { member: Member; role: Role }) => {
      const scope =
        role.scope === 'platform'
          ? { scope_type: role.scope }
          : {
              scope_type: role.scope,
              scope_id: role.scope === 'organization' ? ws?.organization_id : wsId,
            }
      const { error, response } = await api.POST('/api/v1/users/{userID}/roles', {
        params: { path: { userID: member.user_id } },
        body: { role_id: role.id, ...scope },
      })
      if (error || !response.ok) throw new Error(errorMessage(error, 'Failed to assign role'))
    },
    onSuccess: () => {
      toast.success('Role assigned')
      setAssignTarget(null)
      setAssignRoleID('')
    },
    onError: (err) => toast.error('Assign role failed', err.message),
  })

  const lifecycleMutation = useMutation({
    mutationFn: async (action: 'archive' | 'restore') => {
      const paths = {
        archive: '/api/v1/workspaces/{id}/archive',
        restore: '/api/v1/workspaces/{id}/restore',
      } as const
      const { data, error } = await api.POST(paths[action], { params: { path: { id: wsId } } })
      if (error || !data) throw new Error(errorMessage(error, `Failed to ${action} workspace`))
      return data.data
    },
    onSuccess: (updated) => {
      toast.success(`Workspace ${updated.status}`)
      setArchiveAction(null)
      void queryClient.invalidateQueries({ queryKey: ['workspace', wsId] })
      void queryClient.invalidateQueries({ queryKey: ['workspaces'] })
    },
    onError: (err) => toast.error('Action failed', err.message),
  })

  const deleteMutation = useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/api/v1/workspaces/{id}', {
        params: { path: { id: wsId } },
      })
      if (error || !response.ok) throw new Error(errorMessage(error, 'Failed to delete workspace'))
    },
    onSuccess: () => {
      toast.success('Workspace deleted')
      void queryClient.invalidateQueries({ queryKey: ['workspaces'] })
      navigate(ws ? `/administration/organizations/${ws.organization_id}` : '/administration')
    },
    onError: (err) => toast.error('Delete failed', err.message),
  })

  const memberColumns: Column<Member>[] = [
    {
      key: 'user_id',
      header: 'User',
      render: (m) => <code className="text-xs">{m.user_id}</code>,
    },
    { key: 'role', header: 'Member role', render: (m) => roleName(m.role_id) },
    { key: 'status', header: 'Status', render: (m) => <StatusBadge status={m.status} /> },
    {
      key: 'created_at',
      header: 'Added',
      className: 'text-muted-foreground',
      render: (m) => new Date(m.created_at).toLocaleDateString(),
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (m) => (
        <span className="flex justify-end gap-3">
          <button
            type="button"
            onClick={() => {
              setAssignTarget(m)
              setAssignRoleID('')
            }}
            className="text-xs font-medium text-primary hover:underline"
          >
            Assign role
          </button>
          <button
            type="button"
            onClick={() => setRemoveTarget(m)}
            className="text-xs font-medium text-destructive hover:underline"
          >
            Remove
          </button>
        </span>
      ),
    },
  ]

  if (wsQuery.isLoading) {
    return <p className="text-sm text-muted-foreground">Loading workspace…</p>
  }
  if (wsQuery.isError || !ws) {
    return (
      <div
        role="alert"
        className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
      >
        Failed to load workspace.
      </div>
    )
  }

  const selectedRole = roles.find((r) => r.id === assignRoleID)

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav aria-label="Breadcrumb" className="text-sm text-muted-foreground">
            <Link to="/administration" className="hover:underline">
              Organizations
            </Link>{' '}
            /{' '}
            <Link
              to={`/administration/organizations/${ws.organization_id}`}
              className="hover:underline"
            >
              Organization
            </Link>{' '}
            / {ws.name}
          </nav>
        }
        title={ws.name}
        badge={
          <>
            <StatusBadge status={ws.status} />
            <code className="text-xs text-muted-foreground">{ws.slug}</code>
          </>
        }
        actions={
          <>
            {ws.status === 'active' ? (
              <Button variant="outline" onClick={() => setArchiveAction('archive')}>
                Archive
              </Button>
            ) : null}
            {ws.status === 'archived' ? (
              <Button variant="outline" onClick={() => setArchiveAction('restore')}>
                Restore
              </Button>
            ) : null}
            <Button
              variant="outline"
              onClick={() => setDeleteOpen(true)}
              className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
            >
              Delete
            </Button>
          </>
        }
      />

      <section className="mt-8">
        <div className="flex items-center justify-between">
          <h2 className="text-title">Members</h2>
          <Button size="sm" onClick={() => setAddOpen(true)}>
            Add member
          </Button>
        </div>
        <div className="mt-3">
          <DataTable
            columns={memberColumns}
            rows={membersQuery.data}
            rowKey={(m) => m.id}
            isLoading={membersQuery.isLoading}
            isError={membersQuery.isError}
            emptyTitle="No members yet"
            emptyDescription="Add users to give them access to this workspace."
          />
        </div>
      </section>

      {/* Add member dialog */}
      <Dialog open={addOpen} onOpenChange={setAddOpen}>
        <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Add member</DialogTitle>
            </DialogHeader>
            <form
              className="space-y-4"
              onSubmit={addForm.handleSubmit((values) => addMutation.mutate(values))}
              noValidate
            >
              <div>
                <label
                  htmlFor="member-user-id"
                  className="block text-sm font-medium text-foreground"
                >
                  User ID <span aria-hidden="true">*</span>
                </label>
                <input
                  id="member-user-id"
                  placeholder="UUID of an existing user"
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 font-mono text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  {...addForm.register('user_id')}
                />
                {addForm.formState.errors.user_id ? (
                  <p role="alert" className="mt-1 text-xs text-destructive">
                    {addForm.formState.errors.user_id.message}
                  </p>
                ) : null}
              </div>
              <div>
                <span className="block text-sm font-medium text-foreground">Member role</span>
                <Controller
                  control={addForm.control}
                  name="role_id"
                  defaultValue=""
                  render={({ field }) => (
                    <Select
                      value={field.value || 'none'}
                      onValueChange={(v) => field.onChange(v === 'none' ? '' : v)}
                    >
                      <SelectTrigger aria-label="Member role" className="mt-2 w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="none">No role</SelectItem>
                        {roles
                          .filter((r) => r.scope === 'workspace')
                          .map((r) => (
                            <SelectItem key={r.id} value={r.id}>
                              {r.name}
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
                <Button type="submit" disabled={addMutation.isPending}>
                  {addMutation.isPending ? 'Adding…' : 'Add member'}
                </Button>
              </DialogFooter>
            </form>
        </DialogContent>
      </Dialog>

      {/* Assign role dialog */}
      <Dialog
        open={assignTarget !== null}
        onOpenChange={(open) => {
          if (!open) setAssignTarget(null)
        }}
      >
        <DialogContent className="sm:max-w-md">
            <DialogHeader>
              <DialogTitle>Assign role</DialogTitle>
              <DialogDescription>
                Grants an RBAC role to user <code className="text-xs">{assignTarget?.user_id}</code>.
                Organization and workspace roles are scoped to this workspace's context.
              </DialogDescription>
            </DialogHeader>
            <div>
              <span className="block text-sm font-medium text-foreground">
                Role <span aria-hidden="true">*</span>
              </span>
              <Select value={assignRoleID} onValueChange={setAssignRoleID}>
                <SelectTrigger aria-label="Role" className="mt-2 w-full">
                  <SelectValue placeholder="Select a role…" />
                </SelectTrigger>
                <SelectContent>
                  {roles.map((r) => (
                    <SelectItem key={r.id} value={r.id}>
                      {r.name} ({r.scope})
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <DialogFooter>
              <DialogClose asChild>
                <Button type="button" variant="outline">
                  Cancel
                </Button>
              </DialogClose>
              <Button
                disabled={!selectedRole || assignMutation.isPending}
                onClick={() => {
                  if (assignTarget && selectedRole) {
                    assignMutation.mutate({ member: assignTarget, role: selectedRole })
                  }
                }}
              >
                {assignMutation.isPending ? 'Assigning…' : 'Assign'}
              </Button>
            </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={removeTarget !== null}
        onOpenChange={(open) => {
          if (!open) setRemoveTarget(null)
        }}
        title="Remove member?"
        description={`User ${removeTarget?.user_id ?? ''} will lose access to this workspace.`}
        confirmLabel="Remove"
        danger
        pending={removeMutation.isPending}
        onConfirm={() => removeTarget && removeMutation.mutate(removeTarget)}
      />

      <ConfirmDialog
        open={archiveAction !== null}
        onOpenChange={(open) => {
          if (!open) setArchiveAction(null)
        }}
        title={archiveAction === 'archive' ? 'Archive workspace?' : 'Restore workspace?'}
        description={
          archiveAction === 'archive'
            ? 'The workspace becomes read-only until restored.'
            : 'The workspace becomes active again.'
        }
        confirmLabel={archiveAction === 'archive' ? 'Archive' : 'Restore'}
        pending={lifecycleMutation.isPending}
        onConfirm={() => archiveAction && lifecycleMutation.mutate(archiveAction)}
      />

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={`Delete workspace “${ws.name}”?`}
        description="Members lose access and the workspace is soft-deleted by the API."
        confirmLabel="Delete"
        danger
        pending={deleteMutation.isPending}
        onConfirm={() => deleteMutation.mutate()}
      />
    </div>
  )
}

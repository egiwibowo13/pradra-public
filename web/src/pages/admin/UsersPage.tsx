import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import {
  deactivateUser,
  listUsers,
  reactivateUser,
  suspendUser,
  type User,
  type UserStatus,
  type UserType,
} from '../../features/platform-admin/platformAdmin'
import { toast } from '../../stores/toast'
import { PageHeader } from '../../components/layout/PageHeader'

const STATUS_FILTERS = ['', 'active', 'suspended', 'deactivated'] as const
const TYPE_FILTERS = ['', 'standard', 'service', 'admin'] as const

type PendingAction = { user: User; action: 'suspend' | 'deactivate' | 'reactivate' } | null

export function UsersPage() {
  const queryClient = useQueryClient()
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState<UserStatus | ''>('')
  const [type, setType] = useState<UserType | ''>('')
  const [q, setQ] = useState('')
  const [pending, setPending] = useState<PendingAction>(null)

  const { data, isLoading, isError } = useQuery({
    queryKey: ['admin-users', page, status, type, q],
    queryFn: () => listUsers({ page, pageSize: 20, status, type, q }),
  })

  const mutation = useMutation({
    mutationFn: ({ user, action }: NonNullable<PendingAction>) => {
      if (action === 'suspend') return suspendUser(user.id)
      if (action === 'deactivate') return deactivateUser(user.id)
      return reactivateUser(user.id)
    },
    onSuccess: (u, vars) => {
      toast.success(`User ${vars.action}d`, u.email)
      setPending(null)
      void queryClient.invalidateQueries({ queryKey: ['admin-users'] })
      void queryClient.invalidateQueries({ queryKey: ['platform-overview'] })
    },
    onError: (err) => toast.error('Action failed', err.message),
  })

  const columns: Column<User>[] = [
    {
      key: 'email',
      header: 'Email',
      render: (u) => (
        <div>
          <div className="font-medium">{u.email}</div>
          {u.display_name && u.display_name !== u.email ? (
            <div className="text-muted-foreground text-xs">{u.display_name}</div>
          ) : null}
        </div>
      ),
    },
    { key: 'type', header: 'Type', className: 'text-muted-foreground', render: (u) => u.type },
    { key: 'status', header: 'Status', render: (u) => <StatusBadge status={u.status} /> },
    {
      key: 'last_login_at',
      header: 'Last login',
      className: 'text-muted-foreground',
      render: (u) => (u.last_login_at ? new Date(u.last_login_at).toLocaleString() : 'Never'),
    },
    {
      key: 'actions',
      header: '',
      render: (u) => (
        <div className="flex justify-end gap-2">
          {u.status === 'active' ? (
            <>
              <Button
                variant="outline"
                size="sm"
                onClick={() => setPending({ user: u, action: 'suspend' })}
              >
                Suspend
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => setPending({ user: u, action: 'deactivate' })}
              >
                Deactivate
              </Button>
            </>
          ) : (
            <Button
              variant="outline"
              size="sm"
              onClick={() => setPending({ user: u, action: 'reactivate' })}
            >
              Reactivate
            </Button>
          )}
        </div>
      ),
    },
  ]

  return (
    <div>
      <PageHeader
        title="Users"
        description="All platform users across every organization. Suspending or deactivating an account immediately revokes its active sessions."
      />

      <div className="mt-6 flex flex-wrap items-end gap-3">
        <label className="flex flex-col text-xs font-medium">
          Status
          <select
            className="border-input mt-2 rounded-md border px-2 py-1.5 text-sm"
            value={status}
            onChange={(e) => {
              setStatus(e.target.value as UserStatus | '')
              setPage(1)
            }}
          >
            {STATUS_FILTERS.map((s) => (
              <option key={s} value={s}>
                {s === '' ? 'All' : s}
              </option>
            ))}
          </select>
        </label>
        <label className="flex flex-col text-xs font-medium">
          Type
          <select
            className="border-input mt-2 rounded-md border px-2 py-1.5 text-sm"
            value={type}
            onChange={(e) => {
              setType(e.target.value as UserType | '')
              setPage(1)
            }}
          >
            {TYPE_FILTERS.map((t) => (
              <option key={t} value={t}>
                {t === '' ? 'All' : t}
              </option>
            ))}
          </select>
        </label>
        <label className="flex flex-1 flex-col text-xs font-medium">
          Search
          <input
            className="border-input mt-2 rounded-md border px-3 py-1.5 text-sm"
            placeholder="email or name"
            value={q}
            onChange={(e) => {
              setQ(e.target.value)
              setPage(1)
            }}
          />
        </label>
      </div>

      <div className="mt-4">
        <DataTable
          columns={columns}
          rows={data?.data}
          rowKey={(u) => u.id}
          isLoading={isLoading}
          isError={isError}
          emptyTitle="No users match"
          emptyDescription="Adjust the filters to widen the search."
        />
        <PaginationBar page={data?.page} onPageChange={setPage} />
      </div>

      <ConfirmDialog
        open={pending !== null}
        onOpenChange={(open) => {
          if (!open) setPending(null)
        }}
        title={pending ? `${cap(pending.action)} ${pending.user.email}?` : ''}
        description={
          pending?.action === 'reactivate'
            ? 'The account returns to active and can log in again.'
            : 'The account is blocked and all its active sessions are revoked immediately.'
        }
        confirmLabel={pending ? cap(pending.action) : 'Confirm'}
        danger={pending?.action !== 'reactivate'}
        pending={mutation.isPending}
        onConfirm={() => pending && mutation.mutate(pending)}
      />
    </div>
  )
}

function cap(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1)
}

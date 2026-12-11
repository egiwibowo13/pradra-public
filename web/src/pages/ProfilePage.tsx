import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../api/client'
import { useAuthStore } from '../stores/auth'
import { listIdentities, unlinkIdentity } from '../features/auth/session'
import { ConfirmDialog } from '../components/ui/ConfirmDialog'
import { toast } from '../stores/toast'
import { PageHeader } from '../components/layout/PageHeader'

function formatDate(value?: string): string {
  if (!value) return '—'
  return new Date(value).toLocaleString()
}

const providerLabels: Record<string, string> = { google: 'Google' }

function LinkedAccountsCard() {
  const queryClient = useQueryClient()
  const [confirmProvider, setConfirmProvider] = useState<'google' | null>(null)
  const [pending, setPending] = useState(false)

  const { data: identities, isLoading } = useQuery({
    queryKey: ['identities'],
    queryFn: listIdentities,
  })

  async function onConfirmUnlink() {
    if (!confirmProvider) return
    setPending(true)
    const res = await unlinkIdentity(confirmProvider)
    setPending(false)
    setConfirmProvider(null)
    if (!res.ok) {
      toast.error('Could not unlink', res.message)
      return
    }
    toast.success('Account unlinked')
    void queryClient.invalidateQueries({ queryKey: ['identities'] })
  }

  return (
    <div className="mt-8 max-w-lg">
      <h2 className="text-heading-3">Linked accounts</h2>
      <p className="mt-1 text-sm text-muted-foreground">
        Sign in faster by linking a social account.
      </p>
      <div className="mt-3 rounded-lg border border-border bg-card">
        {isLoading ? (
          <p className="px-4 py-3 text-sm text-muted-foreground">Loading…</p>
        ) : !identities || identities.length === 0 ? (
          <p className="px-4 py-3 text-sm text-muted-foreground">No linked accounts.</p>
        ) : (
          <ul>
            {identities.map((id, i) => (
              <li
                key={id.provider}
                className={`flex items-center justify-between px-4 py-3 text-sm ${
                  i > 0 ? 'border-t border-border' : ''
                }`}
              >
                <div>
                  <p className="font-medium text-foreground">
                    {providerLabels[id.provider] ?? id.provider}
                  </p>
                  <p className="text-muted-foreground">
                    {id.email} · linked {formatDate(id.created_at)}
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => setConfirmProvider(id.provider)}
                  className="text-sm font-medium text-destructive hover:underline"
                >
                  Unlink
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
      <ConfirmDialog
        open={confirmProvider !== null}
        onOpenChange={(open) => !open && setConfirmProvider(null)}
        title="Unlink account"
        description={`Remove ${
          confirmProvider ? (providerLabels[confirmProvider] ?? confirmProvider) : ''
        } sign-in from your account?`}
        confirmLabel="Unlink"
        danger
        pending={pending}
        onConfirm={onConfirmUnlink}
      />
    </div>
  )
}

export function ProfilePage() {
  const setUser = useAuthStore((s) => s.setUser)

  const { data, isLoading, isError } = useQuery({
    queryKey: ['me'],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/me')
      if (error || !data) throw new Error('Failed to load profile')
      setUser(data.data)
      return data.data
    },
  })

  if (isLoading) {
    return <p className="text-sm text-muted-foreground">Loading profile…</p>
  }
  if (isError || !data) {
    return (
      <div
        role="alert"
        className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
      >
        Failed to load profile.
      </div>
    )
  }

  const rows: Array<[string, string]> = [
    ['Email', data.email],
    ['Display name', data.display_name || '—'],
    ['Type', data.type],
    ['Status', data.status],
    ['Last login', formatDate(data.last_login_at)],
    ['Member since', formatDate(data.created_at)],
  ]

  return (
    <div>
      <PageHeader title="Profile" description="Your account details and linked sign-in providers." />
      <div className="mt-6 max-w-lg rounded-lg border border-border bg-card">
        <dl>
          {rows.map(([label, value], i) => (
            <div
              key={label}
              className={`flex items-center justify-between px-4 py-3 text-sm ${
                i > 0 ? 'border-t border-border' : ''
              }`}
            >
              <dt className="text-muted-foreground">{label}</dt>
              <dd className="font-medium text-foreground">{value}</dd>
            </div>
          ))}
        </dl>
      </div>
      <LinkedAccountsCard />
    </div>
  )
}

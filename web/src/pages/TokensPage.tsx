import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, errorMessage } from '../api/client'
import type { components } from '../api/schema'
import { toast } from '../stores/toast'
import { Button } from '../components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../components/ui/dialog'
import { PageHeader } from '../components/layout/PageHeader'

type APIToken = components['schemas']['APIToken']
type Scope = 'read' | 'write'

const statusStyles: Record<APIToken['status'], string> = {
  active: 'bg-success-bg text-success-fg',
  revoked: 'bg-destructive/10 text-destructive',
  expired: 'bg-accent text-muted-foreground',
}

function formatDate(value?: string): string {
  if (!value) return '—'
  return new Date(value).toLocaleString()
}

export function TokensPage() {
  const queryClient = useQueryClient()
  const [createOpen, setCreateOpen] = useState(false)
  const [name, setName] = useState('')
  const [scopes, setScopes] = useState<Scope[]>(['read'])
  const [plaintext, setPlaintext] = useState<string | null>(null)
  const [revokeTarget, setRevokeTarget] = useState<APIToken | null>(null)

  const { data, isLoading, isError } = useQuery({
    queryKey: ['api-tokens'],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/me/tokens')
      if (error || !data) throw new Error('Failed to load tokens')
      return data.data
    },
  })

  const createMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST('/api/v1/me/tokens', {
        body: { name: name.trim(), scopes },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to create token'))
      return data
    },
    onSuccess: (result) => {
      setPlaintext(result.plaintext)
      setName('')
      setScopes(['read'])
      toast.success('API token created', 'Copy the secret now — it is shown only once.')
      void queryClient.invalidateQueries({ queryKey: ['api-tokens'] })
    },
    onError: (err) => toast.error('Create failed', err.message),
  })

  const revokeMutation = useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE('/api/v1/me/tokens/{id}', {
        params: { path: { id } },
      })
      if (error || !response.ok) throw new Error(errorMessage(error, 'Failed to revoke token'))
    },
    onSuccess: () => {
      toast.success('Token revoked')
      setRevokeTarget(null)
      void queryClient.invalidateQueries({ queryKey: ['api-tokens'] })
    },
    onError: (err) => toast.error('Revoke failed', err.message),
  })

  function toggleScope(scope: Scope) {
    setScopes((prev) => (prev.includes(scope) ? prev.filter((s) => s !== scope) : [...prev, scope]))
  }

  function closeCreate() {
    setCreateOpen(false)
    setPlaintext(null)
  }

  return (
    <div>
      <PageHeader
        title="API Tokens"
        description="API tokens let scripts and services call the Pradra Studio API on your behalf. A token's secret is shown once, at creation."
        actions={<Button onClick={() => setCreateOpen(true)}>Create token</Button>}
      />

      <div className="mt-6 overflow-x-auto rounded-lg border border-border bg-card">
        {isLoading ? (
          <p className="p-4 text-sm text-muted-foreground">Loading tokens…</p>
        ) : isError ? (
          <div role="alert" className="p-4 text-sm text-destructive">
            Failed to load tokens.
          </div>
        ) : !data || data.length === 0 ? (
          <div className="p-10 text-center">
            <p className="text-sm font-medium">No API tokens yet</p>
            <p className="mt-1 text-sm text-muted-foreground">
              API tokens let scripts and services call the Pradra Studio API on your behalf.
            </p>
          </div>
        ) : (
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border text-left text-xs text-muted-foreground uppercase">
                <th className="px-4 py-3 font-medium">Name</th>
                <th className="px-4 py-3 font-medium">Prefix</th>
                <th className="px-4 py-3 font-medium">Scopes</th>
                <th className="px-4 py-3 font-medium">Status</th>
                <th className="px-4 py-3 font-medium">Last used</th>
                <th className="px-4 py-3 font-medium">Created</th>
                <th className="px-4 py-3" />
              </tr>
            </thead>
            <tbody>
              {data.map((t) => (
                <tr key={t.id} className="border-b border-border last:border-0">
                  <td className="px-4 py-3 font-medium">{t.name}</td>
                  <td className="px-4 py-3 font-mono text-xs">{t.prefix}…</td>
                  <td className="px-4 py-3">{t.scopes.join(', ') || '—'}</td>
                  <td className="px-4 py-3">
                    <span
                      className={`rounded-full px-2 py-0.5 text-xs font-medium ${statusStyles[t.status]}`}
                    >
                      {t.status}
                    </span>
                  </td>
                  <td className="px-4 py-3 text-muted-foreground">{formatDate(t.last_used_at)}</td>
                  <td className="px-4 py-3 text-muted-foreground">{formatDate(t.created_at)}</td>
                  <td className="px-4 py-3 text-right">
                    {t.status === 'active' ? (
                      <button
                        type="button"
                        onClick={() => setRevokeTarget(t)}
                        className="text-xs font-medium text-destructive hover:underline"
                      >
                        Revoke
                      </button>
                    ) : null}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      {/* Create dialog */}
      <Dialog open={createOpen} onOpenChange={(open) => (open ? setCreateOpen(true) : closeCreate())}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>Create API token</DialogTitle>
          </DialogHeader>
          {plaintext ? (
            <div>
              <DialogDescription>Copy the secret now. It will not be shown again.</DialogDescription>
              <div className="mt-3 flex items-center gap-2">
                <code className="flex-1 rounded-md border border-border bg-muted p-2 text-xs break-all">
                  {plaintext}
                </code>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    void navigator.clipboard.writeText(plaintext)
                    toast.info('Copied to clipboard')
                  }}
                >
                  Copy
                </Button>
              </div>
              <DialogFooter className="mt-4">
                <Button onClick={closeCreate}>Done</Button>
              </DialogFooter>
            </div>
          ) : (
            <form
              className="space-y-4"
              onSubmit={(e) => {
                e.preventDefault()
                createMutation.mutate()
              }}
            >
              <div>
                <label htmlFor="token-name" className="block text-sm font-medium text-foreground">
                  Name <span aria-hidden="true">*</span>
                </label>
                <input
                  id="token-name"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  required
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  placeholder="e.g. ci-pipeline"
                />
              </div>
              <fieldset>
                <legend className="text-sm font-medium text-foreground">Scopes</legend>
                <div className="mt-2 flex gap-4">
                  {(['read', 'write'] as const).map((scope) => (
                    <label key={scope} className="flex items-center gap-2 text-sm">
                      <input
                        type="checkbox"
                        checked={scopes.includes(scope)}
                        onChange={() => toggleScope(scope)}
                      />
                      {scope}
                    </label>
                  ))}
                </div>
              </fieldset>
              <DialogFooter>
                <DialogClose asChild>
                  <Button type="button" variant="outline">
                    Cancel
                  </Button>
                </DialogClose>
                <Button type="submit" disabled={name.trim() === '' || createMutation.isPending}>
                  {createMutation.isPending ? 'Creating…' : 'Create'}
                </Button>
              </DialogFooter>
            </form>
          )}
        </DialogContent>
      </Dialog>

      {/* Revoke confirmation */}
      <Dialog open={revokeTarget !== null} onOpenChange={(open) => !open && setRevokeTarget(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>Revoke token “{revokeTarget?.name}”?</DialogTitle>
            <DialogDescription>
              Any script or service using this token will immediately lose access. This cannot be
              undone.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <DialogClose asChild>
              <Button type="button" variant="outline">
                Cancel
              </Button>
            </DialogClose>
            <Button
              variant="destructive"
              disabled={revokeMutation.isPending}
              onClick={() => revokeTarget && revokeMutation.mutate(revokeTarget.id)}
            >
              {revokeMutation.isPending ? 'Revoking…' : 'Revoke'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

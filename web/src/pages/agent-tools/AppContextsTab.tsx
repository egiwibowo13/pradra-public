import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { Button } from '../../components/ui/button'
import {
  deleteAppContext,
  listAppContexts,
  prefetchArgsSummary,
  type AppContextDescriptor,
} from '../../features/agenttool/agenttool'
import { toast } from '../../stores/toast'

// AppContextsTab lists the P-206 grounding descriptors: one per screen of the
// calling product. Read-only by design — the SDK worker handshake re-registers
// every descriptor on every deploy, so a console edit would appear to work and
// then vanish at the next deploy. Same fence as an sdk-managed tool.
//
// Delete is offered because the endpoint exists and turning grounding off for
// one screen is a real operational need; the confirmation says plainly that the
// next deploy brings it back.
export function AppContextsTab({ orgId }: { orgId: string }) {
  const queryClient = useQueryClient()
  const [deleteFor, setDeleteFor] = useState<AppContextDescriptor | null>(null)

  const query = useQuery({
    queryKey: ['app-contexts', orgId],
    queryFn: () => listAppContexts(orgId),
  })

  const deleteMutation = useMutation({
    mutationFn: (contextType: string) => deleteAppContext(orgId, contextType),
    onSuccess: () => {
      toast.success('App context removed')
      setDeleteFor(null)
      void queryClient.invalidateQueries({ queryKey: ['app-contexts', orgId] })
    },
    onError: (e: Error) => {
      toast.error(e.message)
      setDeleteFor(null)
    },
  })

  const columns: Column<AppContextDescriptor>[] = [
    {
      key: 'context_type',
      header: 'Context type',
      render: (d) => <span className="font-mono text-xs font-medium">{d.context_type}</span>,
    },
    {
      key: 'scope',
      header: 'Scope',
      className: 'text-muted-foreground',
      render: (d) => (d.scope === 'entity' ? 'entity (one record)' : 'list (filters)'),
    },
    {
      key: 'pinned',
      header: 'Pinned tools',
      className: 'text-muted-foreground',
      // Pinned slots are taken FROM the scored ones, which is why the ceiling
      // is two — worth seeing next to the budget it spends.
      render: (d) => (d.pinned_tools?.length ? d.pinned_tools.join(', ') : '—'),
    },
    {
      key: 'prefetch',
      header: 'Prefetch',
      className: 'text-muted-foreground',
      // The argument mapping is the ONE place the calling product's own
      // $context_id meets a tool argument, so it is rendered literally.
      render: (d) =>
        d.prefetch_tool ? (
          <span className="font-mono text-xs">
            {d.prefetch_tool}({prefetchArgsSummary(d.prefetch_args)})
          </span>
        ) : (
          '—'
        ),
    },
    {
      key: 'digest',
      header: 'Digest',
      className: 'text-muted-foreground',
      render: (d) => {
        const fields = (d.digest_fields ?? []).map((f) => f.label || f.path).filter(Boolean)
        const cap = `≤${d.digest_max_chars ?? 800} chars`
        return fields.length > 0 ? `${fields.join(', ')} (${cap})` : cap
      },
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (d) => (
        <Button size="sm" variant="ghost" onClick={() => setDeleteFor(d)}>
          Remove
        </Button>
      ),
    },
  ]

  return (
    <div className="space-y-3">
      <DataTable
        columns={columns}
        rows={query.data}
        rowKey={(d) => d.id}
        isLoading={query.isLoading}
        isError={query.isError}
        emptyTitle="No app contexts registered"
        emptyDescription="A product registers these in the same worker handshake as its tools, one per screen it wants grounded."
      />
      <p className="text-muted-foreground text-xs">
        Read-only: descriptors are registered by the SDK on every deploy, so a console edit would be
        overwritten. The prefetch runs through the same <code>Dispatch()</code> as a model-issued
        call — tenant scope, argument schema, RBAC and the side-effect gate all apply — and the
        prefetch tool must be <code>read_only</code>, because it fires unasked on every grounded
        turn.
      </p>

      <ConfirmDialog
        open={!!deleteFor}
        onOpenChange={(v) => !v && setDeleteFor(null)}
        title={`Remove grounding for "${deleteFor?.context_type}"?`}
        description="Turns already in flight are unaffected; every future turn from that screen simply proceeds ungrounded. The next SDK deploy registers it again."
        confirmLabel="Remove"
        danger
        pending={deleteMutation.isPending}
        onConfirm={() => deleteFor && deleteMutation.mutate(deleteFor.context_type)}
      />
    </div>
  )
}

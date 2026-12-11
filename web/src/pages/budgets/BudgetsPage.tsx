import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../../api/client'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { Button } from '../../components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../../components/ui/dialog'
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import { Switch } from '../../components/ui/switch'
import {
  type GenerativeBudget,
  deleteBudget,
  formatTokens,
  formatUSD,
  getSpend,
  listBudgets,
  progressBarColor,
  spendPercent,
  upsertBudget,
} from '../../features/budget/budget'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'

type GenerativeCapability = { id: string; name: string }

// BudgetsPage is the single place to manage generative AI spend caps (P-149):
// one org-level budget plus every capability-level budget in the org, each with
// its current-period spend. Capability detail pages only read a summary and
// link here — this replaces the per-capability BudgetTab form entirely.
export function BudgetsPage() {
  const orgId = useContextStore((s) => s.organizationId)
  const workspaceId = useRequiredWorkspace()
  const queryClient = useQueryClient()
  const [orgDialogOpen, setOrgDialogOpen] = useState(false)
  const [capDialogOpen, setCapDialogOpen] = useState(false)
  const [editCap, setEditCap] = useState<GenerativeBudget | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<GenerativeBudget | null>(null)

  const budgetsQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['budgets', orgId],
    queryFn: () => listBudgets(orgId!),
  })

  const capsQuery = useQuery({
    queryKey: ['budget-generative-capabilities', workspaceId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/workspaces/{workspace_id}/generative-capabilities', {
        params: { path: { workspace_id: workspaceId }, query: { page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load generative capabilities')
      return data.data as GenerativeCapability[]
    },
  })

  const budgets = budgetsQuery.data ?? []
  const orgBudget = budgets.find((b) => b.scope === 'org')
  const capBudgets = budgets.filter((b) => b.scope === 'capability')
  const capsById = new Map((capsQuery.data ?? []).map((c) => [c.id, c.name]))

  const spendQueries = useQueries({
    queries: capBudgets.map((b) => ({
      queryKey: ['budget-spend', orgId, b.capability_id],
      enabled: !!orgId && !!b.capability_id,
      queryFn: () => getSpend(orgId!, b.capability_id!),
    })),
  })
  // Any capability's spend response also carries the org-scope total (all
  // capabilities in the org share the same org spend counter), so the org card
  // can show a spend figure without a dedicated org-only spend endpoint.
  const orgSpend = spendQueries.find((q) => q.data?.org)?.data?.org

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ['budgets', orgId] })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteBudget(orgId!, id),
    onSuccess: () => {
      toast.success('Budget removed')
      setDeleteTarget(null)
      invalidate()
    },
    onError: (e: Error) => {
      toast.error(e.message)
      setDeleteTarget(null)
    },
  })

  if (!orgId) {
    return (
      <MissingWorkspaceNotice message="Select an organization in the top bar to manage budgets." />
    )
  }

  const availableCapabilities = (capsQuery.data ?? []).filter(
    (c) => !capBudgets.some((b) => b.capability_id === c.id),
  )

  const columns: Column<GenerativeBudget>[] = [
    {
      key: 'name',
      header: 'Capability',
      render: (b) => (
        <span className="font-medium">
          {(b.capability_id && capsById.get(b.capability_id)) || b.capability_id}
        </span>
      ),
    },
    {
      key: 'limit',
      header: 'Limit',
      className: 'text-muted-foreground',
      render: (b) => [formatUSD(b.limit_usd), formatTokens(b.limit_tokens) + ' tok'].join(' · '),
    },
    {
      key: 'spend',
      header: 'This period',
      render: (b) => {
        const idx = capBudgets.indexOf(b)
        const spend = spendQueries[idx]?.data?.capability
        const pct = spend ? spendPercent(spend.cost_usd, b.limit_usd) : undefined
        return (
          <div className="w-40">
            <div className="text-xs">
              {formatUSD(spend?.cost_usd)} / {formatUSD(b.limit_usd)}
            </div>
            {pct !== undefined ? (
              <div className="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-muted">
                <div className={`h-full ${progressBarColor(pct)}`} style={{ width: `${pct}%` }} />
              </div>
            ) : null}
          </div>
        )
      },
    },
    {
      key: 'enabled',
      header: 'Enforced',
      className: 'text-muted-foreground',
      render: (b) => (b.enabled ? 'yes' : 'no'),
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (b) => (
        <div className="flex justify-end gap-2">
          <Button size="sm" variant="ghost" onClick={() => setEditCap(b)}>
            Edit
          </Button>
          <Button size="sm" variant="ghost" onClick={() => setDeleteTarget(b)}>
            Delete
          </Button>
        </div>
      ),
    },
  ]

  return (
    <div className="space-y-6">
      <PageHeader
        title="Budgets"
        description="Monthly token/USD caps on generative AI spend. A budget-exhausted capability or org is hard-stopped on the serving path until the next billing period."
      />

      <section className="rounded-lg border border-border p-4">
        <div className="flex items-center justify-between">
          <h2 className="text-title">Organization budget</h2>
          <div className="flex gap-2">
            <Button size="sm" variant="outline" onClick={() => setOrgDialogOpen(true)}>
              {orgBudget ? 'Edit' : 'Set org budget'}
            </Button>
            {orgBudget ? (
              <Button size="sm" variant="ghost" onClick={() => setDeleteTarget(orgBudget)}>
                Remove
              </Button>
            ) : null}
          </div>
        </div>
        {orgBudget ? (
          <dl className="mt-3 grid grid-cols-2 gap-2 text-sm sm:grid-cols-4">
            <div>
              <dt className="text-muted-foreground">USD limit</dt>
              <dd className="font-medium">{formatUSD(orgBudget.limit_usd)}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">Token limit</dt>
              <dd className="font-medium">{formatTokens(orgBudget.limit_tokens)}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">This period spend</dt>
              <dd className="font-medium">{formatUSD(orgSpend?.cost_usd)}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">Enforced</dt>
              <dd className="font-medium">{orgBudget.enabled ? 'yes' : 'no'}</dd>
            </div>
          </dl>
        ) : (
          <p className="mt-2 text-sm text-muted-foreground">
            No org-wide budget set. Every generative capability in this org still runs uncapped unless
            it has its own capability budget below.
          </p>
        )}
      </section>

      <section>
        <div className="flex items-center justify-between">
          <h2 className="text-title">Capability budgets</h2>
          <Button
            size="sm"
            onClick={() => setCapDialogOpen(true)}
            disabled={availableCapabilities.length === 0}
          >
            New capability budget
          </Button>
        </div>
        <div className="mt-3">
          <DataTable
            columns={columns}
            rows={capBudgets}
            rowKey={(b) => b.id}
            isLoading={budgetsQuery.isLoading}
            isError={budgetsQuery.isError}
            emptyTitle="No capability budgets yet"
            emptyDescription="Cap spend for a single generative capability without touching the org-wide budget."
          />
        </div>
      </section>

      <BudgetFormDialog
        key={orgBudget?.id ?? 'org-new'}
        orgId={orgId}
        open={orgDialogOpen}
        onOpenChange={setOrgDialogOpen}
        scope="org"
        existing={orgBudget}
        onSaved={invalidate}
      />
      <BudgetFormDialog
        key={editCap?.id ?? 'cap-new'}
        orgId={orgId}
        open={capDialogOpen || !!editCap}
        onOpenChange={(v) => {
          if (!v) {
            setCapDialogOpen(false)
            setEditCap(null)
          }
        }}
        scope="capability"
        existing={editCap}
        capabilities={availableCapabilities}
        onSaved={invalidate}
      />

      <ConfirmDialog
        open={!!deleteTarget}
        onOpenChange={(v) => !v && setDeleteTarget(null)}
        title="Remove this budget?"
        description="Generative predictions in this scope will run uncapped until a new budget is set."
        confirmLabel="Remove"
        onConfirm={() => deleteTarget && deleteMutation.mutate(deleteTarget.id)}
      />
    </div>
  )
}

function BudgetFormDialog({
  orgId,
  open,
  onOpenChange,
  scope,
  existing,
  capabilities,
  onSaved,
}: {
  orgId: string
  open: boolean
  onOpenChange: (v: boolean) => void
  scope: 'org' | 'capability'
  existing: GenerativeBudget | null | undefined
  capabilities?: GenerativeCapability[]
  onSaved: () => void
}) {
  const [capabilityId, setCapabilityId] = useState(existing?.capability_id ?? '')
  const [limitUSD, setLimitUSD] = useState(existing?.limit_usd?.toString() ?? '')
  const [limitTokens, setLimitTokens] = useState(existing?.limit_tokens?.toString() ?? '')
  const [enabled, setEnabled] = useState(existing?.enabled ?? true)
  const [formError, setFormError] = useState('')

  const reset = () => {
    setCapabilityId('')
    setLimitUSD('')
    setLimitTokens('')
    setEnabled(true)
    setFormError('')
  }

  const mutation = useMutation({
    mutationFn: () => {
      if (limitUSD === '' && limitTokens === '') {
        throw new Error('Set at least one of a USD or token limit')
      }
      if (scope === 'capability' && !capabilityId && !existing) {
        throw new Error('Choose a capability')
      }
      return upsertBudget(orgId, {
        scope,
        ...(scope === 'capability' ? { capability_id: existing?.capability_id ?? capabilityId } : {}),
        ...(limitUSD !== '' ? { limit_usd: Number(limitUSD) } : {}),
        ...(limitTokens !== '' ? { limit_tokens: Number(limitTokens) } : {}),
        enabled,
      })
    },
    onSuccess: () => {
      toast.success('Budget saved')
      reset()
      onOpenChange(false)
      onSaved()
    },
    onError: (e: Error) => setFormError(e.message),
  })

  const title =
    scope === 'org' ? (existing ? 'Edit organization budget' : 'Set organization budget') : existing ? 'Edit capability budget' : 'New capability budget'

  return (
    <Dialog
      open={open}
      onOpenChange={(v) => {
        if (!v) reset()
        onOpenChange(v)
      }}
    >
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          {scope === 'capability' && !existing ? (
            <div>
              <Label htmlFor="budget-capability">Capability</Label>
              <Select value={capabilityId} onValueChange={setCapabilityId}>
                <SelectTrigger id="budget-capability">
                  <SelectValue
                    placeholder={capabilities?.length ? 'Choose a capability…' : 'No eligible capabilities'}
                  />
                </SelectTrigger>
                <SelectContent>
                  {(capabilities ?? []).map((c) => (
                    <SelectItem key={c.id} value={c.id}>
                      {c.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          ) : null}
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <Label htmlFor="budget-usd">Monthly USD limit</Label>
              <Input
                id="budget-usd"
                value={limitUSD}
                onChange={(e) => setLimitUSD(e.target.value)}
                inputMode="decimal"
                placeholder="e.g. 50"
              />
            </div>
            <div>
              <Label htmlFor="budget-tokens">Monthly token limit</Label>
              <Input
                id="budget-tokens"
                value={limitTokens}
                onChange={(e) => setLimitTokens(e.target.value)}
                inputMode="numeric"
                placeholder="e.g. 1000000"
              />
            </div>
          </div>
          <div className="flex items-center gap-2">
            <Switch id="budget-enabled" checked={enabled} onCheckedChange={setEnabled} />
            <Label htmlFor="budget-enabled" className="mb-0">
              Enforce (hard-stop at limit)
            </Label>
          </div>
          {formError ? (
            <p role="alert" className="text-destructive text-sm">
              {formError}
            </p>
          ) : null}
        </div>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">Cancel</Button>
          </DialogClose>
          <Button disabled={mutation.isPending} onClick={() => mutation.mutate()}>
            {existing ? 'Update' : 'Save'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

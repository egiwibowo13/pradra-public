import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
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
import { Switch } from '../../components/ui/switch'
import {
  DEFAULT_CURRENCY,
  LIMIT_KEYS,
  type PlanLimits,
  type PlanPrice,
  type PlanUpsert,
  type SubscriptionPlan,
  createPlan,
  deletePlan,
  formatLimit,
  formatPrice,
  listPlans,
  mergePrice,
  planPrice,
  updatePlan,
} from '../../features/subscription/subscription'
import { toast } from '../../stores/toast'
import { PageHeader } from '../../components/layout/PageHeader'

type FormState = {
  code: string
  name: string
  description: string
  is_default: boolean
  is_active: boolean
  price: string // the DEFAULT_CURRENCY (IDR) amount as a string ('' = no price)
  otherPrices: PlanPrice[] // non-default currencies preserved across edits (e.g. dormant USD)
  limits: Record<string, string> // key -> value ('' = unlimited)
}

function emptyForm(): FormState {
  return {
    code: '',
    name: '',
    description: '',
    is_default: false,
    is_active: true,
    price: '',
    otherPrices: [],
    limits: {},
  }
}

function planToForm(p: SubscriptionPlan): FormState {
  const limits: Record<string, string> = {}
  for (const { key } of LIMIT_KEYS) {
    const v = p.limits?.[key]
    limits[key] = v === undefined || v === null ? '' : String(v)
  }
  const idr = planPrice(p, DEFAULT_CURRENCY)
  return {
    code: p.code,
    name: p.name,
    description: p.description ?? '',
    is_default: p.is_default,
    is_active: p.is_active,
    price: idr === undefined ? '' : String(idr),
    otherPrices: (p.prices ?? []).filter((x) => x.currency.toUpperCase() !== DEFAULT_CURRENCY),
    limits,
  }
}

// Build a PlanUpsert body from the form. An empty limit field means "unlimited"
// so the key is omitted entirely. The IDR price is merged into any preserved
// non-default currency prices so editing IDR never drops a dormant currency.
function formToBody(f: FormState, isCreate: boolean): PlanUpsert {
  const limits: PlanLimits = {}
  for (const { key } of LIMIT_KEYS) {
    const raw = (f.limits[key] ?? '').trim()
    if (raw !== '') limits[key] = Number(raw)
  }
  const idrAmount = f.price.trim() === '' ? null : Number(f.price)
  const body: PlanUpsert = {
    name: f.name.trim(),
    description: f.description,
    is_default: f.is_default,
    is_active: f.is_active,
    limits,
    prices: mergePrice(f.otherPrices, DEFAULT_CURRENCY, idrAmount),
  }
  if (isCreate) body.code = f.code.trim()
  return body
}

// PlansPage is the platform-admin subscription plan catalog (P-190): create and
// edit plans and their resource-count entitlements. Requires
// manage:subscription_plan (platform_admin); a non-admin gets 403 from the API.
export function PlansPage() {
  const queryClient = useQueryClient()
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<SubscriptionPlan | null>(null)
  const [form, setForm] = useState<FormState>(emptyForm())
  const [deleteFor, setDeleteFor] = useState<SubscriptionPlan | null>(null)

  const plansQuery = useQuery({
    queryKey: ['subscription-plans'],
    queryFn: () => listPlans(true),
  })

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ['subscription-plans'] })

  const saveMutation = useMutation({
    mutationFn: async () => {
      if (editing) return updatePlan(editing.id, formToBody(form, false))
      return createPlan(formToBody(form, true))
    },
    onSuccess: () => {
      toast.success(editing ? 'Plan updated' : 'Plan created')
      setDialogOpen(false)
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const deleteMutation = useMutation({
    mutationFn: (p: SubscriptionPlan) => deletePlan(p.id),
    onSuccess: () => {
      toast.success('Plan deleted')
      setDeleteFor(null)
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const openCreate = () => {
    setEditing(null)
    setForm(emptyForm())
    setDialogOpen(true)
  }
  const openEdit = (p: SubscriptionPlan) => {
    setEditing(p)
    setForm(planToForm(p))
    setDialogOpen(true)
  }

  const columns: Column<SubscriptionPlan>[] = [
    {
      key: 'plan',
      header: 'Plan',
      render: (p) => (
        <div>
          <div className="font-medium text-foreground">{p.name}</div>
          <div className="text-muted-foreground text-xs">{p.code}</div>
        </div>
      ),
    },
    {
      key: 'status',
      header: 'Status',
      render: (p) => (
        <div className="flex gap-1">
          {p.is_default && (
            <span className="rounded-full bg-success-bg px-2 py-0.5 text-xs font-medium text-success-fg">
              Default
            </span>
          )}
          <span
            className={`rounded-full px-2 py-0.5 text-xs font-medium ${
              p.is_active ? 'bg-success-bg text-success-fg' : 'bg-muted text-muted-foreground'
            }`}
          >
            {p.is_active ? 'Active' : 'Inactive'}
          </span>
        </div>
      ),
    },
    { key: 'price', header: 'Price', render: (p) => formatPrice(p) },
    {
      key: 'limits',
      header: 'Limits',
      render: (p) => {
        const set = LIMIT_KEYS.filter((l) => p.limits?.[l.key] !== undefined && p.limits?.[l.key] !== null)
        if (set.length === 0) return <span className="text-muted-foreground text-xs">Unlimited</span>
        return (
          <div className="text-muted-foreground text-xs">
            {set.map((l) => (
              <span key={l.key} className="mr-2 inline-block">
                {l.label}: <span className="text-foreground">{formatLimit(p.limits, l.key)}</span>
              </span>
            ))}
          </div>
        )
      },
    },
    {
      key: 'actions',
      header: '',
      render: (p) => (
        <div className="flex justify-end gap-2">
          <Button variant="ghost" size="sm" onClick={() => openEdit(p)}>
            Edit
          </Button>
          <Button variant="ghost" size="sm" onClick={() => setDeleteFor(p)}>
            Delete
          </Button>
        </div>
      ),
    },
  ]

  return (
    <div className="space-y-6">
      <PageHeader
        title="Subscription plans"
        description="The platform plan catalog. Each plan caps how many resources a subscribed org may create. Limits are read live — raising one applies immediately to every subscriber."
        actions={<Button onClick={openCreate}>New plan</Button>}
      />

      <DataTable
        columns={columns}
        rows={plansQuery.data}
        rowKey={(p) => p.id}
        isLoading={plansQuery.isLoading}
        isError={plansQuery.isError}
        emptyTitle="No plans yet"
        emptyDescription="Create your first subscription plan."
      />

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="max-w-lg">
          <DialogHeader>
            <DialogTitle>{editing ? `Edit ${editing.name}` : 'New plan'}</DialogTitle>
          </DialogHeader>
          <div className="space-y-4">
            <div className="grid grid-cols-2 gap-3">
              <div>
                <Label htmlFor="plan-code">Code</Label>
                <Input
                  id="plan-code"
                  value={form.code}
                  disabled={!!editing}
                  onChange={(e) => setForm({ ...form, code: e.target.value })}
                  placeholder="regular"
                />
              </div>
              <div>
                <Label htmlFor="plan-name">Name</Label>
                <Input
                  id="plan-name"
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  placeholder="Regular"
                />
              </div>
            </div>
            <div>
              <Label htmlFor="plan-desc">Description</Label>
              <Input
                id="plan-desc"
                value={form.description}
                onChange={(e) => setForm({ ...form, description: e.target.value })}
              />
            </div>
            <div className="grid grid-cols-2 gap-3">
              <div>
                <Label htmlFor="plan-price">Price ({DEFAULT_CURRENCY})</Label>
                <Input
                  id="plan-price"
                  value={form.price}
                  onChange={(e) => setForm({ ...form, price: e.target.value })}
                  placeholder="empty = contact sales"
                  inputMode="decimal"
                />
              </div>
              <div className="flex items-end gap-4">
                <label className="flex items-center gap-2 text-sm">
                  <Switch
                    checked={form.is_default}
                    onCheckedChange={(v) => setForm({ ...form, is_default: v })}
                  />
                  Default
                </label>
                <label className="flex items-center gap-2 text-sm">
                  <Switch checked={form.is_active} onCheckedChange={(v) => setForm({ ...form, is_active: v })} />
                  Active
                </label>
              </div>
            </div>

            <div>
              <div className="text-sm font-medium text-foreground">Limits</div>
              <p className="text-muted-foreground mb-2 text-xs">Leave a field blank for unlimited.</p>
              <div className="grid grid-cols-2 gap-3">
                {LIMIT_KEYS.map((l) => (
                  <div key={l.key}>
                    <Label htmlFor={`limit-${l.key}`}>{l.label}</Label>
                    <Input
                      id={`limit-${l.key}`}
                      value={form.limits[l.key] ?? ''}
                      onChange={(e) =>
                        setForm({ ...form, limits: { ...form.limits, [l.key]: e.target.value } })
                      }
                      placeholder="∞"
                      inputMode="numeric"
                    />
                  </div>
                ))}
              </div>
            </div>
          </div>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="ghost">Cancel</Button>
            </DialogClose>
            <Button
              onClick={() => saveMutation.mutate()}
              disabled={saveMutation.isPending || !form.name.trim() || (!editing && !form.code.trim())}
            >
              {saveMutation.isPending ? 'Saving…' : 'Save'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={!!deleteFor}
        onOpenChange={(o) => !o && setDeleteFor(null)}
        title={`Delete ${deleteFor?.name ?? ''}?`}
        description="A plan that is the default or still has subscribers cannot be deleted."
        confirmLabel="Delete"
        danger
        pending={deleteMutation.isPending}
        onConfirm={() => deleteFor && deleteMutation.mutate(deleteFor)}
      />
    </div>
  )
}

import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { api, errorMessage } from '../../api/client'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { PaginationBar } from '../../components/ui/PaginationBar'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import { Switch } from '../../components/ui/switch'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import {
  budgetDisarmsAutomation,
  DEFAULT_POLICY_FORM,
  formatDuration,
  policySchema,
  toFormValues,
  toRequestBody,
  type PolicyForm,
} from '../../features/retraining/policy'
import {
  isAwaitingApproval,
  outcomeText,
  pollInterval,
  type RetrainingRun,
} from '../../features/retraining/run'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'
import { ApproveRunDialog } from './ApproveRunDialog'

export function RetrainingSection({ capabilityId }: { capabilityId: string }) {
  const queryClient = useQueryClient()
  const workspaceId = useContextStore((s) => s.workspaceId)
  const [page, setPage] = useState(1)
  const [approving, setApproving] = useState<RetrainingRun | null>(null)
  const [rejecting, setRejecting] = useState<RetrainingRun | null>(null)
  const [forceOpen, setForceOpen] = useState(false)

  // A capability with no policy is not an error: a manual retrain of an
  // unconfigured capability is legal, and the backend applies default safety
  // controls to it. 404 → no policy yet.
  const policyQuery = useQuery({
    queryKey: ['retraining-policy', capabilityId],
    queryFn: async () => {
      const { data, response } = await api.GET('/api/v1/capabilities/{id}/retraining-policy', {
        params: { path: { id: capabilityId } },
      })
      if (response?.status === 404) return null
      if (!data) throw new Error('Failed to load retraining policy')
      return data.data
    },
  })

  const runsQuery = useQuery({
    queryKey: ['retraining-runs', capabilityId, page],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/capabilities/{id}/retraining-runs', {
        params: { path: { id: capabilityId }, query: { page, page_size: 10 } },
      })
      if (error || !data) throw new Error('Failed to load retraining runs')
      return data
    },
    // Poll only while a run is moving on its own. A candidate parked in
    // awaiting_approval will never change without a human, so polling it would
    // refetch forever.
    refetchInterval: (query) => pollInterval(query.state.data?.data),
  })

  // Memoized: react-hook-form re-syncs the fields whenever the `values`
  // reference changes. Building the object inline would hand it a fresh
  // reference on every render, so any refetch — and this section polls while a
  // run is in flight — would silently revert whatever the user had typed.
  const policyValues = useMemo(
    () => (policyQuery.data ? toFormValues(policyQuery.data) : DEFAULT_POLICY_FORM),
    [policyQuery.data],
  )

  const form = useForm<PolicyForm>({
    resolver: zodResolver(policySchema),
    mode: 'onBlur',
    values: policyValues,
  })

  const savePolicy = useMutation({
    mutationFn: async (values: PolicyForm) => {
      if (!workspaceId) throw new Error('No workspace selected')
      const { data, error } = await api.PUT('/api/v1/capabilities/{id}/retraining-policy', {
        params: { path: { id: capabilityId } },
        body: toRequestBody(values, workspaceId),
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to save policy'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Retraining policy saved')
      void queryClient.invalidateQueries({ queryKey: ['retraining-policy', capabilityId] })
    },
    onError: (err: Error) => toast.error('Save failed', err.message),
  })

  const trigger = useMutation({
    mutationFn: async (force: boolean) => {
      const { data, error, response } = await api.POST(
        '/api/v1/capabilities/{id}/retraining-runs',
        { params: { path: { id: capabilityId } }, body: { force } },
      )
      if (error || !data) {
        const err = new Error(errorMessage(error, 'Failed to start retraining'))
        // 409 has three distinct causes — a run in flight, an active cooldown, or
        // a disabled policy. The server's message distinguishes them; surface it
        // verbatim rather than flattening all three into "failed".
        ;(err as Error & { conflict?: boolean }).conflict = response?.status === 409
        throw err
      }
      return data.data
    },
    onSuccess: () => {
      toast.success('Retraining started', 'The pipeline runs in the background.')
      void queryClient.invalidateQueries({ queryKey: ['retraining-runs', capabilityId] })
    },
    onError: (err: Error & { conflict?: boolean }) => {
      if (err.conflict) setForceOpen(true)
      toast.error('Retraining not started', err.message)
    },
  })

  const approve = useMutation({
    mutationFn: async (runId: string) => {
      const { data, error } = await api.POST('/api/v1/retraining-runs/{id}/approve', {
        params: { path: { id: runId } },
      })
      // The gate is re-checked at approval time: the evaluation report or the
      // criteria may have changed while the candidate waited. A 422 here means
      // the candidate was rejected, which is a real outcome, not a bug.
      if (error || !data) throw new Error(errorMessage(error, 'Approval blocked'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Candidate promoted', 'It is now the active model version.')
      setApproving(null)
      void queryClient.invalidateQueries({ queryKey: ['retraining-runs', capabilityId] })
    },
    onError: (err: Error) => {
      toast.error('Approval blocked', err.message)
      setApproving(null)
      void queryClient.invalidateQueries({ queryKey: ['retraining-runs', capabilityId] })
    },
  })

  const reject = useMutation({
    mutationFn: async (runId: string) => {
      const { data, error } = await api.POST('/api/v1/retraining-runs/{id}/reject', {
        params: { path: { id: runId } },
        body: { reason: 'Discarded by an owner' },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to reject candidate'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Candidate discarded')
      setRejecting(null)
      void queryClient.invalidateQueries({ queryKey: ['retraining-runs', capabilityId] })
    },
    onError: (err: Error) => toast.error('Reject failed', err.message),
  })

  const values = form.watch()
  const runColumns: Column<RetrainingRun>[] = [
    { key: 'when', header: 'When', render: (r) => new Date(r.created_at).toLocaleString() },
    { key: 'trigger', header: 'Trigger', render: (r) => r.trigger },
    { key: 'status', header: 'Status', render: (r) => <StatusBadge status={r.status} /> },
    {
      key: 'outcome',
      header: 'Outcome',
      render: (r) => <span className="text-muted-foreground">{outcomeText(r)}</span>,
    },
    {
      key: 'actions',
      header: '',
      render: (r) =>
        isAwaitingApproval(r) ? (
          <div className="flex gap-2">
            <button
              type="button"
              onClick={() => setApproving(r)}
              className="bg-primary text-primary-foreground hover:bg-primary/90 rounded-md px-2 py-1 text-xs font-medium"
            >
              Approve
            </button>
            <button
              type="button"
              onClick={() => setRejecting(r)}
              className="border-border bg-card hover:bg-muted rounded-md border px-2 py-1 text-xs"
            >
              Reject
            </button>
          </div>
        ) : null,
    },
  ]

  return (
    <section className="mt-8">
      <div className="flex items-center justify-between">
        <h2 className="text-title">Retraining</h2>
        <Button
          variant="outline"
          size="sm"
          onClick={() => trigger.mutate(false)}
          disabled={trigger.isPending}
        >
          <RefreshCw /> {trigger.isPending ? 'Starting…' : 'Retrain now'}
        </Button>
      </div>

      {/* The form is not rendered until the policy has loaded. react-hook-form
          re-syncs its fields when `values` arrives, so an early-rendered form
          would silently discard whatever the user typed while the request was
          still in flight. */}
      {policyQuery.isLoading ? (
        <p className="text-muted-foreground mt-4 text-sm">Loading policy…</p>
      ) : (
      <form
        onSubmit={form.handleSubmit((v) => savePolicy.mutate(v))}
        className="mt-3 space-y-4 rounded-xl border border-border bg-card p-5 shadow-sm"
      >
        <Toggle
          label="Automatic retraining enabled"
          hint="Turning this off disables the schedule and drift triggers. Manual retraining still works."
          checked={values.enabled}
          onCheckedChange={(c) => form.setValue('enabled', c, { shouldDirty: true })}
        />

        <div className="border-border bg-muted/30 rounded-lg border p-4">
          <Toggle
            label="Retrain on a schedule"
            checked={values.schedule_enabled}
            onCheckedChange={(c) => form.setValue('schedule_enabled', c, { shouldDirty: true })}
          />
          <div className="mt-3 flex items-end gap-2">
            <Field label="Every" error={form.formState.errors.schedule_value?.message}>
              <input
                type="number"
                min={1}
                aria-label="Schedule interval"
                className="border-border bg-card w-24 rounded-md border px-2 py-1 text-sm"
                {...form.register('schedule_value')}
              />
            </Field>
            <Select
              value={values.schedule_unit}
              onValueChange={(v) => {
                if (!v) return
                form.setValue('schedule_unit', v as PolicyForm['schedule_unit'], {
                  shouldDirty: true,
                })
              }}
            >
              <SelectTrigger aria-label="Schedule unit" size="sm" className="mb-1 w-28">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="hours">hours</SelectItem>
                <SelectItem value="days">days</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>

        <div className="border-border bg-muted/30 rounded-lg border p-4">
          <Toggle
            label="Retrain when drift is detected"
            checked={values.drift_enabled}
            onCheckedChange={(c) => form.setValue('drift_enabled', c, { shouldDirty: true })}
          />
          <Field
            label="Drift score threshold"
            hint="Fires when the latest drift run's worst-feature PSI exceeds this."
            error={form.formState.errors.drift_threshold?.message}
          >
            <input
              type="number"
              step="0.01"
              min={0}
              aria-label="Drift threshold"
              className="border-border bg-card w-28 rounded-md border px-2 py-1 text-sm"
              {...form.register('drift_threshold')}
            />
          </Field>
        </div>

        <div className="grid gap-4 sm:grid-cols-2">
          <div>
            <Field
              label="Cooldown between runs"
              hint="The most important safety control: it stops a noisy trigger retraining in a loop."
              error={form.formState.errors.min_interval_value?.message}
            >
              <div className="flex gap-2">
                <input
                  type="number"
                  min={1}
                  aria-label="Cooldown"
                  className="border-border bg-card w-24 rounded-md border px-2 py-1 text-sm"
                  {...form.register('min_interval_value')}
                />
                <Select
                  value={values.min_interval_unit}
                  onValueChange={(v) => {
                    if (!v) return
                    form.setValue('min_interval_unit', v as PolicyForm['min_interval_unit'], {
                      shouldDirty: true,
                    })
                  }}
                >
                  <SelectTrigger aria-label="Cooldown unit" size="sm" className="w-28">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="hours">hours</SelectItem>
                    <SelectItem value="days">days</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </Field>
          </div>

          <div>
            <Field label="Approval mode">
              <Select
                value={values.approval_mode}
                onValueChange={(v) => {
                  if (!v) return
                  form.setValue('approval_mode', v as PolicyForm['approval_mode'], {
                    shouldDirty: true,
                  })
                }}
              >
                <SelectTrigger aria-label="Approval mode" size="sm" className="w-48">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="approval_required">Approval required</SelectItem>
                  <SelectItem value="automatic">Automatic</SelectItem>
                </SelectContent>
              </Select>
            </Field>
          </div>

          <div>
            <Field
              label="Max automatic promotions per day"
              hint="0 means never auto-promote."
              error={form.formState.errors.max_auto_promotions?.message}
            >
              <input
                type="number"
                min={0}
                aria-label="Max automatic promotions"
                className="border-border bg-card w-24 rounded-md border px-2 py-1 text-sm"
                {...form.register('max_auto_promotions')}
              />
            </Field>
          </div>
        </div>

        {/* The two fields can be set to contradict each other; say so rather than
            letting the screen imply automation that cannot happen. */}
        {budgetDisarmsAutomation(values) ? (
          <p className="text-muted-foreground text-sm">
            A budget of 0 means no candidate is promoted automatically, even in automatic mode. Each
            one waits for an owner.
          </p>
        ) : null}

        <div className="flex items-center gap-3 border-t border-border pt-4">
          <Button type="submit" disabled={savePolicy.isPending}>
            {savePolicy.isPending ? 'Saving…' : 'Save policy'}
          </Button>
          {policyQuery.data ? (
            <span className="text-muted-foreground text-xs">
              Cooldown {formatDuration(policyQuery.data.min_interval_seconds)}
              {policyQuery.data.next_run_at
                ? ` · next scheduled run ${new Date(policyQuery.data.next_run_at).toLocaleString()}`
                : ''}
            </span>
          ) : (
            <span className="text-muted-foreground text-xs">
              No policy yet — manual retraining uses the default 1 day cooldown.
            </span>
          )}
        </div>
      </form>
      )}

      <div className="mt-8">
        <h3 className="text-lg font-semibold tracking-tight">Retraining runs</h3>
        <div className="mt-3">
          <DataTable
            columns={runColumns}
            rows={runsQuery.data?.data}
            rowKey={(r) => r.id}
            isLoading={runsQuery.isLoading}
            isError={runsQuery.isError}
            emptyTitle="No retraining runs yet"
            emptyDescription="Runs appear here when a trigger fires, or when you retrain manually."
          />
          <PaginationBar page={runsQuery.data?.page} onPageChange={setPage} />
        </div>
      </div>

      <ApproveRunDialog
        run={approving}
        open={!!approving}
        onOpenChange={(o) => !o && setApproving(null)}
        pending={approve.isPending}
        onConfirm={() => approving && approve.mutate(approving.id)}
      />

      <ConfirmDialog
        open={!!rejecting}
        onOpenChange={(o) => !o && setRejecting(null)}
        title="Discard this candidate?"
        description="The trained model version is kept for audit, but it will not be promoted. The active version is unchanged."
        confirmLabel="Discard candidate"
        danger
        pending={reject.isPending}
        onConfirm={() => rejecting && reject.mutate(rejecting.id)}
      />

      {/* Force skips the cooldown. Only a manual trigger may do it — an automatic
          trigger that can wave away its own cooldown has none. */}
      <ConfirmDialog
        open={forceOpen}
        onOpenChange={setForceOpen}
        title="Retrain anyway?"
        description="This skips the cooldown that protects against repeated retraining. Only do this if you know the previous run's data has changed."
        confirmLabel="Skip cooldown and retrain"
        danger
        pending={trigger.isPending}
        onConfirm={() => {
          setForceOpen(false)
          trigger.mutate(true)
        }}
      />
    </section>
  )
}

function Field({
  label,
  hint,
  error,
  children,
}: {
  label: string
  hint?: string
  error?: string
  children: React.ReactNode
}) {
  return (
    <label className="block text-sm">
      <span className="font-medium">{label}</span>
      <div className="mt-1">{children}</div>
      {hint ? <p className="text-muted-foreground mt-1 text-xs">{hint}</p> : null}
      {error ? (
        <p role="alert" className="text-destructive mt-1 text-xs">
          {error}
        </p>
      ) : null}
    </label>
  )
}

// A labelled shadcn Switch. Bound via the form's watch/setValue rather than
// register(): Radix's Switch is a controlled component (checked/onCheckedChange),
// not a native input register() can attach a ref to.
function Toggle({
  label,
  hint,
  checked,
  onCheckedChange,
}: {
  label: string
  hint?: string
  checked: boolean
  onCheckedChange: (checked: boolean) => void
}) {
  return (
    <div className="flex items-start justify-between gap-4 text-sm">
      <div>
        <span className="font-medium">{label}</span>
        {hint ? <p className="text-muted-foreground text-xs">{hint}</p> : null}
      </div>
      <Switch checked={checked} onCheckedChange={onCheckedChange} className="mt-0.5" />
    </div>
  )
}

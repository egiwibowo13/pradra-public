import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../../api/client'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { DataTable, type Column } from '../../components/ui/DataTable'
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
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import {
  CONSENT_PROVIDERS,
  grantConsent,
  listConsents,
  listJobs,
  listPollInterval,
  revokeConsent,
  submitJob,
  type FineTuneConsent,
  type FineTuneJob,
  type FineTunePath,
  type ModelAdapterProvider,
} from '../../features/finetune/finetune'
import { PageHeader } from '../../components/layout/PageHeader'

// FineTuningPage is the LLM fine-tuning surface (P-144). Two sections:
// provider data-upload consents (the egress control — the provider path is
// refused until an org consents), and per-capability fine-tune jobs (submit
// async, poll to terminal). A finished job records its result model; the
// operator then pins + evaluates + activates it through the existing generative
// gate — there is no new promotion path.
export function FineTuningPage() {
  const orgId = useContextStore((s) => s.organizationId)
  const workspaceId = useRequiredWorkspace()

  if (!orgId || !workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select an organization and workspace in the top bar to manage fine-tuning." />
    )
  }

  return (
    <div className="space-y-8">
      <PageHeader
        title="Fine-tuning"
        description="Fine-tune LLMs on the self-hosted path (LoRA/QLoRA, weights stay in the platform) or a provider path. A finished job becomes a candidate model — pin, evaluate against the golden set, and activate it from the capability, the same gate a hand-built model clears."
      />
      <ConsentsSection orgId={orgId} />
      <JobsSection orgId={orgId} workspaceId={workspaceId} />
    </div>
  )
}

// --- Consents -----------------------------------------------------------------

function ConsentsSection({ orgId }: { orgId: string }) {
  const queryClient = useQueryClient()
  const [grantOpen, setGrantOpen] = useState(false)
  const [revokeFor, setRevokeFor] = useState<FineTuneConsent | null>(null)

  const consentsQuery = useQuery({
    queryKey: ['finetune-consents', orgId],
    queryFn: () => listConsents(orgId),
  })

  const invalidate = () =>
    void queryClient.invalidateQueries({ queryKey: ['finetune-consents', orgId] })

  const revokeMutation = useMutation({
    mutationFn: (provider: ModelAdapterProvider) => revokeConsent(orgId, provider),
    onSuccess: () => {
      toast.success('Consent revoked')
      setRevokeFor(null)
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const columns: Column<FineTuneConsent>[] = [
    { key: 'provider', header: 'Provider', render: (c) => <span className="font-medium">{c.provider}</span> },
    {
      key: 'note',
      header: 'Note',
      className: 'text-muted-foreground',
      render: (c) => c.note || '—',
    },
    {
      key: 'granted',
      header: 'Granted',
      className: 'text-muted-foreground',
      render: (c) => new Date(c.created_at).toLocaleDateString(),
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (c) => (
        <Button size="sm" variant="ghost" onClick={() => setRevokeFor(c)}>
          Revoke
        </Button>
      ),
    },
  ]

  return (
    <section>
      <div className="flex items-center justify-between">
        <div>
          <h2 className="text-title">Provider data-upload consent</h2>
          <p className="text-muted-foreground text-sm">
            The provider fine-tune path uploads training data to a closed provider. It is refused
            until the organization explicitly consents.
          </p>
        </div>
        <Button size="sm" variant="outline" onClick={() => setGrantOpen(true)}>
          Grant consent
        </Button>
      </div>
      <div className="mt-4">
        <DataTable
          columns={columns}
          rows={consentsQuery.data}
          rowKey={(c) => c.id}
          isLoading={consentsQuery.isLoading}
          isError={consentsQuery.isError}
          emptyTitle="No provider consents"
          emptyDescription="Only the self-hosted path is available until you grant consent for a provider."
        />
      </div>

      <GrantConsentDialog
        orgId={orgId}
        open={grantOpen}
        onOpenChange={setGrantOpen}
        existing={consentsQuery.data ?? []}
        onGranted={invalidate}
      />

      <ConfirmDialog
        open={!!revokeFor}
        onOpenChange={(v) => !v && setRevokeFor(null)}
        title={`Revoke consent for "${revokeFor?.provider}"?`}
        description="Running jobs are unaffected; no new provider-path job for this provider can start until it is granted again."
        confirmLabel="Revoke"
        onConfirm={() => revokeFor && revokeMutation.mutate(revokeFor.provider)}
      />
    </section>
  )
}

function GrantConsentDialog({
  orgId,
  open,
  onOpenChange,
  existing,
  onGranted,
}: {
  orgId: string
  open: boolean
  onOpenChange: (v: boolean) => void
  existing: FineTuneConsent[]
  onGranted: () => void
}) {
  const [provider, setProvider] = useState<ModelAdapterProvider | ''>('')
  const [note, setNote] = useState('')

  const granted = new Set(existing.map((c) => c.provider))
  const available = CONSENT_PROVIDERS.filter((p) => !granted.has(p))

  const reset = () => {
    setProvider('')
    setNote('')
  }

  const mutation = useMutation({
    mutationFn: () => grantConsent(orgId, { provider: provider as ModelAdapterProvider, note: note.trim() || undefined }),
    onSuccess: () => {
      toast.success('Consent granted')
      reset()
      onOpenChange(false)
      onGranted()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Grant provider consent</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div>
            <Label htmlFor="ft-consent-provider">Provider</Label>
            <Select value={provider} onValueChange={(v) => setProvider(v as ModelAdapterProvider)}>
              <SelectTrigger id="ft-consent-provider">
                <SelectValue placeholder={available.length ? 'Choose a provider…' : 'All providers already consented'} />
              </SelectTrigger>
              <SelectContent>
                {available.map((p) => (
                  <SelectItem key={p} value={p}>
                    {p}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div>
            <Label htmlFor="ft-consent-note">Note</Label>
            <Input
              id="ft-consent-note"
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="e.g. DPA reference / who approved"
            />
          </div>
          <p className="text-muted-foreground text-xs">
            Recorded like a license acceptance: who granted it and when. The self-hosted path never
            needs consent.
          </p>
        </div>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">Cancel</Button>
          </DialogClose>
          <Button disabled={!provider || mutation.isPending} onClick={() => mutation.mutate()}>
            Grant
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

// --- Jobs ---------------------------------------------------------------------

type GenerativeCapability = { id: string; name: string }

function JobsSection({ orgId, workspaceId }: { orgId: string; workspaceId: string }) {
  const queryClient = useQueryClient()
  const [capabilityId, setCapabilityId] = useState('')
  const [submitOpen, setSubmitOpen] = useState(false)

  const capsQuery = useQuery({
    queryKey: ['ft-generative-capabilities', workspaceId],
    queryFn: async () => {
      const { data, error } = await api.GET(
        '/api/v1/workspaces/{workspace_id}/generative-capabilities',
        { params: { path: { workspace_id: workspaceId }, query: { page_size: 100 } } },
      )
      if (error || !data) throw new Error('Failed to load generative capabilities')
      return data.data as GenerativeCapability[]
    },
  })
  const capabilities = capsQuery.data ?? []

  const jobsQuery = useQuery({
    queryKey: ['finetune-jobs', orgId, capabilityId],
    enabled: !!capabilityId,
    queryFn: () => listJobs(orgId, capabilityId),
    refetchInterval: (q) => listPollInterval(q.state.data),
  })

  const invalidate = () =>
    void queryClient.invalidateQueries({ queryKey: ['finetune-jobs', orgId, capabilityId] })

  const columns: Column<FineTuneJob>[] = [
    {
      key: 'model',
      header: 'Base model',
      render: (j) => <span className="font-mono text-xs">{j.base_model_identifier}</span>,
    },
    { key: 'path', header: 'Path', className: 'text-muted-foreground', render: (j) => j.path },
    { key: 'provider', header: 'Provider', className: 'text-muted-foreground', render: (j) => j.provider },
    { key: 'status', header: 'Status', render: (j) => <StatusBadge status={j.status} /> },
    {
      key: 'cost',
      header: 'Cost',
      className: 'text-muted-foreground',
      render: (j) => (j.cost_usd ? `$${j.cost_usd.toFixed(2)}` : '—'),
    },
    {
      key: 'result',
      header: 'Result model',
      render: (j) =>
        j.result_model_identifier ? (
          <span className="font-mono text-xs">{j.result_model_identifier}</span>
        ) : j.status === 'failed' ? (
          <span className="text-destructive text-xs">{j.error || 'failed'}</span>
        ) : (
          <span className="text-muted-foreground text-xs">—</span>
        ),
    },
  ]

  return (
    <section>
      <div className="flex items-center justify-between gap-4">
        <div>
          <h2 className="text-title">Fine-tune jobs</h2>
          <p className="text-muted-foreground text-sm">
            Pick a generative capability to see and start its fine-tune runs.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Select value={capabilityId} onValueChange={setCapabilityId}>
            <SelectTrigger className="w-64">
              <SelectValue
                placeholder={capabilities.length ? 'Choose a capability…' : 'No generative capabilities'}
              />
            </SelectTrigger>
            <SelectContent>
              {capabilities.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  {c.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button disabled={!capabilityId} onClick={() => setSubmitOpen(true)}>
            New fine-tune
          </Button>
        </div>
      </div>

      <div className="mt-4">
        {capabilityId ? (
          <DataTable
            columns={columns}
            rows={jobsQuery.data}
            rowKey={(j) => j.id}
            isLoading={jobsQuery.isLoading}
            isError={jobsQuery.isError}
            emptyTitle="No fine-tune jobs yet"
            emptyDescription="Start a run to fine-tune a base model for this capability."
          />
        ) : (
          <div className="text-muted-foreground rounded-md border border-dashed border-border p-8 text-center text-sm">
            Select a capability above to view its fine-tune jobs.
          </div>
        )}
      </div>

      <SubmitJobDialog
        orgId={orgId}
        workspaceId={workspaceId}
        capabilityId={capabilityId}
        open={submitOpen}
        onOpenChange={setSubmitOpen}
        onSubmitted={invalidate}
      />
    </section>
  )
}

function SubmitJobDialog({
  orgId,
  workspaceId,
  capabilityId,
  open,
  onOpenChange,
  onSubmitted,
}: {
  orgId: string
  workspaceId: string
  capabilityId: string
  open: boolean
  onOpenChange: (v: boolean) => void
  onSubmitted: () => void
}) {
  const [path, setPath] = useState<FineTunePath>('selfhosted')
  const [provider, setProvider] = useState<ModelAdapterProvider | ''>('')
  const [baseModel, setBaseModel] = useState('')
  const [datasetVersionId, setDatasetVersionId] = useState('')
  const [hyperparams, setHyperparams] = useState('')

  const reset = () => {
    setPath('selfhosted')
    setProvider('')
    setBaseModel('')
    setDatasetVersionId('')
    setHyperparams('')
  }

  const hyperparamsInvalid = (() => {
    const t = hyperparams.trim()
    if (!t) return false
    try {
      const v = JSON.parse(t)
      return typeof v !== 'object' || v === null || Array.isArray(v)
    } catch {
      return true
    }
  })()

  const mutation = useMutation({
    mutationFn: () =>
      submitJob(orgId, {
        workspace_id: workspaceId,
        capability_id: capabilityId,
        path,
        provider: path === 'provider' ? (provider as ModelAdapterProvider) : undefined,
        base_model_identifier: baseModel.trim(),
        dataset_version_id: datasetVersionId.trim(),
        hyperparams: hyperparams.trim() ? JSON.parse(hyperparams) : undefined,
      }),
    onSuccess: () => {
      toast.success('Fine-tune submitted — status will update as it runs')
      reset()
      onOpenChange(false)
      onSubmitted()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const canSubmit =
    baseModel.trim() &&
    datasetVersionId.trim() &&
    !hyperparamsInvalid &&
    (path === 'selfhosted' || provider) &&
    !mutation.isPending

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>New fine-tune</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div>
            <Label htmlFor="ft-path">Path</Label>
            <Select value={path} onValueChange={(v) => setPath(v as FineTunePath)}>
              <SelectTrigger id="ft-path">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="selfhosted">Self-hosted (LoRA/QLoRA)</SelectItem>
                <SelectItem value="provider">Provider API</SelectItem>
              </SelectContent>
            </Select>
          </div>
          {path === 'provider' ? (
            <div>
              <Label htmlFor="ft-provider">Provider</Label>
              <Select value={provider} onValueChange={(v) => setProvider(v as ModelAdapterProvider)}>
                <SelectTrigger id="ft-provider">
                  <SelectValue placeholder="Choose a provider…" />
                </SelectTrigger>
                <SelectContent>
                  {CONSENT_PROVIDERS.map((p) => (
                    <SelectItem key={p} value={p}>
                      {p}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <p className="text-muted-foreground mt-1 text-xs">
                Requires a recorded data-upload consent for this provider (granted above).
              </p>
            </div>
          ) : null}
          <div>
            <Label htmlFor="ft-base">Base model identifier</Label>
            <Input
              id="ft-base"
              value={baseModel}
              onChange={(e) => setBaseModel(e.target.value)}
              placeholder={path === 'provider' ? 'gpt-4o-mini-2024-07-18' : 'llama-3-8b'}
            />
          </div>
          <div>
            <Label htmlFor="ft-dataset">Dataset version ID</Label>
            <Input
              id="ft-dataset"
              value={datasetVersionId}
              onChange={(e) => setDatasetVersionId(e.target.value)}
              placeholder="UUID of the prepared dataset version"
            />
          </div>
          <div>
            <Label htmlFor="ft-hyperparams">Hyperparameters (JSON, optional)</Label>
            <textarea
              id="ft-hyperparams"
              value={hyperparams}
              onChange={(e) => setHyperparams(e.target.value)}
              rows={4}
              className="border-input bg-background focus-visible:ring-ring w-full rounded-md border px-3 py-2 font-mono text-xs focus-visible:ring-2 focus-visible:outline-none"
              placeholder='{"epochs": 3, "learning_rate": 0.0002}'
            />
            {hyperparamsInvalid ? (
              <p className="text-destructive text-xs">Must be a JSON object.</p>
            ) : null}
          </div>
        </div>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">Cancel</Button>
          </DialogClose>
          <Button disabled={!canSubmit} onClick={() => mutation.mutate()}>
            Submit
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

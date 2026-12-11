import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, errorMessage } from '../../../api/client'
import { SecretPicker } from '../../../components/secrets/SecretPicker'
import { ConfirmDialog } from '../../../components/ui/ConfirmDialog'
import { Button } from '../../../components/ui/button'
import { Input } from '../../../components/ui/input'
import { Label } from '../../../components/ui/label'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../../../components/ui/dialog'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../../components/ui/select'
import { useContextStore } from '../../../stores/context'
import { toast } from '../../../stores/toast'
import {
  PROVIDERS,
  providerNeedsKey,
  type ModelAdapter,
  type ModelAdapterProvider,
} from '../../../features/generative/generative'

// ModelPinTab lets an author pick, from the org's registered LLM adapters, the
// exact model that serves this capability (the pin — the lineage anchor), and
// register new adapters. The pinned model_identifier is an exact model, never
// "latest": that is enforced by the backend and surfaced here.
export function ModelPinTab({ capabilityId }: { capabilityId: string }) {
  const queryClient = useQueryClient()
  const orgId = useContextStore((s) => s.organizationId)
  const [createOpen, setCreateOpen] = useState(false)
  const [selectedAdapter, setSelectedAdapter] = useState<string>('')

  const adaptersQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['model-adapters', orgId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/organizations/{id}/model-adapters', {
        params: { path: { id: orgId! }, query: { page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load model adapters')
      return data.data
    },
  })

  // A capability with no pin is not an error (404 → not pinned yet).
  const pinQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['model-pin', orgId, capabilityId],
    queryFn: async () => {
      const { data, response } = await api.GET(
        '/api/v1/organizations/{id}/capabilities/{capabilityID}/model-pin',
        { params: { path: { id: orgId!, capabilityID: capabilityId } } },
      )
      if (response?.status === 404) return null
      if (!data) throw new Error('Failed to load model pin')
      return data.data
    },
  })

  const pinMutation = useMutation({
    mutationFn: async (adapterId: string) => {
      const { data, error } = await api.PUT(
        '/api/v1/organizations/{id}/capabilities/{capabilityID}/model-pin',
        {
          params: { path: { id: orgId!, capabilityID: capabilityId } },
          body: { adapter_id: adapterId },
        },
      )
      if (error || !data) throw new Error(errorMessage(error, 'Failed to pin model'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Model pinned')
      setSelectedAdapter('')
      queryClient.invalidateQueries({ queryKey: ['model-pin', orgId, capabilityId] })
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const unpinMutation = useMutation({
    mutationFn: async () => {
      const { error } = await api.DELETE(
        '/api/v1/organizations/{id}/capabilities/{capabilityID}/model-pin',
        { params: { path: { id: orgId!, capabilityID: capabilityId } } },
      )
      if (error) throw new Error(errorMessage(error, 'Failed to unpin'))
    },
    onSuccess: () => {
      toast.success('Model unpinned')
      queryClient.invalidateQueries({ queryKey: ['model-pin', orgId, capabilityId] })
    },
    onError: (e: Error) => toast.error(e.message),
  })

  if (!orgId) {
    return (
      <p className="text-sm text-muted-foreground">
        Select an organization to manage model adapters.
      </p>
    )
  }

  const pin = pinQuery.data
  const adapters = adaptersQuery.data ?? []
  const pinnedAdapter = adapters.find((a) => a.id === pin?.adapter_id)

  return (
    <div className="space-y-6">
      <section className="rounded-lg border border-border p-4">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-foreground">Pinned model</h3>
          {pin ? <UnpinButton onConfirm={() => unpinMutation.mutate()} /> : null}
        </div>
        {pin ? (
          <dl className="mt-3 grid grid-cols-1 gap-2 text-sm sm:grid-cols-3">
            <div>
              <dt className="text-muted-foreground">Adapter</dt>
              <dd className="font-medium">{pinnedAdapter?.name ?? '—'}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">Provider</dt>
              <dd className="font-medium">{pin.provider}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">Model identifier</dt>
              <dd className="font-mono text-xs">{pin.model_identifier}</dd>
            </div>
          </dl>
        ) : (
          <p className="mt-2 text-sm text-muted-foreground">
            No model pinned. Pick an adapter below to bind the exact model that serves this
            capability.
          </p>
        )}
      </section>

      <section className="rounded-lg border border-border p-4">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-foreground">Register / pin an adapter</h3>
          <Button variant="outline" size="sm" onClick={() => setCreateOpen(true)}>
            New adapter
          </Button>
        </div>
        {adapters.length === 0 ? (
          <p className="mt-2 text-sm text-muted-foreground">
            No adapters registered for this organization yet.
          </p>
        ) : (
          <div className="mt-3 flex items-end gap-2">
            <div className="flex-1">
              <Label htmlFor="pin-adapter">Adapter</Label>
              <Select value={selectedAdapter} onValueChange={setSelectedAdapter}>
                <SelectTrigger id="pin-adapter">
                  <SelectValue placeholder="Choose an adapter…" />
                </SelectTrigger>
                <SelectContent>
                  {adapters.map((a) => (
                    <SelectItem key={a.id} value={a.id} disabled={a.deprecated}>
                      {a.name} · {a.provider} · {a.model_identifier}
                      {a.deprecated ? ' (deprecated)' : ''}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <Button
              disabled={!selectedAdapter || pinMutation.isPending}
              onClick={() => pinMutation.mutate(selectedAdapter)}
            >
              Pin
            </Button>
          </div>
        )}
      </section>

      <CreateAdapterDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        orgId={orgId}
        onCreated={() => queryClient.invalidateQueries({ queryKey: ['model-adapters', orgId] })}
      />
    </div>
  )
}

function UnpinButton({ onConfirm }: { onConfirm: () => void }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
        Unpin
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title="Unpin model?"
        description="The capability will have no model behind it and cannot serve until a new model is pinned."
        confirmLabel="Unpin"
        onConfirm={() => {
          onConfirm()
          setOpen(false)
        }}
      />
    </>
  )
}

function CreateAdapterDialog({
  open,
  onOpenChange,
  orgId,
  onCreated,
}: {
  open: boolean
  onOpenChange: (v: boolean) => void
  orgId: string
  onCreated: () => void
}) {
  const [name, setName] = useState('')
  const [provider, setProvider] = useState<ModelAdapterProvider>('anthropic')
  const [modelId, setModelId] = useState('')
  const [baseUrl, setBaseUrl] = useState('')
  const [secretId, setSecretId] = useState('')
  const [inCost, setInCost] = useState('')
  const [outCost, setOutCost] = useState('')

  const reset = () => {
    setName('')
    setProvider('anthropic')
    setModelId('')
    setBaseUrl('')
    setSecretId('')
    setInCost('')
    setOutCost('')
  }

  const createMutation = useMutation({
    mutationFn: async () => {
      const body: ModelAdapter | Record<string, unknown> = {
        name,
        provider,
        model_identifier: modelId,
        config: {
          ...(baseUrl ? { base_url: baseUrl } : {}),
          ...(inCost ? { input_cost_per_million: Number(inCost) } : {}),
          ...(outCost ? { output_cost_per_million: Number(outCost) } : {}),
        },
        ...(secretId ? { secret_id: secretId } : {}),
        enabled: true,
      }
      const { data, error } = await api.POST('/api/v1/organizations/{id}/model-adapters', {
        params: { path: { id: orgId } },
        body: body as never,
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to create adapter'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Adapter registered')
      reset()
      onOpenChange(false)
      onCreated()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Register model adapter</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div>
            <Label htmlFor="adapter-name">Name</Label>
            <Input id="adapter-name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div>
            <Label htmlFor="adapter-provider">Provider</Label>
            <Select value={provider} onValueChange={(v) => setProvider(v as ModelAdapterProvider)}>
              <SelectTrigger id="adapter-provider">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {PROVIDERS.map((p) => (
                  <SelectItem key={p} value={p}>
                    {p}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div>
            <Label htmlFor="adapter-model">Model identifier (exact, not "latest")</Label>
            <Input
              id="adapter-model"
              value={modelId}
              onChange={(e) => setModelId(e.target.value)}
              placeholder="claude-opus-4-8"
            />
          </div>
          {provider === 'selfhosted' ? (
            <div>
              <Label htmlFor="adapter-baseurl">Base URL</Label>
              <Input
                id="adapter-baseurl"
                value={baseUrl}
                onChange={(e) => setBaseUrl(e.target.value)}
                placeholder="https://inference.internal/v1"
              />
            </div>
          ) : null}
          {providerNeedsKey(provider) ? (
            <div>
              <Label htmlFor="adapter-key">API key secret</Label>
              <SecretPicker orgId={orgId} type="llm_api_key" value={secretId} onChange={setSecretId} />
            </div>
          ) : null}
          <div className="grid grid-cols-2 gap-2">
            <div>
              <Label htmlFor="adapter-incost">Input $/1M tokens</Label>
              <Input
                id="adapter-incost"
                value={inCost}
                onChange={(e) => setInCost(e.target.value)}
                inputMode="decimal"
              />
            </div>
            <div>
              <Label htmlFor="adapter-outcost">Output $/1M tokens</Label>
              <Input
                id="adapter-outcost"
                value={outCost}
                onChange={(e) => setOutCost(e.target.value)}
                inputMode="decimal"
              />
            </div>
          </div>
        </div>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">Cancel</Button>
          </DialogClose>
          <Button
            disabled={!name || !modelId || createMutation.isPending}
            onClick={() => createMutation.mutate()}
          >
            Register
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

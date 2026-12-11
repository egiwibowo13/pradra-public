import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, errorDetails, errorMessage } from '../../../api/client'
import { Button } from '../../../components/ui/button'
import { Input } from '../../../components/ui/input'
import { Label } from '../../../components/ui/label'
import { StatusBadge } from '../../../components/ui/StatusBadge'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../../../components/ui/dialog'
import { toast } from '../../../stores/toast'
import type { PromptVersion } from '../../../features/generative/generative'

export function PromptsTab({ capabilityId }: { capabilityId: string }) {
  const queryClient = useQueryClient()
  const [addOpen, setAddOpen] = useState(false)
  const [diffFrom, setDiffFrom] = useState<number | ''>('')
  const [diffTo, setDiffTo] = useState<number | ''>('')

  const listQuery = useQuery({
    queryKey: ['prompts', capabilityId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/capabilities/{id}/prompts', {
        params: { path: { id: capabilityId }, query: { page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load prompt versions')
      return data.data ?? []
    },
  })

  const invalidate = () => {
    queryClient.invalidateQueries({ queryKey: ['prompts', capabilityId] })
  }

  // Activation goes through the acceptance gate: a version that has not passed
  // its golden-set evaluation cannot be deployed. We check the gate first and
  // explain the block, rather than firing a POST that the backend 422s anyway —
  // the deploy button must never silently ship an unevaluated prompt.
  const activateMutation = useMutation({
    mutationFn: async (version: number) => {
      const gate = await api.GET('/api/v1/capabilities/{id}/eval-gate', {
        params: { path: { id: capabilityId }, query: { prompt_version: version } },
      })
      if (gate.data && gate.data.data && gate.data.data.passed === false) {
        const reason =
          gate.data.data.checks
            ?.filter((c) => !c.passed)
            .map((c) => c.reason)
            .filter(Boolean)
            .join('; ') || 'this version has not passed its evaluation gate'
        throw new Error(`Cannot deploy: ${reason}`)
      }
      const { data, error } = await api.POST(
        '/api/v1/capabilities/{id}/prompts/{version}/activate',
        { params: { path: { id: capabilityId, version } } },
      )
      if (error || !data) {
        const details = errorDetails(error)
        throw new Error(details[0] || errorMessage(error, 'Failed to activate'))
      }
      return data.data
    },
    onSuccess: () => {
      toast.success('Prompt version deployed')
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const deactivateMutation = useMutation({
    mutationFn: async () => {
      const { error } = await api.POST('/api/v1/capabilities/{id}/prompts/deactivate', {
        params: { path: { id: capabilityId } },
      })
      if (error) throw new Error(errorMessage(error, 'Failed to deactivate'))
    },
    onSuccess: () => {
      toast.success('Prompt deactivated')
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const versions = listQuery.data ?? []
  const hasActive = versions.some((v) => v.active)

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h3 className="text-sm font-semibold text-foreground">Prompt versions</h3>
        <div className="flex gap-2">
          {hasActive ? (
            <Button
              variant="outline"
              size="sm"
              disabled={deactivateMutation.isPending}
              onClick={() => deactivateMutation.mutate()}
            >
              Deactivate serving
            </Button>
          ) : null}
          <Button size="sm" onClick={() => setAddOpen(true)}>
            New version
          </Button>
        </div>
      </div>

      {versions.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          No prompt versions yet. Create one to configure how this capability is prompted.
        </p>
      ) : (
        <ul className="space-y-2">
          {versions.map((v) => (
            <PromptRow
              key={v.id}
              version={v}
              onActivate={() => activateMutation.mutate(v.version)}
              activating={activateMutation.isPending}
            />
          ))}
        </ul>
      )}

      {/* Diff two versions */}
      {versions.length >= 2 ? (
        <DiffPanel
          capabilityId={capabilityId}
          versions={versions}
          from={diffFrom}
          to={diffTo}
          setFrom={setDiffFrom}
          setTo={setDiffTo}
        />
      ) : null}

      <AddPromptDialog
        open={addOpen}
        onOpenChange={setAddOpen}
        capabilityId={capabilityId}
        onCreated={invalidate}
      />
    </div>
  )
}

function PromptRow({
  version,
  onActivate,
  activating,
}: {
  version: PromptVersion
  onActivate: () => void
  activating: boolean
}) {
  const [expanded, setExpanded] = useState(false)
  const cfg = version.generation_config ?? {}
  return (
    <li className="rounded-lg border border-border p-3">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2">
          <span className="font-medium">v{version.version}</span>
          {version.active ? <StatusBadge status="active" /> : <StatusBadge status="draft" />}
        </div>
        <div className="flex gap-2">
          <Button variant="ghost" size="sm" onClick={() => setExpanded((e) => !e)}>
            {expanded ? 'Hide' : 'View'}
          </Button>
          {!version.active ? (
            <Button size="sm" disabled={activating} onClick={onActivate}>
              Deploy
            </Button>
          ) : null}
        </div>
      </div>
      {expanded ? (
        <div className="mt-3 space-y-2 text-sm">
          {version.system_prompt ? (
            <div>
              <div className="text-xs text-muted-foreground">System prompt</div>
              <pre className="mt-1 whitespace-pre-wrap rounded bg-muted p-2 text-xs">
                {version.system_prompt}
              </pre>
            </div>
          ) : null}
          <div>
            <div className="text-xs text-muted-foreground">Template</div>
            <pre className="mt-1 whitespace-pre-wrap rounded bg-muted p-2 text-xs">
              {version.template}
            </pre>
          </div>
          <div className="text-xs text-muted-foreground">
            temperature: {cfg.temperature ?? 'default'} · max_tokens: {cfg.max_tokens || 'default'}
            {cfg.stop?.length ? ` · stop: ${cfg.stop.join(', ')}` : ''}
          </div>
        </div>
      ) : null}
    </li>
  )
}

function DiffPanel({
  capabilityId,
  versions,
  from,
  to,
  setFrom,
  setTo,
}: {
  capabilityId: string
  versions: PromptVersion[]
  from: number | ''
  to: number | ''
  setFrom: (v: number | '') => void
  setTo: (v: number | '') => void
}) {
  const diffQuery = useQuery({
    enabled: from !== '' && to !== '' && from !== to,
    queryKey: ['prompt-diff', capabilityId, from, to],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/capabilities/{id}/prompt-diff', {
        params: { path: { id: capabilityId }, query: { from: from as number, to: to as number } },
      })
      if (error || !data) throw new Error('Failed to diff prompts')
      return data.data
    },
  })

  const opClass: Record<string, string> = {
    insert: 'bg-success-bg text-success-fg',
    delete: 'bg-danger-bg text-danger-fg',
    equal: 'text-muted-foreground',
  }
  const opSign: Record<string, string> = { insert: '+', delete: '-', equal: ' ' }

  return (
    <section className="rounded-lg border border-border p-4">
      <h3 className="text-sm font-semibold text-foreground">Compare versions</h3>
      <div className="mt-2 flex items-center gap-2 text-sm">
        <select
          className="rounded border border-input bg-background px-2 py-1"
          value={from}
          onChange={(e) => setFrom(e.target.value ? Number(e.target.value) : '')}
        >
          <option value="">from…</option>
          {versions.map((v) => (
            <option key={v.id} value={v.version}>
              v{v.version}
            </option>
          ))}
        </select>
        <span className="text-muted-foreground">→</span>
        <select
          className="rounded border border-input bg-background px-2 py-1"
          value={to}
          onChange={(e) => setTo(e.target.value ? Number(e.target.value) : '')}
        >
          <option value="">to…</option>
          {versions.map((v) => (
            <option key={v.id} value={v.version}>
              v{v.version}
            </option>
          ))}
        </select>
      </div>
      {diffQuery.data ? (
        <pre className="mt-3 overflow-x-auto rounded bg-muted p-2 text-xs leading-relaxed">
          {diffQuery.data.lines.map((l, i) => (
            <div key={i} className={opClass[l.op] ?? ''}>
              {opSign[l.op] ?? ' '} {l.text}
            </div>
          ))}
        </pre>
      ) : null}
    </section>
  )
}

function AddPromptDialog({
  open,
  onOpenChange,
  capabilityId,
  onCreated,
}: {
  open: boolean
  onOpenChange: (v: boolean) => void
  capabilityId: string
  onCreated: () => void
}) {
  const [template, setTemplate] = useState('')
  const [systemPrompt, setSystemPrompt] = useState('')
  const [temperature, setTemperature] = useState('')
  const [maxTokens, setMaxTokens] = useState('')

  // The declared input fields ARE the placeholders a template may reference:
  // {{field}} is a data hole bound to a field the caller supplies in the
  // `inputs` object at predict time. Surfacing them here removes the guesswork
  // the label alone left (a user who missed the create wizard had no way to
  // know which names are valid).
  const fieldsQuery = useQuery({
    enabled: open,
    queryKey: ['capability-input-fields', capabilityId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/capabilities/{id}', {
        params: { path: { id: capabilityId } },
      })
      if (error || !data?.data) throw new Error('Failed to load input fields')
      const inputs = (data.data.input_schema?.inputs ?? []) as Array<{ name?: string }>
      return inputs.map((f) => f.name).filter((n): n is string => !!n)
    },
  })
  const inputFields = fieldsQuery.data ?? []

  const insertField = (name: string) => {
    const token = `{{${name}}}`
    setTemplate((t) => (t ? `${t}${t.endsWith('\n') || t.endsWith(' ') ? '' : ' '}${token}` : token))
  }

  const reset = () => {
    setTemplate('')
    setSystemPrompt('')
    setTemperature('')
    setMaxTokens('')
  }

  const createMutation = useMutation({
    mutationFn: async () => {
      const generation_config: Record<string, unknown> = {}
      if (temperature !== '') generation_config.temperature = Number(temperature)
      if (maxTokens !== '') generation_config.max_tokens = Number(maxTokens)
      const { data, error } = await api.POST('/api/v1/capabilities/{id}/prompts', {
        params: { path: { id: capabilityId } },
        body: {
          template,
          ...(systemPrompt ? { system_prompt: systemPrompt } : {}),
          generation_config,
        },
      })
      if (error || !data) {
        const details = errorDetails(error)
        throw new Error(details[0] || errorMessage(error, 'Failed to create version'))
      }
      return data.data
    },
    onSuccess: () => {
      toast.success('Prompt version created')
      reset()
      onOpenChange(false)
      onCreated()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>New prompt version</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div>
            <Label htmlFor="prompt-system">System prompt (optional)</Label>
            <textarea
              id="prompt-system"
              className="w-full rounded-md border border-input bg-background p-2 font-mono text-xs"
              rows={2}
              value={systemPrompt}
              onChange={(e) => setSystemPrompt(e.target.value)}
            />
          </div>
          <div>
            <Label htmlFor="prompt-template">
              Template — use {'{{field}}'} to reference declared input fields
            </Label>
            <textarea
              id="prompt-template"
              className="w-full rounded-md border border-input bg-background p-2 font-mono text-xs"
              rows={5}
              value={template}
              onChange={(e) => setTemplate(e.target.value)}
              placeholder="Summarize the following document:\n\n{{document}}"
            />
            {inputFields.length > 0 ? (
              <div className="mt-2">
                <div className="text-xs text-muted-foreground">
                  Input fields (click to insert) — value is supplied per request in the{' '}
                  <code className="rounded bg-muted px-1">inputs</code> object at predict time:
                </div>
                <div className="mt-1 flex flex-wrap gap-1">
                  {inputFields.map((name) => (
                    <button
                      key={name}
                      type="button"
                      onClick={() => insertField(name)}
                      className="rounded border border-border bg-muted px-2 py-0.5 font-mono text-xs hover:bg-accent"
                    >
                      {`{{${name}}}`}
                    </button>
                  ))}
                </div>
              </div>
            ) : (
              <p className="mt-2 text-xs text-muted-foreground">
                No input fields declared yet. A {'{{field}}'} placeholder must match a field on
                this capability's input schema (set in the create wizard or the Contract editor);
                its value is supplied per request in the{' '}
                <code className="rounded bg-muted px-1">inputs</code> object at predict time.
              </p>
            )}
          </div>
          <div className="grid grid-cols-2 gap-2">
            <div>
              <Label htmlFor="prompt-temp">Temperature (0–2)</Label>
              <Input
                id="prompt-temp"
                value={temperature}
                onChange={(e) => setTemperature(e.target.value)}
                inputMode="decimal"
                placeholder="default"
              />
            </div>
            <div>
              <Label htmlFor="prompt-maxtok">Max tokens</Label>
              <Input
                id="prompt-maxtok"
                value={maxTokens}
                onChange={(e) => setMaxTokens(e.target.value)}
                inputMode="numeric"
                placeholder="default"
              />
            </div>
          </div>
          <p className="text-xs text-muted-foreground">
            A new version is a draft. It must pass evaluation before it can be deployed.
          </p>
        </div>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">Cancel</Button>
          </DialogClose>
          <Button disabled={!template || createMutation.isPending} onClick={() => createMutation.mutate()}>
            Create version
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

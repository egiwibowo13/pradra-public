import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FieldError } from '../../api/client'
import { ChipInput } from '../../components/ui/ChipInput'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '../../components/ui/tabs'
import { Switch } from '../../components/ui/switch'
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
import { SecretPicker } from '../../components/secrets/SecretPicker'
import {
  BACKING_LABELS,
  SIDE_EFFECT_LABELS,
  TRANSPORT_LABELS,
  createAgentTool,
  deleteAgentTool,
  httpsUrlError,
  isManagedBySdk,
  listAgentTools,
  routingChipErrors,
  routingSummary,
  toolPoolName,
  toolTransport,
  toolWebhookSecretId,
  toolWebhookTimeout,
  toolWebhookURL,
  updateAgentTool,
  type AgentSideEffectClass,
  type AgentTool,
  type AgentToolBacking,
  type AgentToolUpsert,
  type ToolTransport,
} from '../../features/agenttool/agenttool'
import { AppContextsTab } from './AppContextsTab'
import { listToolWorkerPools } from '../../features/toolworker/toolworker'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'

const SIDE_EFFECTS: AgentSideEffectClass[] = ['read_only', 'reversible_write', 'consequential']
const BACKINGS: AgentToolBacking[] = ['native', 'connector', 'plugin', 'external']
const TRANSPORTS: ToolTransport[] = ['worker', 'webhook']

// AgentToolsPage is the org-scoped tool registry (P-160): register a tool
// once here with its typed schema, side-effect class, and backing, then grant
// it to individual agent capabilities from the capability detail page. There
// is no "all tools" — a tool exists here but calls nothing until granted.
//
// An `external` tool runs the developer's own code (P-201/P-206). A worker
// tool normally registers itself from the SDK manifest; a WEBHOOK tool has no
// manifest at all, so this page is its only human route.
export function AgentToolsPage() {
  const orgId = useContextStore((s) => s.organizationId)
  const queryClient = useQueryClient()
  const [formFor, setFormFor] = useState<AgentTool | null | undefined>(undefined)
  const [deleteFor, setDeleteFor] = useState<AgentTool | null>(null)

  const toolsQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['agent-tools', orgId],
    queryFn: () => listAgentTools(orgId!),
  })

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ['agent-tools', orgId] })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteAgentTool(orgId!, id),
    onSuccess: () => {
      toast.success('Tool deleted')
      setDeleteFor(null)
      invalidate()
    },
    onError: (e: Error) => {
      toast.error(e.message)
      setDeleteFor(null)
    },
  })

  if (!orgId) {
    return (
      <MissingWorkspaceNotice message="Select an organization in the top bar to manage the agent tool registry." />
    )
  }

  const columns: Column<AgentTool>[] = [
    {
      key: 'name',
      header: 'Name',
      render: (t) => (
        <div className="flex items-center gap-2">
          <span className="font-medium">{t.name}</span>
          {isManagedBySdk(t) ? (
            <span
              className="border-border text-muted-foreground rounded-full border px-1.5 py-0.5 text-xs"
              title="Defined by a worker manifest; edits here would be overwritten on the next registration."
            >
              managed by worker
            </span>
          ) : null}
        </div>
      ),
    },
    {
      key: 'side_effect',
      header: 'Side effect',
      className: 'text-muted-foreground',
      render: (t) => SIDE_EFFECT_LABELS[t.side_effect_class],
    },
    { key: 'backing', header: 'Backing', className: 'text-muted-foreground', render: (t) => BACKING_LABELS[t.backing] },
    {
      key: 'transport',
      header: 'Runs in',
      className: 'text-muted-foreground',
      // "Where does this execute" at a glance: an external tool runs in the
      // developer's own code, everything else inside Pradra.
      render: (t) => {
        const transport = toolTransport(t)
        if (!transport) return '—'
        return transport === 'worker'
          ? `Worker pool · ${toolPoolName(t) || '—'}`
          : `Webhook · ${toolWebhookURL(t) || '—'}`
      },
    },
    {
      key: 'routing',
      header: 'Routing',
      className: 'text-muted-foreground',
      // Why a tool is or is not OFFERED to the model (P-206). Never why it is
      // allowed — see the note under the table.
      render: (t) => routingSummary(t.routing),
    },
    { key: 'cost', header: 'Cost weight', className: 'text-muted-foreground tabular-nums', render: (t) => t.cost_weight },
    { key: 'status', header: 'Status', className: 'text-muted-foreground', render: (t) => t.status },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (t) => (
        <div className="flex justify-end gap-1">
          {/* An sdk tool opens the same dialog read-only rather than not
              opening at all: its routing is exactly what someone debugging
              "why wasn't my tool offered" needs to read. */}
          <Button
            size="sm"
            variant="ghost"
            title={
              isManagedBySdk(t)
                ? 'Defined by the worker manifest — change it in your code and re-register.'
                : undefined
            }
            onClick={() => setFormFor(t)}
          >
            {isManagedBySdk(t) ? 'View' : 'Edit'}
          </Button>
          <Button size="sm" variant="ghost" onClick={() => setDeleteFor(t)}>
            Delete
          </Button>
        </div>
      ),
    },
  ]

  return (
    <div className="space-y-6">
      <PageHeader
        title="Agent Tools"
        description={
          <>
            Typed, side-effect-classified functions an agent may call. Register once here, then grant
            individually to each agent capability — never "all tools".
          </>
        }
        actions={<Button onClick={() => setFormFor(null)}>New tool</Button>}
      />

      <Tabs defaultValue="tools">
        <TabsList>
          <TabsTrigger value="tools">Tools</TabsTrigger>
          <TabsTrigger value="contexts">App contexts</TabsTrigger>
        </TabsList>
        <TabsContent value="tools" className="space-y-3">
          <DataTable
            columns={columns}
            rows={toolsQuery.data}
            rowKey={(t) => t.id}
            isLoading={toolsQuery.isLoading}
            isError={toolsQuery.isError}
            emptyTitle="No agent tools yet"
            emptyDescription="Register a native, connector, plugin or external tool, then grant it to an agent capability."
          />
          {/* The single most misread thing on this page. Routing decides what
              is ADVERTISED to the model each run, never what may execute — a
              tool with no keywords is still callable by name and still refused
              or allowed by exactly the same allowlist. */}
          <p className="text-muted-foreground text-xs">
            Routing decides which tools are <strong>offered</strong> to the model, not which may
            run. A tool that was not offered is still callable by name and is still gated by the
            same grant, RBAC and side-effect checks.
          </p>
        </TabsContent>
        <TabsContent value="contexts">
          <AppContextsTab orgId={orgId} />
        </TabsContent>
      </Tabs>

      <ToolFormDialog
        orgId={orgId}
        tool={formFor}
        open={formFor !== undefined}
        onOpenChange={(v) => !v && setFormFor(undefined)}
        onSaved={invalidate}
      />

      <ConfirmDialog
        open={!!deleteFor}
        onOpenChange={(v) => !v && setDeleteFor(null)}
        title={`Delete "${deleteFor?.name}"?`}
        description="Existing grants stop resolving; the tool is no longer callable by any agent."
        confirmLabel="Delete"
        danger
        onConfirm={() => deleteFor && deleteMutation.mutate(deleteFor.id)}
      />
    </div>
  )
}

function ToolFormDialog({
  orgId,
  tool,
  open,
  onOpenChange,
  onSaved,
}: {
  orgId: string
  // null = create, a tool = edit, undefined = closed.
  tool: AgentTool | null | undefined
  open: boolean
  onOpenChange: (v: boolean) => void
  onSaved: () => void
}) {
  const editing = !!tool
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [sideEffect, setSideEffect] = useState<AgentSideEffectClass>('read_only')
  const [costWeight, setCostWeight] = useState('1')
  const [permission, setPermission] = useState('')
  const [backing, setBacking] = useState<AgentToolBacking>('native')
  const [nativeKind, setNativeKind] = useState<'predict' | 'dataset_stats'>('dataset_stats')
  const [targetCapabilityId, setTargetCapabilityId] = useState('')
  const [connectorId, setConnectorId] = useState('')
  const [pluginName, setPluginName] = useState('')
  const [transport, setTransport] = useState<ToolTransport>('worker')
  const [poolName, setPoolName] = useState('')
  const [webhookUrl, setWebhookUrl] = useState('')
  const [secretId, setSecretId] = useState('')
  const [timeoutSeconds, setTimeoutSeconds] = useState('')
  const [keywords, setKeywords] = useState<string[]>([])
  const [patterns, setPatterns] = useState<string[]>([])
  const [priority, setPriority] = useState('0')
  const [fallback, setFallback] = useState(false)
  const [keywordErrors, setKeywordErrors] = useState<Record<number, string>>({})
  const [patternErrors, setPatternErrors] = useState<Record<number, string>>({})
  const [urlError, setUrlError] = useState('')
  const [formError, setFormError] = useState('')
  const [seededFor, setSeededFor] = useState<string | null>(null)

  // Read-only is derived from the tool itself, not from a caller-passed flag:
  // an sdk tool's definition belongs to the worker manifest (fence D2), and a
  // flag is something a future call site can forget to pass.
  const readOnly = !!tool && isManagedBySdk(tool)

  const poolsQuery = useQuery({
    // Only fetched once the form actually needs it.
    enabled: open && backing === 'external' && transport === 'worker',
    queryKey: ['tool-worker-pools', orgId],
    queryFn: () => listToolWorkerPools(orgId),
  })
  const pools = poolsQuery.data ?? []

  const seedKey = tool?.id ?? 'new'
  if (open && seededFor !== seedKey) {
    setSeededFor(seedKey)
    setName(tool?.name ?? '')
    setDescription(tool?.description ?? '')
    setSideEffect(tool?.side_effect_class ?? 'read_only')
    setCostWeight(String(tool?.cost_weight ?? 1))
    setPermission(tool?.permission ?? '')
    setBacking(tool?.backing ?? 'native')
    const ref = (tool?.backing_ref ?? {}) as Record<string, unknown>
    setNativeKind(ref.kind === 'predict' ? 'predict' : 'dataset_stats')
    setTargetCapabilityId(typeof ref.capability_id === 'string' ? ref.capability_id : '')
    setConnectorId(typeof ref.connector_id === 'string' ? ref.connector_id : '')
    setPluginName(typeof ref.name === 'string' ? ref.name : '')
    setTransport(tool ? (toolTransport(tool) ?? 'worker') : 'worker')
    setPoolName(tool ? toolPoolName(tool) : '')
    setWebhookUrl(tool ? toolWebhookURL(tool) : '')
    setSecretId(tool ? toolWebhookSecretId(tool) : '')
    setTimeoutSeconds(tool ? toolWebhookTimeout(tool) : '')
    setKeywords(tool?.routing?.keywords ?? [])
    setPatterns(tool?.routing?.patterns ?? [])
    setPriority(String(tool?.routing?.priority ?? 0))
    setFallback(!!tool?.routing?.fallback)
    setKeywordErrors({})
    setPatternErrors({})
    setUrlError('')
    setFormError('')
  }

  const close = () => {
    setSeededFor(null)
    onOpenChange(false)
  }

  const buildBackingRef = (): Record<string, unknown> => {
    switch (backing) {
      case 'native':
        return nativeKind === 'predict'
          ? { kind: 'predict', capability_id: targetCapabilityId.trim() }
          : { kind: 'dataset_stats' }
      case 'connector':
        return { connector_id: connectorId.trim() }
      case 'plugin':
        return { name: pluginName.trim() }
      case 'external':
        if (transport === 'worker') return { transport: 'worker', pool: poolName }
        return {
          transport: 'webhook',
          url: webhookUrl.trim(),
          secret_id: secretId,
          // Omitted rather than sent as 0 when blank — the server's own
          // default is what "unset" means.
          ...(timeoutSeconds.trim() ? { timeout_seconds: Number(timeoutSeconds) } : {}),
        }
    }
  }

  const mutation = useMutation({
    mutationFn: () => {
      const body: AgentToolUpsert = {
        name: name.trim(),
        description,
        side_effect_class: sideEffect,
        cost_weight: Number(costWeight) || 0,
        permission: permission.trim() || undefined,
        backing,
        backing_ref: buildBackingRef(),
        // Sent on every save, including a create: routing is part of the tool
        // definition, and an upsert that omits it clears it.
        routing: {
          keywords,
          patterns,
          priority: Number(priority) || 0,
          fallback,
        },
      }
      if (!tool) return createAgentTool(orgId, body)
      // An upsert REPLACES the row, so anything this form does not edit has to
      // be echoed back or the save quietly drops it: the typed schemas and the
      // enabled/disabled state.
      return updateAgentTool(orgId, tool.id, {
        ...body,
        input_schema: tool.input_schema,
        output_schema: tool.output_schema,
        status: tool.status,
      })
    },
    onSuccess: () => {
      toast.success(editing ? 'Tool updated' : 'Tool created')
      close()
      onSaved()
    },
    // A refused webhook URL (private, loopback, link-local or metadata
    // address) comes back 422 from the server. Show it on the field it belongs
    // to rather than as a generic failure.
    onError: (e: Error) => {
      // A rejected regex is reported per index, so it lands on the chip that
      // failed to compile — "invalid regular expression" against the whole
      // field leaves eight patterns to re-read by eye.
      const details = e instanceof FieldError ? e.details : []
      const kwErrs = routingChipErrors(details, 'keywords')
      const patErrs = routingChipErrors(details, 'patterns')
      setKeywordErrors(kwErrs)
      setPatternErrors(patErrs)
      if (Object.keys(kwErrs).length > 0 || Object.keys(patErrs).length > 0) return
      if (backing === 'external' && transport === 'webhook' && /url/i.test(e.message)) {
        setUrlError(e.message)
        return
      }
      setFormError(e.message)
    },
  })

  const externalReady =
    transport === 'worker'
      ? poolName.length > 0
      : !httpsUrlError(webhookUrl) && secretId.length > 0

  const canSubmit =
    !!name.trim() &&
    (backing !== 'native' || nativeKind !== 'predict' || targetCapabilityId.trim().length > 0) &&
    (backing !== 'connector' || connectorId.trim().length > 0) &&
    (backing !== 'plugin' || pluginName.trim().length > 0) &&
    (backing !== 'external' || externalReady)

  const submit = () => {
    if (backing === 'external' && transport === 'webhook') {
      const err = httpsUrlError(webhookUrl)
      setUrlError(err)
      if (err) return
    }
    mutation.mutate()
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(v) => {
        if (!v) setSeededFor(null)
        onOpenChange(v)
      }}
    >
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            {readOnly ? 'Agent tool' : editing ? 'Edit agent tool' : 'New agent tool'}
          </DialogTitle>
        </DialogHeader>
        {readOnly ? (
          <p className="border-border bg-muted/50 rounded-md border p-3 text-xs">
            <strong>Managed by a worker manifest.</strong> This tool's definition — including its
            routing — comes from your code and is re-applied on every deploy, so it is shown here
            read-only. Change it in the manifest and re-register.
          </p>
        ) : null}
        {/* A native fieldset, not per-control flags: it disables everything it
            contains, so a control added later is read-only by default rather
            than editable until someone remembers. */}
        <fieldset disabled={readOnly} className="min-w-0 space-y-3">
          <div>
            <Label htmlFor="tool-name">Name</Label>
            <Input id="tool-name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div>
            <Label htmlFor="tool-desc">Description</Label>
            <Input id="tool-desc" value={description} onChange={(e) => setDescription(e.target.value)} />
          </div>
          <div>
            <Label htmlFor="tool-side-effect">Side effect class</Label>
            <Select value={sideEffect} onValueChange={(v) => setSideEffect(v as AgentSideEffectClass)}>
              <SelectTrigger id="tool-side-effect">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {SIDE_EFFECTS.map((s) => (
                  <SelectItem key={s} value={s}>
                    {SIDE_EFFECT_LABELS[s]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <Label htmlFor="tool-cost">Cost weight</Label>
              <Input
                id="tool-cost"
                type="number"
                min={0}
                value={costWeight}
                onChange={(e) => setCostWeight(e.target.value)}
              />
            </div>
            <div>
              <Label htmlFor="tool-permission">Permission (optional)</Label>
              <Input
                id="tool-permission"
                placeholder="action:resource"
                value={permission}
                onChange={(e) => setPermission(e.target.value)}
              />
            </div>
          </div>
          <div>
            <Label htmlFor="tool-backing">Backing</Label>
            <Select value={backing} onValueChange={(v) => setBacking(v as AgentToolBacking)}>
              <SelectTrigger id="tool-backing">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {BACKINGS.map((b) => (
                  <SelectItem key={b} value={b}>
                    {BACKING_LABELS[b]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {backing === 'native' ? (
            <div className="space-y-3 rounded-md border border-border p-3">
              <Select value={nativeKind} onValueChange={(v) => setNativeKind(v as typeof nativeKind)}>
                <SelectTrigger aria-label="Native kind">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="dataset_stats">Dataset statistics</SelectItem>
                  <SelectItem value="predict">Predict another capability</SelectItem>
                </SelectContent>
              </Select>
              {nativeKind === 'predict' ? (
                <div>
                  <Label htmlFor="tool-target-cap">Target capability ID</Label>
                  <Input
                    id="tool-target-cap"
                    value={targetCapabilityId}
                    onChange={(e) => setTargetCapabilityId(e.target.value)}
                  />
                </div>
              ) : null}
            </div>
          ) : backing === 'connector' ? (
            <div>
              <Label htmlFor="tool-connector-id">Connector ID</Label>
              <Input id="tool-connector-id" value={connectorId} onChange={(e) => setConnectorId(e.target.value)} />
            </div>
          ) : backing === 'plugin' ? (
            <div>
              <Label htmlFor="tool-plugin-name">Plugin name</Label>
              <Input id="tool-plugin-name" value={pluginName} onChange={(e) => setPluginName(e.target.value)} />
            </div>
          ) : (
            <div className="space-y-3 rounded-md border border-border p-3">
              <div>
                <Label htmlFor="tool-transport">Transport</Label>
                <Select value={transport} onValueChange={(v) => setTransport(v as ToolTransport)}>
                  <SelectTrigger id="tool-transport">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {TRANSPORTS.map((t) => (
                      <SelectItem key={t} value={t}>
                        {TRANSPORT_LABELS[t]}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              {transport === 'worker' ? (
                <div>
                  <Label htmlFor="tool-pool">Worker pool</Label>
                  {/* Picked from the closed list rather than typed: the name is
                      resolved to a pool id at save, so a typo is a 404 the
                      operator only meets after filling in the whole form. */}
                  <Select value={poolName} onValueChange={setPoolName}>
                    <SelectTrigger id="tool-pool">
                      <SelectValue placeholder="Choose a pool…" />
                    </SelectTrigger>
                    <SelectContent>
                      {pools.map((p) => (
                        <SelectItem key={p.id} value={p.name}>
                          {p.name}
                          {p.status === 'disabled' ? ' · disabled' : ''}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {pools.length === 0 && !poolsQuery.isLoading ? (
                    <p className="text-muted-foreground mt-1 text-xs">
                      No pools yet — create one under Tool workers first.
                    </p>
                  ) : null}
                </div>
              ) : (
                <>
                  <div>
                    <Label htmlFor="tool-webhook-url">Endpoint URL</Label>
                    <Input
                      id="tool-webhook-url"
                      value={webhookUrl}
                      placeholder="https://api.example.com/pradra/tools"
                      aria-invalid={!!urlError}
                      onChange={(e) => {
                        setWebhookUrl(e.target.value)
                        setUrlError('')
                      }}
                    />
                    {urlError ? (
                      <p role="alert" className="text-destructive mt-1 text-xs">
                        {urlError}
                      </p>
                    ) : null}
                  </div>
                  <div>
                    <Label htmlFor="tool-webhook-secret" className="mb-0">
                      Signing secret
                    </Label>
                    <div className="mt-2">
                      {/* Mandatory: every request is HMAC-signed over
                          (timestamp, call_id, body). An unsigned webhook is an
                          open door onto the developer's code, so the server
                          refuses to store one. */}
                      <SecretPicker
                        orgId={orgId}
                        type="opaque"
                        triggerId="tool-webhook-secret"
                        value={secretId}
                        onChange={setSecretId}
                        placeholder="Choose a signing secret…"
                      />
                    </div>
                  </div>
                  <div>
                    <Label htmlFor="tool-webhook-timeout">Timeout (seconds, optional)</Label>
                    <Input
                      id="tool-webhook-timeout"
                      type="number"
                      min={1}
                      max={120}
                      placeholder="30"
                      value={timeoutSeconds}
                      onChange={(e) => setTimeoutSeconds(e.target.value)}
                    />
                  </div>
                </>
              )}
            </div>
          )}

          <div className="space-y-3 rounded-md border border-border p-3">
            <div>
              <p className="text-sm font-medium">Routing (optional)</p>
              <p className="text-muted-foreground mt-0.5 text-xs">
                Decides when this tool is <strong>offered</strong> to the model. Every granted
                tool's manifest costs tokens on every turn, so each run is offered a budgeted
                subset. Leaving this empty does not revoke anything — the tool still competes on
                its name and is still callable by name.
              </p>
            </div>
            <div>
              <Label htmlFor="tool-routing-keywords">Keywords</Label>
              <ChipInput
                id="tool-routing-keywords"
                values={keywords}
                onChange={setKeywords}
                errors={keywordErrors}
                disabled={readOnly}
                placeholder="refund, money back — Enter or comma to add"
              />
              <p className="text-muted-foreground mt-1 text-xs">
                Typo tolerance and prefix matching apply only to words of 4+ characters, so short
                forms (“po”, “vat”, “sku”) stay exact.
              </p>
            </div>
            <div>
              <Label htmlFor="tool-routing-patterns">Patterns (regular expressions)</Label>
              <ChipInput
                id="tool-routing-patterns"
                values={patterns}
                onChange={setPatterns}
                errors={patternErrors}
                disabled={readOnly}
                mono
                placeholder={'\\bORD-\\d+\\b'}
              />
              <p className="text-muted-foreground mt-1 text-xs">
                Compiled by the server at save; an invalid expression is refused here, never
                mid-run.
              </p>
            </div>
            <div className="grid grid-cols-2 items-end gap-3">
              <div>
                <Label htmlFor="tool-routing-priority">Priority</Label>
                <Input
                  id="tool-routing-priority"
                  type="number"
                  min={0}
                  max={1000}
                  value={priority}
                  disabled={readOnly}
                  onChange={(e) => setPriority(e.target.value)}
                />
              </div>
              <div className="flex items-center justify-between rounded-md border border-border p-2">
                <div className="min-w-0">
                  <p className="text-sm font-medium">Fallback</p>
                  <p className="text-muted-foreground text-xs">Offer when nothing scores.</p>
                </div>
                <Switch
                  aria-label="Fallback"
                  checked={fallback}
                  disabled={readOnly}
                  onCheckedChange={setFallback}
                />
              </div>
            </div>
          </div>

          {formError ? (
            <p role="alert" className="text-sm text-destructive">
              {formError}
            </p>
          ) : null}
        </fieldset>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">{readOnly ? 'Close' : 'Cancel'}</Button>
          </DialogClose>
          {readOnly ? null : (
            <Button disabled={!canSubmit || mutation.isPending} onClick={submit}>
              {editing ? 'Save' : 'Create'}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

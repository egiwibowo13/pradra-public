import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Pencil } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useForm } from 'react-hook-form'
import { Link, useParams } from 'react-router-dom'
import { z } from 'zod'
import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import { toast } from '../../stores/toast'
import { RetrainingSection } from './RetrainingSection'
import { AgentSection } from './agent/AgentSection'
import { GenerativeSection } from './generative/GenerativeSection'
import { isGenerativeType } from '../../features/generative/generative'
import { LifecycleRail, type RailStage } from '../../components/lifecycle'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '../../components/ui/tabs'
import { PageHeader } from '../../components/layout/PageHeader'

type AcceptanceOperator = components['schemas']['AcceptanceOperator']
type CapabilityStatus = components['schemas']['CapabilityStatus']

const OPERATORS: AcceptanceOperator[] = ['>=', '<=', '>', '<', '==']

// The AI Capability lifecycle stepper (CLAUDE.md §3), read-only. Retired is a
// terminal off-ramp — never a step to progress toward — so it is NOT here; it
// surfaces only as a banner when the capability is actually retired. Each step
// is advanced by an explicit action (Transition endpoint, P-198).
const CAP_STEPS: RailStage[] = [
  { key: 'draft', label: 'Draft' },
  { key: 'configured', label: 'Configured' },
  { key: 'trained', label: 'Trained' },
  { key: 'deployed', label: 'Deployed' },
  { key: 'monitored', label: 'Monitored' },
]
const STEP_ORDER = CAP_STEPS.map((s) => s.key)

const settingsSchema = z.object({
  name: z.string().min(1, 'Name is required'),
  description: z.string().optional(),
})
type SettingsForm = z.infer<typeof settingsSchema>

// JSON contract editor: input_schema / output_schema are free-form objects.
// We validate JSON.parse on blur and surface a parse error inline. A fuller
// schema-aware editor (Monaco/CodeMirror) is a post-MVP enhancement; for now
// a textarea keeps the client a thin validator without heavy deps.
function ContractEditor({
  label,
  value,
  onChange,
  parseError,
}: {
  label: string
  value: string
  onChange: (v: string) => void
  parseError?: string
}) {
  return (
    <div>
      <label htmlFor={`contract-${label}`} className="block text-sm font-medium text-foreground">
        {label} (JSON)
      </label>
      <textarea
        id={`contract-${label}`}
        rows={10}
        spellCheck={false}
        className={`mt-2 w-full rounded-md border px-3 py-2 font-mono text-xs focus:outline-none ${
          parseError ? 'border-destructive/40' : 'border-input focus:border-ring focus:ring-2 focus:ring-ring/30'
        }`}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
      {parseError ? (
        <p role="alert" className="mt-1 text-xs text-destructive">
          {parseError}
        </p>
      ) : null}
    </div>
  )
}

interface RuleState {
  metric: string
  operator: AcceptanceOperator
  threshold: string
}

function toRuleStates(criteria?: components['schemas']['AcceptanceCriteria']): RuleState[] {
  if (!criteria?.rules?.length) return [{ metric: '', operator: '>=', threshold: '' }]
  return criteria.rules.map((r) => ({
    metric: r.metric,
    operator: r.operator,
    threshold: String(r.threshold),
  }))
}

function parseRules(rules: RuleState[]): components['schemas']['AcceptanceRule'][] | null {
  const out: components['schemas']['AcceptanceRule'][] = []
  for (const r of rules) {
    if (!r.metric.trim()) continue
    const threshold = Number(r.threshold)
    if (Number.isNaN(threshold)) return null
    out.push({ metric: r.metric.trim(), operator: r.operator, threshold })
  }
  return out
}

export function CapabilityDetailPage() {
  const { solutionId = '', capabilityId = '' } = useParams()
  const queryClient = useQueryClient()
  const [inputSchemaText, setInputSchemaText] = useState('{}')
  const [outputSchemaText, setOutputSchemaText] = useState('{}')
  const [inputParseError, setInputParseError] = useState<string>()
  const [outputParseError, setOutputParseError] = useState<string>()
  const [rules, setRules] = useState<RuleState[]>([{ metric: '', operator: '>=', threshold: '' }])
  const [rulesError, setRulesError] = useState<string>()
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [contractsOpen, setContractsOpen] = useState(false)
  const [acceptanceOpen, setAcceptanceOpen] = useState(false)
  const [retireOpen, setRetireOpen] = useState(false)

  const capQuery = useQuery({
    queryKey: ['capability', capabilityId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/capabilities/{id}', {
        params: { path: { id: capabilityId } },
      })
      if (error || !data) throw new Error('Failed to load capability')
      return data.data
    },
  })
  const cap = capQuery.data

  // Hydrate contract editors and acceptance rules once the capability loads.
  useEffect(() => {
    if (!cap) return
    setInputSchemaText(JSON.stringify(cap.input_schema ?? {}, null, 2))
    setOutputSchemaText(JSON.stringify(cap.output_schema ?? {}, null, 2))
    setRules(toRuleStates(cap.acceptance_criteria))
  }, [cap])

  const settingsForm = useForm<SettingsForm>({
    resolver: zodResolver(settingsSchema),
    mode: 'onBlur',
    values: cap ? { name: cap.name, description: cap.description } : undefined,
  })

  const settingsMutation = useMutation({
    mutationFn: async (values: SettingsForm) => {
      const { data, error } = await api.PATCH('/api/v1/capabilities/{id}', {
        params: { path: { id: capabilityId } },
        body: values,
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to update capability'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Capability updated')
      setSettingsOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['capability', capabilityId] })
      void queryClient.invalidateQueries({ queryKey: ['capabilities', solutionId] })
    },
    onError: (err) => toast.error('Update failed', err.message),
  })

  const contractMutation = useMutation({
    mutationFn: async () => {
      const inputParsed = JSON.parse(inputSchemaText) as Record<string, unknown>
      const outputParsed = JSON.parse(outputSchemaText) as Record<string, unknown>
      const { data, error } = await api.PATCH('/api/v1/capabilities/{id}', {
        params: { path: { id: capabilityId } },
        body: { input_schema: inputParsed, output_schema: outputParsed },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to save contracts'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Contracts saved')
      setInputParseError(undefined)
      setOutputParseError(undefined)
      setContractsOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['capability', capabilityId] })
    },
    onError: (err) => toast.error('Save failed', err.message),
  })

  function saveContracts() {
    try {
      JSON.parse(inputSchemaText)
      setInputParseError(undefined)
    } catch (e) {
      setInputParseError((e as Error).message)
      return
    }
    try {
      JSON.parse(outputSchemaText)
      setOutputParseError(undefined)
    } catch (e) {
      setOutputParseError((e as Error).message)
      return
    }
    contractMutation.mutate()
  }

  const acceptanceMutation = useMutation({
    mutationFn: async () => {
      const parsed = parseRules(rules)
      if (parsed === null) throw new Error('Threshold must be numeric')
      const { data, error } = await api.PATCH('/api/v1/capabilities/{id}', {
        params: { path: { id: capabilityId } },
        body: { acceptance_criteria: { rules: parsed } },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to save acceptance criteria'))
      return data.data
    },
    onSuccess: () => {
      toast.success('Acceptance criteria saved')
      setRulesError(undefined)
      setAcceptanceOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['capability', capabilityId] })
    },
    onError: (err) => {
      setRulesError(err.message)
      toast.error('Save failed', err.message)
    },
  })

  function updateRule(idx: number, patch: Partial<RuleState>) {
    setRules((prev) => prev.map((r, i) => (i === idx ? { ...r, ...patch } : r)))
  }
  function addRule() {
    setRules((prev) => [...prev, { metric: '', operator: '>=', threshold: '' }])
  }
  function removeRule(idx: number) {
    setRules((prev) => prev.filter((_, i) => i !== idx))
  }

  // Re-seed the editors from the loaded capability each time an edit dialog
  // opens, so a cancelled edit never leaks into the next one.
  function openContracts() {
    setInputSchemaText(JSON.stringify(cap?.input_schema ?? {}, null, 2))
    setOutputSchemaText(JSON.stringify(cap?.output_schema ?? {}, null, 2))
    setInputParseError(undefined)
    setOutputParseError(undefined)
    setContractsOpen(true)
  }
  function openAcceptance() {
    setRules(toRuleStates(cap?.acceptance_criteria))
    setRulesError(undefined)
    setAcceptanceOpen(true)
  }

  const deleteMutation = useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/api/v1/capabilities/{id}', {
        params: { path: { id: capabilityId } },
      })
      if (error || !response.ok) throw new Error(errorMessage(error, 'Failed to delete capability'))
    },
    onSuccess: () => {
      toast.success('Capability deleted')
      void queryClient.invalidateQueries({ queryKey: ['capabilities', solutionId] })
      window.history.back()
    },
    onError: (err) => toast.error('Delete failed', err.message),
  })

  const transitionMutation = useMutation({
    mutationFn: async (to: CapabilityStatus) => {
      const { data, error } = await api.POST('/api/v1/capabilities/{id}/transition', {
        params: { path: { id: capabilityId } },
        body: { status: to },
      })
      if (error || !data) throw new Error(errorMessage(error, 'Failed to update stage'))
      return data.data
    },
    onSuccess: (c) => {
      toast.success('Stage updated', `Now ${c.status}`)
      setRetireOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['capability', capabilityId] })
      void queryClient.invalidateQueries({ queryKey: ['capabilities', solutionId] })
    },
    onError: (err) => toast.error('Update failed', err.message),
  })

  if (capQuery.isLoading) return <p className="text-sm text-muted-foreground">Loading capability…</p>
  if (capQuery.isError || !cap) {
    return (
      <div
        role="alert"
        className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
      >
        Failed to load capability.
      </div>
    )
  }

  const isRetired = cap.status === 'retired'
  // The stage is derived server-side from real work (P-198) — the stepper just
  // reflects it. The guidance below points at the action that advances it.
  const currentStep = STEP_ORDER.includes(cap.status) ? cap.status : 'draft'

  // The type-specific operate section (retraining / generative / agent) shown on
  // the Operations tab.
  const operateSection =
    cap.type === 'agent' ? (
      <AgentSection capabilityId={capabilityId} />
    ) : isGenerativeType(cap.type) ? (
      <GenerativeSection capabilityId={capabilityId} capabilityType={cap.type} />
    ) : (
      <RetrainingSection capabilityId={capabilityId} />
    )

  const detailsTab = (
    <section className="overflow-hidden rounded-xl border border-border bg-card">
      <div className="flex items-center justify-between border-b border-border px-5 py-3.5">
        <h2 className="text-title">Details</h2>
        <Button variant="outline" size="sm" aria-label="Edit details" onClick={() => setSettingsOpen(true)}>
          <Pencil /> Edit
        </Button>
      </div>
      <dl className="divide-y divide-border">
        <div className="grid grid-cols-1 gap-1 px-5 py-4 sm:grid-cols-4 sm:gap-4">
          <dt className="text-sm text-muted-foreground">Name</dt>
          <dd className="text-sm font-medium sm:col-span-3">{cap.name}</dd>
        </div>
        <div className="grid grid-cols-1 gap-1 px-5 py-4 sm:grid-cols-4 sm:gap-4">
          <dt className="text-sm text-muted-foreground">Description</dt>
          <dd className="text-sm whitespace-pre-wrap sm:col-span-3">
            {cap.description || <span className="text-muted-foreground">—</span>}
          </dd>
        </div>
      </dl>
    </section>
  )

  const contractTab = (
    <section>
      <div className="flex items-center justify-between">
        <h2 className="text-title">Input / Output Contracts</h2>
        <Button variant="outline" size="sm" aria-label="Edit contracts" onClick={openContracts}>
          <Pencil /> Edit
        </Button>
      </div>
      <div className="mt-3 grid gap-4 lg:grid-cols-2">
        {(
          [
            ['input_schema', cap.input_schema],
            ['output_schema', cap.output_schema],
          ] as const
        ).map(([label, schema]) => (
          <div key={label} className="overflow-hidden rounded-xl border border-border bg-card">
            <div className="border-b border-border bg-muted/80 px-4 py-2.5">
              <span className="text-xs font-medium text-muted-foreground">{label}</span>
            </div>
            <pre className="max-h-72 overflow-auto p-4 font-mono text-xs leading-relaxed">
              {JSON.stringify(schema ?? {}, null, 2)}
            </pre>
          </div>
        ))}
      </div>
    </section>
  )

  const acceptanceTab = (
    <section className="overflow-hidden rounded-xl border border-border bg-card">
      <div className="flex items-center justify-between border-b border-border px-5 py-3.5">
        <h2 className="text-title">Acceptance Criteria (publish gate)</h2>
        <Button variant="outline" size="sm" aria-label="Edit acceptance criteria" onClick={openAcceptance}>
          <Pencil /> Edit
        </Button>
      </div>
      <div className="space-y-3 px-5 py-4">
        <p className="text-sm text-muted-foreground">
          All rules must pass against the evaluation report before a candidate model can be published.
          Empty rules = no gate.
        </p>
        {cap.acceptance_criteria?.rules?.length ? (
          <ul className="space-y-1 rounded-lg bg-muted p-4">
            {cap.acceptance_criteria.rules.map((r, idx) => (
              <li key={idx} className="font-mono text-sm tabular-nums">
                {r.metric} {r.operator} {r.threshold}
              </li>
            ))}
          </ul>
        ) : (
          <p className="rounded-lg bg-muted/50 p-4 text-sm text-muted-foreground">
            No criteria — nothing gates publishing.
          </p>
        )}
      </div>
    </section>
  )

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav aria-label="Breadcrumb" className="text-sm text-muted-foreground">
            <Link to="/solutions" className="text-primary hover:underline">
              Solutions
            </Link>{' '}
            /{' '}
            <Link to={`/solutions/${solutionId}`} className="text-primary hover:underline">
              Capabilities
            </Link>{' '}
            / {cap.name}
          </nav>
        }
        title={cap.name}
        badge={<StatusBadge status={cap.status} />}
        description={
          <span className="flex items-center gap-2">
            Type:{' '}
            <code className="rounded bg-muted px-1.5 py-0.5 text-xs text-foreground">
              {cap.type}
            </code>{' '}
            · Version v{cap.version}
          </span>
        }
        actions={
          <Button
            variant="outline"
            onClick={() => setDeleteOpen(true)}
            className="border-destructive/30 bg-destructive/10 text-destructive hover:bg-destructive/20 hover:text-destructive"
          >
            Delete
          </Button>
        }
      />

      {/* Read-only progress stepper. */}
      <LifecycleRail
        stages={CAP_STEPS}
        current={currentStep}
        interactive={false}
        ariaLabel="Capability lifecycle"
      />

      {/* The stage is earned by doing the real work — the panel points you to
          it, it is not a button that fakes progress. Retire is the one
          deliberate lifecycle decision. */}
      {isRetired ? (
        <div
          role="status"
          className="mb-6 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-muted/50 px-4 py-3 text-sm text-muted-foreground"
        >
          <span>
            This capability is <span className="font-medium text-foreground">retired</span> — it serves
            no traffic. Its contracts and history are retained for audit.
          </span>
          <Button
            variant="outline"
            disabled={transitionMutation.isPending}
            onClick={() => transitionMutation.mutate('draft')}
          >
            {transitionMutation.isPending ? 'Reinstating…' : 'Reinstate'}
          </Button>
        </div>
      ) : (
        <div className="mb-6 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-card px-4 py-3">
          <p className="text-sm text-muted-foreground">
            <span className="font-medium text-foreground">Next: </span>
            {currentStep === 'draft' ? (
              <>Define the input and output contract in the Contract tab to configure this capability.</>
            ) : currentStep === 'configured' ? (
              <>
                Prepare a dataset and feature set in{' '}
                <Link to="/datasets" className="text-primary hover:underline">
                  Datasets
                </Link>
                , train a model in{' '}
                <Link to="/training" className="text-primary hover:underline">
                  Training
                </Link>
                , then publish and activate it in{' '}
                <Link to="/models" className="text-primary hover:underline">
                  Models
                </Link>{' '}
                — activating binds the model and this becomes{' '}
                <span className="text-foreground">Trained</span>.
              </>
            ) : currentStep === 'trained' ? (
              <>
                Deploy the model in{' '}
                <Link to="/deployments" className="text-primary hover:underline">
                  Deployments
                </Link>{' '}
                — a running endpoint moves this to <span className="text-foreground">Deployed</span>.
              </>
            ) : currentStep === 'deployed' ? (
              <>
                Monitoring runs automatically on the live endpoint — see{' '}
                <Link to="/monitoring" className="text-primary hover:underline">
                  Monitoring
                </Link>
                .
              </>
            ) : (
              <>Fully live and monitored in production.</>
            )}
          </p>
          <Button
            variant="outline"
            className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
            onClick={() => setRetireOpen(true)}
          >
            Retire
          </Button>
        </div>
      )}

      {/* Content tabs — separate axis from the progress stepper. */}
      <Tabs defaultValue="details">
        <TabsList variant="line" className="mb-4">
          <TabsTrigger value="details">Details</TabsTrigger>
          <TabsTrigger value="contract">Contract</TabsTrigger>
          <TabsTrigger value="acceptance">Acceptance</TabsTrigger>
          <TabsTrigger value="operations">Operations</TabsTrigger>
        </TabsList>
        <TabsContent value="details">{detailsTab}</TabsContent>
        <TabsContent value="contract">{contractTab}</TabsContent>
        <TabsContent value="acceptance">{acceptanceTab}</TabsContent>
        <TabsContent value="operations">{operateSection}</TabsContent>
      </Tabs>

      {/* Edit details dialog */}
      <Dialog open={settingsOpen} onOpenChange={setSettingsOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>Edit capability</DialogTitle>
          </DialogHeader>
          <form
            className="space-y-4"
            onSubmit={settingsForm.handleSubmit((values) => settingsMutation.mutate(values))}
            noValidate
          >
            <div>
              <label htmlFor="cap-name" className="block text-sm font-medium text-foreground">
                Name <span aria-hidden="true">*</span>
              </label>
              <input
                id="cap-name"
                className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                {...settingsForm.register('name')}
              />
              {settingsForm.formState.errors.name ? (
                <p role="alert" className="mt-1 text-xs text-destructive">
                  {settingsForm.formState.errors.name.message}
                </p>
              ) : null}
            </div>
            <div>
              <label htmlFor="cap-desc" className="block text-sm font-medium text-foreground">
                Description
              </label>
              <textarea
                id="cap-desc"
                rows={3}
                className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                {...settingsForm.register('description')}
              />
            </div>
            <DialogFooter>
              <DialogClose asChild>
                <Button type="button" variant="outline">
                  Cancel
                </Button>
              </DialogClose>
              <Button type="submit" disabled={settingsMutation.isPending}>
                {settingsMutation.isPending ? 'Saving…' : 'Save changes'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Edit contracts dialog */}
      <Dialog open={contractsOpen} onOpenChange={setContractsOpen}>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>Edit contracts</DialogTitle>
          </DialogHeader>
          <div className="grid gap-4 sm:grid-cols-2">
            <ContractEditor
              label="input_schema"
              value={inputSchemaText}
              onChange={setInputSchemaText}
              parseError={inputParseError}
            />
            <ContractEditor
              label="output_schema"
              value={outputSchemaText}
              onChange={setOutputSchemaText}
              parseError={outputParseError}
            />
          </div>
          <DialogFooter>
            <DialogClose asChild>
              <Button type="button" variant="outline">
                Cancel
              </Button>
            </DialogClose>
            <Button onClick={saveContracts} disabled={contractMutation.isPending}>
              {contractMutation.isPending ? 'Saving…' : 'Save contracts'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Edit acceptance criteria dialog */}
      <Dialog open={acceptanceOpen} onOpenChange={setAcceptanceOpen}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>Edit acceptance criteria</DialogTitle>
          </DialogHeader>
          <div className="space-y-2">
            {rules.map((r, idx) => (
              <div key={idx} className="flex items-center gap-2">
                <input
                  aria-label="Metric"
                  placeholder="metric e.g. accuracy"
                  className="flex-1 rounded-md border border-input px-2 py-1.5 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  value={r.metric}
                  onChange={(e) => updateRule(idx, { metric: e.target.value })}
                />
                <Select
                  value={r.operator}
                  onValueChange={(v) => updateRule(idx, { operator: v as AcceptanceOperator })}
                >
                  <SelectTrigger aria-label="Operator" size="sm" className="w-20">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {OPERATORS.map((op) => (
                      <SelectItem key={op} value={op}>
                        {op}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <input
                  aria-label="Threshold"
                  placeholder="threshold"
                  className="w-24 rounded-md border border-input px-2 py-1.5 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                  value={r.threshold}
                  onChange={(e) => updateRule(idx, { threshold: e.target.value })}
                />
                <button
                  type="button"
                  onClick={() => removeRule(idx)}
                  className="rounded-md px-2 py-1 text-xs text-destructive hover:bg-destructive/10"
                >
                  Remove
                </button>
              </div>
            ))}
            {rulesError ? (
              <p role="alert" className="text-xs text-destructive">
                {rulesError}
              </p>
            ) : null}
            <Button type="button" variant="outline" size="sm" onClick={addRule}>
              Add rule
            </Button>
          </div>
          <DialogFooter>
            <DialogClose asChild>
              <Button type="button" variant="outline">
                Cancel
              </Button>
            </DialogClose>
            <Button onClick={() => acceptanceMutation.mutate()} disabled={acceptanceMutation.isPending}>
              {acceptanceMutation.isPending ? 'Saving…' : 'Save criteria'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={`Delete capability “${cap.name}”?`}
        description="The capability will be soft-deleted. Its bindings and contracts are retained for audit."
        confirmLabel="Delete"
        danger
        pending={deleteMutation.isPending}
        onConfirm={() => deleteMutation.mutate()}
      />

      <ConfirmDialog
        open={retireOpen}
        onOpenChange={setRetireOpen}
        title={`Retire capability “${cap.name}”?`}
        description="A retired capability stops serving traffic and leaves the active lifecycle. Its contracts and history are retained for audit."
        confirmLabel="Retire"
        danger
        pending={transitionMutation.isPending}
        onConfirm={() => transitionMutation.mutate('retired')}
      />
    </div>
  )
}

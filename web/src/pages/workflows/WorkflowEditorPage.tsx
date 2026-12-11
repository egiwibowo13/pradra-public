import { useMutation, useQuery } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api } from '../../api/client'
import { Button } from '../../components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import { Switch } from '../../components/ui/switch'
import {
  DEFAULT_FORM,
  OPERATORS,
  STEP_TYPES,
  STEP_TYPE_LABELS,
  TRIGGER_EVENTS,
  availableReferences,
  fetchWorkflow,
  mapValidationErrors,
  newStep,
  saveWorkflow,
  toFormValues,
  validateMeta,
  WorkflowSaveError,
  type MappedValidationErrors,
  type MappingRow,
  type StepForm,
  type WorkflowForm,
  type WorkflowOperator,
  type WorkflowStepType,
  type WorkflowTriggerKind,
} from '../../features/workflows/workflow'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { toast } from '../../stores/toast'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'

const NONE = '__none__'
const inputCls =
  'border-input focus:border-ring focus:ring-ring/30 mt-2 w-full rounded-md border px-3 py-2 text-sm focus:ring-2 focus:outline-none'

interface CapabilityOption {
  id: string
  label: string
}

export function WorkflowEditorPage() {
  const { workflowId } = useParams()
  const isEdit = !!workflowId
  const navigate = useNavigate()
  const workspaceId = useRequiredWorkspace()

  const [form, setForm] = useState<WorkflowForm>(DEFAULT_FORM)
  const [errors, setErrors] = useState<MappedValidationErrors>({ general: [], byStep: {} })
  const [metaError, setMetaError] = useState('')
  const [seeded, setSeeded] = useState(!isEdit)

  const workflowQuery = useQuery({
    queryKey: ['workflow', workflowId],
    enabled: isEdit,
    queryFn: () => fetchWorkflow(workflowId!),
  })

  // Seed the form once the workflow loads (edit) — start clean on create.
  useEffect(() => {
    if (isEdit && workflowQuery.data && !seeded) {
      setForm(toFormValues(workflowQuery.data))
      setSeeded(true)
    }
  }, [isEdit, workflowQuery.data, seeded])

  // Capability picker: every capability in the workspace, flattened across its
  // solutions so the user never pastes a UUID. A capability step needs an active
  // deployment to run, but any capability may be referenced at edit time.
  const capabilitiesQuery = useQuery({
    queryKey: ['workflow-capabilities', workspaceId],
    enabled: !!workspaceId,
    queryFn: async (): Promise<CapabilityOption[]> => {
      const { data, error } = await api.GET('/api/v1/ai-solutions', {
        params: { query: { workspace_id: workspaceId, page: 1, page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load solutions')
      const out: CapabilityOption[] = []
      await Promise.all(
        data.data.map(async (sol) => {
          const res = await api.GET('/api/v1/ai-solutions/{solution_id}/capabilities', {
            params: { path: { solution_id: sol.id } },
          })
          for (const c of res.data?.data ?? []) {
            out.push({ id: c.id, label: `${sol.name} · ${c.name}` })
          }
        }),
      )
      return out
    },
  })

  const connectorsQuery = useQuery({
    queryKey: ['workflow-connectors', workspaceId],
    enabled: !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/connectors', {
        params: { query: { workspace_id: workspaceId, page: 1, page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load connectors')
      return data.data
    },
  })

  const saveMutation = useMutation({
    mutationFn: () => saveWorkflow(form, workspaceId, workflowId),
    onSuccess: (saved) => {
      toast.success(isEdit ? 'Workflow saved' : 'Workflow created')
      navigate(`/workflows/${saved.id}`)
    },
    onError: (err: Error) => {
      if (err instanceof WorkflowSaveError) {
        // Address the 422's details back onto their step/field (trap #1).
        setErrors(mapValidationErrors(err.details))
        toast.error('Definition is invalid', 'Fix the highlighted steps and save again.')
      } else {
        toast.error('Save failed', err.message)
      }
    },
  })

  function onSubmit(e: React.FormEvent) {
    e.preventDefault()
    setMetaError('')
    setErrors({ general: [], byStep: {} })
    const meta = validateMeta(form)
    if (meta) {
      setMetaError(meta)
      return
    }
    saveMutation.mutate()
  }

  const update = (patch: Partial<WorkflowForm>) => setForm((f) => ({ ...f, ...patch }))
  const stepKeys = useMemo(() => form.steps.map((s) => s.key).filter(Boolean), [form.steps])

  function setStep(index: number, patch: Partial<StepForm>) {
    setForm((f) => ({
      ...f,
      steps: f.steps.map((s, i) => (i === index ? { ...s, ...patch } : s)),
    }))
  }

  function addStep() {
    const key = `step_${form.steps.length + 1}`
    setForm((f) => ({
      ...f,
      steps: [...f.steps, newStep(key)],
      start: f.start || key,
    }))
  }

  function removeStep(index: number) {
    setForm((f) => {
      const removed = f.steps[index]
      const steps = f.steps.filter((_, i) => i !== index)
      return { ...f, steps, start: f.start === removed.key ? (steps[0]?.key ?? '') : f.start }
    })
  }

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select an organization and workspace to edit workflows." />
    )
  }
  if (isEdit && workflowQuery.isLoading) {
    return <p className="text-muted-foreground text-sm">Loading…</p>
  }

  const capabilities = capabilitiesQuery.data ?? []
  const connectors = connectorsQuery.data ?? []

  return (
    <form onSubmit={onSubmit} noValidate className="max-w-3xl pb-16">
      <PageHeader
        breadcrumb={
          <nav className="text-muted-foreground text-sm">
            <Link to="/workflows" className="hover:underline">
              Workflows
            </Link>
            <span aria-hidden="true"> / </span>
            <span>{isEdit ? 'Edit' : 'New'}</span>
          </nav>
        }
        title={isEdit ? 'Edit workflow' : 'New workflow'}
        description="Build the process as a list of steps. The definition is validated when you save; any problem is reported next to the step it belongs to."
      />

      {errors.general.length > 0 ? (
        <div className="mt-4 rounded-md border border-danger/40 bg-danger-bg p-3 text-sm text-danger-fg">
          <ul className="list-disc space-y-0.5 pl-5">
            {errors.general.map((g, i) => (
              <li key={i}>{g}</li>
            ))}
          </ul>
        </div>
      ) : null}

      {/* ── Basics ─────────────────────────────────────────────────────────── */}
      <section className="mt-6 space-y-4">
        <label className="block">
          <span className="text-foreground block text-sm font-medium">
            Name <span aria-hidden="true">*</span>
          </span>
          <input value={form.name} onChange={(e) => update({ name: e.target.value })} className={inputCls} />
        </label>
        <label className="block">
          <span className="text-foreground block text-sm font-medium">Description</span>
          <input
            value={form.description}
            onChange={(e) => update({ description: e.target.value })}
            className={inputCls}
          />
        </label>
      </section>

      {/* ── Trigger payload ────────────────────────────────────────────────── */}
      <Fieldset title="Trigger payload" hint="Fields a run is started with. Map them into steps as $trigger.<name>.">
        {form.trigger_inputs.map((f, i) => (
          <div key={i} className="flex items-center gap-2">
            <input
              placeholder="field name"
              value={f.name}
              onChange={(e) =>
                update({
                  trigger_inputs: form.trigger_inputs.map((x, j) =>
                    j === i ? { ...x, name: e.target.value } : x,
                  ),
                })
              }
              className={`${inputCls} mt-0`}
            />
            <input
              placeholder="type (optional)"
              value={f.type ?? ''}
              onChange={(e) =>
                update({
                  trigger_inputs: form.trigger_inputs.map((x, j) =>
                    j === i ? { ...x, type: e.target.value } : x,
                  ),
                })
              }
              className={`${inputCls} mt-0 w-40`}
            />
            <label className="text-muted-foreground flex shrink-0 items-center gap-1 text-xs">
              <input
                type="checkbox"
                checked={f.required ?? false}
                onChange={(e) =>
                  update({
                    trigger_inputs: form.trigger_inputs.map((x, j) =>
                      j === i ? { ...x, required: e.target.checked } : x,
                    ),
                  })
                }
              />
              required
            </label>
            <RemoveBtn
              onClick={() =>
                update({ trigger_inputs: form.trigger_inputs.filter((_, j) => j !== i) })
              }
            />
          </div>
        ))}
        <AddBtn
          label="Add trigger field"
          onClick={() =>
            update({ trigger_inputs: [...form.trigger_inputs, { name: '', type: '', required: false }] })
          }
        />
        <TriggersEditor
          triggers={form.triggers}
          onChange={(triggers) => update({ triggers })}
        />
      </Fieldset>

      {/* ── Steps ──────────────────────────────────────────────────────────── */}
      <Fieldset title="Steps">
        {form.steps.length === 0 ? (
          <p className="text-muted-foreground text-sm">No steps yet.</p>
        ) : null}
        {form.steps.map((step, i) => (
          <StepEditor
            key={i}
            step={step}
            stepKeys={stepKeys}
            capabilities={capabilities}
            connectors={connectors}
            triggerInputs={form.trigger_inputs}
            allSteps={form.steps}
            errors={errors.byStep[step.key]}
            isStart={form.start === step.key}
            onChange={(patch) => setStep(i, patch)}
            onRemove={() => removeStep(i)}
          />
        ))}
        <AddBtn label="Add step" onClick={addStep} />
      </Fieldset>

      {/* ── Start + schedule ───────────────────────────────────────────────── */}
      <Fieldset title="Entry & schedule">
        <label className="block">
          <span className="text-foreground block text-sm font-medium">
            Start step <span aria-hidden="true">*</span>
          </span>
          <SelectField
            value={form.start}
            placeholder="Select the entry step…"
            options={stepKeys.map((k) => ({ value: k, label: k }))}
            onChange={(v) => update({ start: v })}
          />
        </label>

        <div className="flex items-center gap-3">
          <Switch
            checked={form.schedule_enabled}
            onCheckedChange={(v) => update({ schedule_enabled: v })}
            aria-label="Enable schedule"
          />
          <span className="text-sm">Run on a schedule</span>
        </div>
        {form.schedule_enabled ? (
          <div className="flex items-center gap-2">
            <input
              type="number"
              min={1}
              value={form.interval_value}
              onChange={(e) => update({ interval_value: Number(e.target.value) })}
              className={`${inputCls} mt-0 w-24`}
            />
            <UnitSelect value={form.interval_unit} onChange={(u) => update({ interval_unit: u })} />
            <span className="text-muted-foreground text-xs">between automatic runs</span>
          </div>
        ) : null}
      </Fieldset>

      {metaError ? <p className="text-destructive mt-4 text-sm">{metaError}</p> : null}

      <div className="mt-6 flex gap-2">
        <Button type="submit" disabled={saveMutation.isPending}>
          {saveMutation.isPending ? 'Saving…' : isEdit ? 'Save version' : 'Create workflow'}
        </Button>
        <Button type="button" variant="outline" onClick={() => navigate(-1)}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

// ── Step editor ───────────────────────────────────────────────────────────────

function StepEditor({
  step,
  stepKeys,
  capabilities,
  connectors,
  triggerInputs,
  allSteps,
  errors,
  isStart,
  onChange,
  onRemove,
}: {
  step: StepForm
  stepKeys: string[]
  capabilities: CapabilityOption[]
  connectors: { id: string; name: string }[]
  triggerInputs: WorkflowForm['trigger_inputs']
  allSteps: StepForm[]
  errors: Record<string, string> | undefined
  isStart: boolean
  onChange: (patch: Partial<StepForm>) => void
  onRemove: () => void
}) {
  const refs = availableReferences({ trigger_inputs: triggerInputs, steps: allSteps }, step.key)
  const successorOptions = stepKeys
    .filter((k) => k !== step.key)
    .map((k) => ({ value: k, label: k }))

  return (
    <div className="border-border bg-card space-y-3 rounded-lg border p-4">
      <div className="flex items-center gap-2">
        <input
          value={step.key}
          onChange={(e) => onChange({ key: e.target.value })}
          placeholder="step key"
          className={`${inputCls} mt-0 max-w-[12rem] font-mono`}
        />
        {isStart ? (
          <span className="bg-muted text-muted-foreground rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase">
            start
          </span>
        ) : null}
        <Select value={step.type} onValueChange={(v) => onChange({ type: v as WorkflowStepType })}>
          <SelectTrigger aria-label="Step type" size="sm" className="w-44">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {STEP_TYPES.map((t) => (
              <SelectItem key={t} value={t}>
                {STEP_TYPE_LABELS[t]}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <div className="ml-auto">
          <RemoveBtn onClick={onRemove} />
        </div>
      </div>

      {step.type === 'capability' ? (
        <>
          <FieldLabel label="Capability" error={errors?.capability_id}>
            <SelectField
              value={step.capability_id}
              placeholder="Select a capability…"
              options={capabilities.map((c) => ({ value: c.id, label: c.label }))}
              onChange={(v) => onChange({ capability_id: v })}
            />
          </FieldLabel>
          <MappingRows
            title="Contract inputs"
            hint="Map every required contract input to a reference or a literal."
            rows={step.inputs}
            refs={refs}
            errors={errors}
            errorPrefix="inputs."
            onChange={(inputs) => onChange({ inputs })}
          />
          <SuccessorRow options={successorOptions} value={step.next} onChange={(v) => onChange({ next: v })} />
        </>
      ) : null}

      {step.type === 'external_action' ? (
        <>
          <FieldLabel label="Connector" error={errors?.connector_id}>
            <SelectField
              value={step.connector_id}
              placeholder="Select a connector…"
              options={connectors.map((c) => ({ value: c.id, label: c.name }))}
              onChange={(v) => onChange({ connector_id: v })}
            />
          </FieldLabel>
          {/* No credential field: the connector owns its secret (P-085) and it
              never appears on a step (trap #10). */}
          <p className="text-muted-foreground text-xs">
            Credentials belong to the connector — none are entered here. External actions log the
            call until an outbound connector type ships.
          </p>
          <label className="text-muted-foreground flex items-center gap-2 text-xs">
            <input
              type="checkbox"
              checked={step.idempotent}
              onChange={(e) => onChange({ idempotent: e.target.checked })}
            />
            Idempotent (safe to retry automatically)
          </label>
          <MappingRows
            title="Action inputs"
            rows={step.inputs}
            refs={refs}
            errors={errors}
            errorPrefix="inputs."
            onChange={(inputs) => onChange({ inputs })}
          />
          <SuccessorRow options={successorOptions} value={step.next} onChange={(v) => onChange({ next: v })} />
        </>
      ) : null}

      {step.type === 'transform' ? (
        <>
          <MappingRows
            title="Output fields"
            hint="Reshape upstream values into new fields."
            rows={step.mapping}
            refs={refs}
            errors={errors}
            errorPrefix="mapping."
            onChange={(mapping) => onChange({ mapping })}
          />
          <SuccessorRow options={successorOptions} value={step.next} onChange={(v) => onChange({ next: v })} />
        </>
      ) : null}

      {step.type === 'condition' ? (
        <>
          <ConditionEditor
            label="Condition"
            condition={step.condition}
            refs={refs}
            errors={errors}
            fieldPrefix="condition"
            onChange={(condition) => onChange({ condition })}
          />
          <div className="grid grid-cols-2 gap-3">
            <FieldLabel label="If true → step" error={errors?.on_true}>
              <SelectField
                value={step.on_true}
                placeholder="(terminal)"
                allowNone
                options={successorOptions}
                onChange={(v) => onChange({ on_true: v })}
              />
            </FieldLabel>
            <FieldLabel label="If false → step" error={errors?.on_false}>
              <SelectField
                value={step.on_false}
                placeholder="(terminal)"
                allowNone
                options={successorOptions}
                onChange={(v) => onChange({ on_false: v })}
              />
            </FieldLabel>
          </div>
        </>
      ) : null}

      {step.type === 'approval' ? (
        <>
          <FieldLabel label="Time to live" error={errors?.ttl_seconds}>
            <div className="flex items-center gap-2">
              <input
                type="number"
                min={1}
                value={step.ttl_value}
                onChange={(e) => onChange({ ttl_value: Number(e.target.value) })}
                className={`${inputCls} mt-0 w-24`}
              />
              <UnitSelect value={step.ttl_unit} onChange={(u) => onChange({ ttl_unit: u })} />
              <span className="text-muted-foreground text-xs">before it expires</span>
            </div>
          </FieldLabel>
          <label className="text-muted-foreground flex items-center gap-2 text-xs">
            <input
              type="checkbox"
              checked={step.guard_enabled}
              onChange={(e) => onChange({ guard_enabled: e.target.checked })}
            />
            Add an approval guard (re-checked at approval time)
          </label>
          {step.guard_enabled ? (
            <ConditionEditor
              label="Guard"
              condition={step.guard}
              refs={refs}
              errors={errors}
              fieldPrefix="guard"
              onChange={(guard) => onChange({ guard })}
            />
          ) : null}
          <SuccessorRow options={successorOptions} value={step.next} onChange={(v) => onChange({ next: v })} />
        </>
      ) : null}

      {/* Any step-level issue not tied to a field above (e.g. "key" / "type"). */}
      {errors ? <StepErrorList errors={errors} /> : null}
    </div>
  )
}

// ── Small building blocks ─────────────────────────────────────────────────────

function MappingRows({
  title,
  hint,
  rows,
  refs,
  errors,
  errorPrefix,
  onChange,
}: {
  title: string
  hint?: string
  rows: MappingRow[]
  refs: { label: string; value: string }[]
  errors: Record<string, string> | undefined
  errorPrefix: string
  onChange: (rows: MappingRow[]) => void
}) {
  const set = (i: number, patch: Partial<MappingRow>) =>
    onChange(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)))
  return (
    <div>
      <p className="text-foreground text-sm font-medium">{title}</p>
      {hint ? <p className="text-muted-foreground mb-1 text-xs">{hint}</p> : null}
      <div className="space-y-2">
        {rows.map((row, i) => {
          const err = errors?.[`${errorPrefix}${row.dest.trim()}`]
          return (
            <div key={i}>
              <div className="flex items-center gap-2">
                <input
                  placeholder="field"
                  value={row.dest}
                  onChange={(e) => set(i, { dest: e.target.value })}
                  className={`${inputCls} mt-0 max-w-[10rem]`}
                />
                <span className="text-muted-foreground text-xs">=</span>
                <RefInput value={row.ref} refs={refs} onChange={(ref) => set(i, { ref })} />
                <RemoveBtn onClick={() => onChange(rows.filter((_, j) => j !== i))} />
              </div>
              {err ? <p className="text-destructive mt-1 text-xs">{err}</p> : null}
            </div>
          )
        })}
      </div>
      <AddBtn label="Add mapping" onClick={() => onChange([...rows, { dest: '', ref: '' }])} />
    </div>
  )
}

// A reference/literal input with a dropdown of available references. Choosing a
// suggestion fills the field; the operator can still type a literal (trap #8).
function RefInput({
  value,
  refs,
  onChange,
}: {
  value: string
  refs: { label: string; value: string }[]
  onChange: (v: string) => void
}) {
  return (
    <div className="flex flex-1 items-center gap-1">
      <input
        placeholder="$trigger.x, $steps.k.f, or a literal"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className={`${inputCls} mt-0 font-mono text-xs`}
      />
      {refs.length > 0 ? (
        <Select value="" onValueChange={onChange}>
          <SelectTrigger aria-label="Insert reference" size="sm" className="w-9 shrink-0 px-0" />
          <SelectContent>
            {refs.map((r) => (
              <SelectItem key={r.value} value={r.value}>
                {r.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ) : null}
    </div>
  )
}

function ConditionEditor({
  label,
  condition,
  refs,
  errors,
  fieldPrefix,
  onChange,
}: {
  label: string
  condition: StepForm['condition']
  refs: { label: string; value: string }[]
  errors: Record<string, string> | undefined
  fieldPrefix: string
  onChange: (c: StepForm['condition']) => void
}) {
  const err =
    errors?.[fieldPrefix] ?? errors?.[`${fieldPrefix}.left`] ?? errors?.[`${fieldPrefix}.op`]
  return (
    <div>
      <p className="text-foreground text-sm font-medium">{label}</p>
      <div className="mt-1 flex items-center gap-2">
        <RefInput value={condition.left} refs={refs} onChange={(left) => onChange({ ...condition, left })} />
        <Select
          value={condition.op}
          onValueChange={(op) => onChange({ ...condition, op: op as WorkflowOperator })}
        >
          <SelectTrigger aria-label="Operator" size="sm" className="w-20">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {OPERATORS.map((o) => (
              <SelectItem key={o} value={o}>
                {o}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <input
          placeholder="value"
          value={condition.right}
          onChange={(e) => onChange({ ...condition, right: e.target.value })}
          className={`${inputCls} mt-0 max-w-[10rem]`}
        />
      </div>
      {err ? <p className="text-destructive mt-1 text-xs">{err}</p> : null}
    </div>
  )
}

function SuccessorRow({
  options,
  value,
  onChange,
}: {
  options: { value: string; label: string }[]
  value: string
  onChange: (v: string) => void
}) {
  return (
    <FieldLabel label="Next step">
      <SelectField value={value} placeholder="(terminal)" allowNone options={options} onChange={onChange} />
    </FieldLabel>
  )
}

function TriggersEditor({
  triggers,
  onChange,
}: {
  triggers: WorkflowForm['triggers']
  onChange: (t: WorkflowForm['triggers']) => void
}) {
  const has = (k: WorkflowTriggerKind) => triggers.some((t) => t.kind === k)
  const toggle = (k: WorkflowTriggerKind, on: boolean) => {
    if (on) onChange([...triggers.filter((t) => t.kind !== k), { kind: k }])
    else onChange(triggers.filter((t) => t.kind !== k))
  }
  const eventTrigger = triggers.find((t) => t.kind === 'event')
  return (
    <div className="border-border/60 mt-2 rounded-md border border-dashed p-3">
      <p className="text-muted-foreground text-xs font-semibold uppercase">Triggers</p>
      <div className="mt-2 flex flex-wrap gap-4 text-sm">
        <label className="flex items-center gap-2">
          <input type="checkbox" checked disabled />
          <span className="text-muted-foreground">API / manual (always on)</span>
        </label>
        <label className="flex items-center gap-2">
          <input
            type="checkbox"
            checked={has('schedule')}
            onChange={(e) => toggle('schedule', e.target.checked)}
          />
          Schedule
        </label>
        <label className="flex items-center gap-2">
          <input
            type="checkbox"
            checked={has('event')}
            onChange={(e) => toggle('event', e.target.checked)}
          />
          Event
        </label>
      </div>
      {has('event') ? (
        <div className="mt-2">
          <SelectField
            value={eventTrigger?.event ?? ''}
            placeholder="Select an event…"
            options={TRIGGER_EVENTS.map((e) => ({ value: e, label: e }))}
            onChange={(event) =>
              onChange([...triggers.filter((t) => t.kind !== 'event'), { kind: 'event', event }])
            }
          />
        </div>
      ) : null}
    </div>
  )
}

// A Radix Select wrapper that models "no selection" (empty string) with a
// sentinel item, since Radix forbids an empty SelectItem value.
function SelectField({
  value,
  placeholder,
  options,
  allowNone,
  onChange,
}: {
  value: string
  placeholder: string
  options: { value: string; label: string }[]
  allowNone?: boolean
  onChange: (v: string) => void
}) {
  return (
    // Always controlled with a string value ("" matches no item → placeholder),
    // never flipping to undefined, so React does not warn about a controlled ↔
    // uncontrolled switch as the selection is cleared.
    <Select value={value} onValueChange={(v) => onChange(v === NONE ? '' : v)}>
      <SelectTrigger className="mt-2 w-full">
        <SelectValue placeholder={placeholder} />
      </SelectTrigger>
      <SelectContent>
        {allowNone ? <SelectItem value={NONE}>(terminal)</SelectItem> : null}
        {options.map((o) => (
          <SelectItem key={o.value} value={o.value}>
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

function UnitSelect({
  value,
  onChange,
}: {
  value: 'hours' | 'days'
  onChange: (v: 'hours' | 'days') => void
}) {
  return (
    <Select value={value} onValueChange={(v) => onChange(v as 'hours' | 'days')}>
      <SelectTrigger aria-label="Unit" size="sm" className="w-28">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="hours">hours</SelectItem>
        <SelectItem value="days">days</SelectItem>
      </SelectContent>
    </Select>
  )
}

function StepErrorList({ errors }: { errors: Record<string, string> }) {
  // Field errors already rendered inline (capability_id, inputs.*, ttl_seconds,
  // condition, on_true/on_false). Show anything left (key, type) here.
  const shown = new Set([
    'capability_id',
    'connector_id',
    'ttl_seconds',
    'on_true',
    'on_false',
    'condition',
    'condition.left',
    'condition.op',
    'guard',
    'guard.left',
    'guard.op',
  ])
  const rest = Object.entries(errors).filter(
    ([k]) => !shown.has(k) && !k.startsWith('inputs.') && !k.startsWith('mapping.'),
  )
  if (rest.length === 0) return null
  return (
    <ul className="text-destructive list-disc space-y-0.5 pl-5 text-xs">
      {rest.map(([k, v]) => (
        <li key={k}>
          {k}: {v}
        </li>
      ))}
    </ul>
  )
}

function FieldLabel({
  label,
  error,
  children,
}: {
  label: string
  error?: string
  children: React.ReactNode
}) {
  return (
    <label className="block">
      <span className="text-foreground block text-sm font-medium">{label}</span>
      {children}
      {error ? <span className="text-destructive mt-1 block text-xs">{error}</span> : null}
    </label>
  )
}

function Fieldset({
  title,
  hint,
  children,
}: {
  title: string
  hint?: string
  children: React.ReactNode
}) {
  return (
    <section className="border-border mt-6 space-y-3 rounded-lg border p-4">
      <div>
        <h2 className="text-title">{title}</h2>
        {hint ? <p className="text-muted-foreground text-xs">{hint}</p> : null}
      </div>
      {children}
    </section>
  )
}

function AddBtn({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="text-primary hover:bg-muted rounded-md px-2 py-1 text-sm font-medium"
    >
      + {label}
    </button>
  )
}

function RemoveBtn({ onClick }: { onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label="Remove"
      className="text-muted-foreground hover:text-destructive shrink-0 rounded-md px-2 py-1 text-sm"
    >
      ✕
    </button>
  )
}

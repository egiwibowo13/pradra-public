import { useMutation } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { api, errorDetails, errorMessage } from '../../api/client'
import { SecretPicker } from '../../components/secrets/SecretPicker'
import { Button } from '../../components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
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
import {
  CONNECTOR_TYPES,
  DEFAULT_FORM,
  TYPE_LABELS,
  isSqlType,
  toFormValues,
  toRequestBody,
  validateForm,
  type Connector,
  type ConnectorForm,
  type ConnectorType,
  type DurationUnit,
  type FormErrors,
} from '../../features/connectors/connector'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'

interface ConnectorFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  workspaceId: string
  /** Present → edit that connector; absent → create. */
  connector?: Connector
  onSaved: (connector: Connector) => void
}

export function ConnectorFormDialog({
  open,
  onOpenChange,
  workspaceId,
  connector,
  onSaved,
}: ConnectorFormDialogProps) {
  const isEdit = !!connector
  const orgId = useContextStore((s) => s.organizationId)
  const [form, setForm] = useState<ConnectorForm>(DEFAULT_FORM)
  const [errors, setErrors] = useState<FormErrors>({})
  const [formError, setFormError] = useState('')

  // Reseed whenever the dialog opens so edit shows the connector's values and
  // create starts clean. Secret fields always start blank (never returned).
  useEffect(() => {
    if (!open) return
    setForm(connector ? toFormValues(connector) : DEFAULT_FORM)
    setErrors({})
    setFormError('')
  }, [open, connector])

  function set<K extends keyof ConnectorForm>(key: K, value: ConnectorForm[K]) {
    setForm((f) => ({ ...f, [key]: value }))
  }

  const saveMutation = useMutation({
    mutationFn: async () => {
      const body = toRequestBody(form, workspaceId)
      if (isEdit) {
        const { data, error } = await api.PATCH('/api/v1/connectors/{id}', {
          params: { path: { id: connector.id } },
          body,
        })
        if (error || !data) throw new Error(saveError(error, 'Failed to update connector'))
        return data.data
      }
      const { data, error } = await api.POST('/api/v1/connectors', { body })
      if (error || !data) throw new Error(saveError(error, 'Failed to create connector'))
      return data.data
    },
    onSuccess: (saved) => {
      toast.success(isEdit ? 'Connector updated' : 'Connector created')
      onOpenChange(false)
      onSaved(saved)
    },
    onError: (err: Error) => setFormError(err.message),
  })

  function onSubmit(e: React.FormEvent) {
    e.preventDefault()
    setFormError('')
    const found = validateForm(form)
    setErrors(found)
    if (Object.keys(found).length > 0) return
    saveMutation.mutate()
  }

  const sql = isSqlType(form.type)

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{isEdit ? 'Edit connector' : 'New connector'}</DialogTitle>
            <DialogDescription>
              A connector pulls from an external source and produces dataset versions. Each sync
              creates one new version.
            </DialogDescription>
          </DialogHeader>

          <form className="space-y-4" onSubmit={onSubmit} noValidate>
            <Field label="Name" error={errors.name} required>
              <input
                value={form.name}
                onChange={(e) => set('name', e.target.value)}
                className={inputCls}
              />
            </Field>

            <Field label="Description">
              <input
                value={form.description}
                onChange={(e) => set('description', e.target.value)}
                className={inputCls}
              />
            </Field>

            <Field label="Type" required>
              <Select value={form.type} onValueChange={(v) => set('type', v as ConnectorType)}>
                <SelectTrigger aria-label="Type" className="mt-2 w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {CONNECTOR_TYPES.map((t) => (
                    <SelectItem key={t} value={t}>
                      {TYPE_LABELS[t]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>

            <fieldset className="border-border space-y-4 rounded-md border p-4">
              <legend className="text-muted-foreground px-1 text-xs font-semibold uppercase">
                Source
              </legend>
              {sql ? (
                <>
                  <div className="grid grid-cols-2 gap-3">
                    <Field label="Host" error={errors.host} required>
                      <input
                        value={form.host}
                        onChange={(e) => set('host', e.target.value)}
                        className={inputCls}
                      />
                    </Field>
                    <Field label="Port" error={errors.port}>
                      <input
                        value={form.port}
                        onChange={(e) => set('port', e.target.value)}
                        placeholder={form.type === 'mysql' ? '3306' : '5432'}
                        className={inputCls}
                      />
                    </Field>
                  </div>
                  <div className="grid grid-cols-2 gap-3">
                    <Field label="Database" error={errors.database} required>
                      <input
                        value={form.database}
                        onChange={(e) => set('database', e.target.value)}
                        className={inputCls}
                      />
                    </Field>
                    <Field label="SSL mode">
                      <input
                        value={form.sslmode}
                        onChange={(e) => set('sslmode', e.target.value)}
                        placeholder="disable / require"
                        className={inputCls}
                      />
                    </Field>
                  </div>
                  <div className="grid grid-cols-2 gap-3">
                    <Field label="Schema" error={errors.schema}>
                      <input
                        value={form.schema}
                        onChange={(e) => set('schema', e.target.value)}
                        placeholder="public"
                        className={inputCls}
                      />
                    </Field>
                    <Field label="Table" error={errors.table}>
                      <input
                        value={form.table}
                        onChange={(e) => set('table', e.target.value)}
                        className={inputCls}
                      />
                    </Field>
                  </div>
                  <Field
                    label="Query (optional)"
                    hint="Replaces SELECT * FROM table. Raw SQL, run with the connector's own credentials."
                  >
                    <textarea
                      rows={3}
                      value={form.query}
                      onChange={(e) => set('query', e.target.value)}
                      className={`${inputCls} font-mono text-xs`}
                    />
                  </Field>
                </>
              ) : (
                <>
                  <div className="grid grid-cols-2 gap-3">
                    <Field label="Endpoint" error={errors.endpoint} required>
                      <input
                        value={form.endpoint}
                        onChange={(e) => set('endpoint', e.target.value)}
                        placeholder="s3.amazonaws.com"
                        className={inputCls}
                      />
                    </Field>
                    <Field label="Region">
                      <input
                        value={form.region}
                        onChange={(e) => set('region', e.target.value)}
                        placeholder="us-east-1"
                        className={inputCls}
                      />
                    </Field>
                  </div>
                  <div className="grid grid-cols-2 gap-3">
                    <Field label="Bucket" error={errors.bucket} required>
                      <input
                        value={form.bucket}
                        onChange={(e) => set('bucket', e.target.value)}
                        className={inputCls}
                      />
                    </Field>
                    <Field label="Object key" error={errors.object_key} required>
                      <input
                        value={form.object_key}
                        onChange={(e) => set('object_key', e.target.value)}
                        placeholder="exports/customers.csv"
                        className={inputCls}
                      />
                    </Field>
                  </div>
                  <label className="flex items-center gap-2 text-sm">
                    <input
                      type="checkbox"
                      checked={form.use_ssl}
                      onChange={(e) => set('use_ssl', e.target.checked)}
                    />
                    Use TLS
                  </label>
                </>
              )}
            </fieldset>

            <fieldset className="border-border space-y-4 rounded-md border p-4">
              <legend className="text-muted-foreground px-1 text-xs font-semibold uppercase">
                Credentials
              </legend>
              {isEdit ? (
                <p className="text-muted-foreground text-xs">
                  Leave unpicked to keep the stored credential
                  {connector.has_secret ? '' : ' (none stored yet)'}.
                </p>
              ) : null}
              {orgId ? (
                <SecretPicker
                  orgId={orgId}
                  type={sql ? 'db_credential' : 's3_credential'}
                  value={form.secret_id}
                  onChange={(id) => set('secret_id', id)}
                />
              ) : (
                <p className="text-muted-foreground text-xs">
                  Select an organization in the top bar to pick a secret.
                </p>
              )}
            </fieldset>

            <fieldset className="border-border space-y-3 rounded-md border p-4">
              <legend className="text-muted-foreground px-1 text-xs font-semibold uppercase">
                Schema mapping
              </legend>
              <p className="text-muted-foreground text-xs">
                Optional source-column → dataset-column rename. Blank rows are ignored; no rows means
                passthrough.
              </p>
              {form.mapping.map((row, i) => (
                <div key={i} className="flex items-center gap-2">
                  <input
                    aria-label={`Source column ${i + 1}`}
                    value={row.source}
                    placeholder="source column"
                    onChange={(e) => {
                      const next = [...form.mapping]
                      next[i] = { ...next[i], source: e.target.value }
                      set('mapping', next)
                    }}
                    className={inputCls}
                  />
                  <span aria-hidden className="text-muted-foreground">
                    →
                  </span>
                  <input
                    aria-label={`Dataset column ${i + 1}`}
                    value={row.target}
                    placeholder="dataset column"
                    onChange={(e) => {
                      const next = [...form.mapping]
                      next[i] = { ...next[i], target: e.target.value }
                      set('mapping', next)
                    }}
                    className={inputCls}
                  />
                  <button
                    type="button"
                    aria-label={`Remove mapping ${i + 1}`}
                    onClick={() =>
                      set(
                        'mapping',
                        form.mapping.filter((_, j) => j !== i),
                      )
                    }
                    className="border-border hover:bg-muted rounded-md border px-2 py-2 text-sm"
                  >
                    ✕
                  </button>
                </div>
              ))}
              <button
                type="button"
                onClick={() => set('mapping', [...form.mapping, { source: '', target: '' }])}
                className="border-border hover:bg-muted rounded-md border px-3 py-1.5 text-sm"
              >
                Add mapping
              </button>
            </fieldset>

            <Field label="Dataset name" hint="Defaults to the connector name.">
              <input
                value={form.dataset_name}
                onChange={(e) => set('dataset_name', e.target.value)}
                className={inputCls}
              />
            </Field>

            <fieldset className="border-border space-y-3 rounded-md border p-4">
              <legend className="text-muted-foreground px-1 text-xs font-semibold uppercase">
                Schedule
              </legend>
              <label className="flex items-center gap-2 text-sm">
                <input
                  type="checkbox"
                  checked={form.enabled}
                  onChange={(e) => set('enabled', e.target.checked)}
                />
                Run on a schedule
              </label>
              {form.enabled ? (
                <div>
                  <div className="flex items-center gap-2">
                    <span className="text-sm">Every</span>
                    <input
                      aria-label="Interval value"
                      type="number"
                      min={1}
                      value={form.interval_value}
                      onChange={(e) => set('interval_value', Number(e.target.value))}
                      className={`${inputCls} w-24`}
                    />
                    <Select
                      value={form.interval_unit}
                      onValueChange={(v) => set('interval_unit', v as DurationUnit)}
                    >
                      <SelectTrigger aria-label="Interval unit" className="w-32">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="hours">hours</SelectItem>
                        <SelectItem value="days">days</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  {errors.interval_value ? (
                    <p className="text-destructive mt-1 text-xs">{errors.interval_value}</p>
                  ) : null}
                </div>
              ) : (
                <p className="text-muted-foreground text-xs">
                  Disabled — the connector still accepts a manual sync.
                </p>
              )}
            </fieldset>

            {formError ? (
              <p role="alert" className="text-destructive text-sm">
                {formError}
              </p>
            ) : null}

            <DialogFooter className="pt-2">
              <DialogClose asChild>
                <Button type="button" variant="outline">
                  Cancel
                </Button>
              </DialogClose>
              <Button type="submit" disabled={saveMutation.isPending}>
                {saveMutation.isPending ? 'Saving…' : isEdit ? 'Save changes' : 'Create connector'}
              </Button>
            </DialogFooter>
          </form>
      </DialogContent>
    </Dialog>
  )
}

const inputCls =
  'border-input focus:border-ring focus:ring-ring/30 mt-2 w-full rounded-md border px-3 py-2 text-sm focus:ring-2 focus:outline-none'

function Field({
  label,
  error,
  hint,
  required,
  children,
}: {
  label: string
  error?: string
  hint?: string
  required?: boolean
  children: React.ReactNode
}) {
  return (
    <label className="block">
      <span className="text-foreground block text-sm font-medium">
        {label}
        {required ? <span aria-hidden="true"> *</span> : null}
      </span>
      {children}
      {hint ? <span className="text-muted-foreground mt-1 block text-xs">{hint}</span> : null}
      {error ? <span className="text-destructive mt-1 block text-xs">{error}</span> : null}
    </label>
  )
}

// A 422 from the connector save carries field details (bad SQL identifier, a
// server with no AIFORGE_CONNECTOR_SECRET_KEY refusing a secret, …). Surface
// them rather than swallowing behind the generic message (trap #1).
function saveError(body: unknown, fallback: string): string {
  const message = errorMessage(body, fallback)
  const details = errorDetails(body)
  return details.length > 0 ? `${message} (${details.join('; ')})` : message
}

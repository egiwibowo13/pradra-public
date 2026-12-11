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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import {
  PAYLOAD_FIELDS,
  SECRET_TYPES,
  TYPE_LABELS,
  createSecret,
  deleteSecret,
  hintSummary,
  listSecrets,
  rotateSecret,
  type Secret,
  type SecretType,
} from '../../features/secrets/secrets'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'

// SecretsPage is the central Administration surface for the org secret store
// (P-148): a name is registered once here, then picked (not re-typed) when
// wiring a model adapter's API key or a connector's DB/S3 credential.
export function SecretsPage() {
  const orgId = useContextStore((s) => s.organizationId)
  const queryClient = useQueryClient()
  const [createOpen, setCreateOpen] = useState(false)
  const [rotateFor, setRotateFor] = useState<Secret | null>(null)
  const [deleteFor, setDeleteFor] = useState<Secret | null>(null)

  const secretsQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['secrets', orgId, ''],
    queryFn: () => listSecrets(orgId!),
  })

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ['secrets', orgId] })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteSecret(orgId!, id),
    onSuccess: () => {
      toast.success('Secret deleted')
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
      <MissingWorkspaceNotice message="Select an organization in the top bar to manage secrets." />
    )
  }

  const columns: Column<Secret>[] = [
    { key: 'name', header: 'Name', render: (s) => <span className="font-medium">{s.name}</span> },
    { key: 'type', header: 'Type', className: 'text-muted-foreground', render: (s) => TYPE_LABELS[s.type] },
    { key: 'hint', header: 'Hint', className: 'text-muted-foreground font-mono text-xs', render: (s) => hintSummary(s) },
    {
      key: 'rotated',
      header: 'Rotated',
      className: 'text-muted-foreground',
      render: (s) => (s.rotated_at ? new Date(s.rotated_at).toLocaleDateString() : 'never'),
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (s) => (
        <div className="flex justify-end gap-2">
          <Button size="sm" variant="ghost" onClick={() => setRotateFor(s)}>
            Rotate
          </Button>
          <Button size="sm" variant="ghost" onClick={() => setDeleteFor(s)}>
            Delete
          </Button>
        </div>
      ),
    },
  ]

  return (
    <div className="space-y-6">
      <PageHeader
        title="Secrets"
        description="Named, typed credentials sealed once and reused across model adapters and connectors — pick one instead of re-typing a key every time."
        actions={<Button onClick={() => setCreateOpen(true)}>New secret</Button>}
      />

      <DataTable
        columns={columns}
        rows={secretsQuery.data}
        rowKey={(s) => s.id}
        isLoading={secretsQuery.isLoading}
        isError={secretsQuery.isError}
        emptyTitle="No secrets yet"
        emptyDescription="Register a credential here, then pick it when creating a model adapter or connector."
      />

      <CreateDialog orgId={orgId} open={createOpen} onOpenChange={setCreateOpen} onCreated={invalidate} />
      <RotateDialog
        orgId={orgId}
        secret={rotateFor}
        onOpenChange={(v) => !v && setRotateFor(null)}
        onRotated={invalidate}
      />

      <ConfirmDialog
        open={!!deleteFor}
        onOpenChange={(v) => !v && setDeleteFor(null)}
        title={`Delete "${deleteFor?.name}"?`}
        description="Refused if a model adapter or connector still references this secret — re-point them to a different secret first."
        confirmLabel="Delete"
        onConfirm={() => deleteFor && deleteMutation.mutate(deleteFor.id)}
      />
    </div>
  )
}

function CreateDialog({
  orgId,
  open,
  onOpenChange,
  onCreated,
}: {
  orgId: string
  open: boolean
  onOpenChange: (v: boolean) => void
  onCreated: () => void
}) {
  const [name, setName] = useState('')
  const [type, setType] = useState<SecretType>('llm_api_key')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState('')

  const reset = () => {
    setName('')
    setType('llm_api_key')
    setFields({})
    setFormError('')
  }

  const mutation = useMutation({
    mutationFn: () => createSecret(orgId, { name: name.trim(), type, payload: fields }),
    onSuccess: () => {
      toast.success('Secret created')
      reset()
      onOpenChange(false)
      onCreated()
    },
    onError: (e: Error) => setFormError(e.message),
  })

  const payloadFields = PAYLOAD_FIELDS[type]
  const canSubmit = name.trim() && payloadFields.every((f) => !f.secret || fields[f.key]?.trim())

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
          <DialogTitle>New secret</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div>
            <Label htmlFor="new-secret-name">Name</Label>
            <Input id="new-secret-name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div>
            <Label htmlFor="new-secret-type">Type</Label>
            <Select
              value={type}
              onValueChange={(v) => {
                setType(v as SecretType)
                setFields({})
              }}
            >
              <SelectTrigger id="new-secret-type">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {SECRET_TYPES.map((t) => (
                  <SelectItem key={t} value={t}>
                    {TYPE_LABELS[t]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {payloadFields.map((f) => (
            <div key={f.key}>
              <Label htmlFor={`new-secret-${f.key}`}>{f.label}</Label>
              <Input
                id={`new-secret-${f.key}`}
                type={f.secret ? 'password' : 'text'}
                autoComplete={f.secret ? 'new-password' : 'off'}
                value={fields[f.key] ?? ''}
                onChange={(e) => setFields((prev) => ({ ...prev, [f.key]: e.target.value }))}
              />
            </div>
          ))}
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
          <Button disabled={!canSubmit || mutation.isPending} onClick={() => mutation.mutate()}>
            Create
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function RotateDialog({
  orgId,
  secret,
  onOpenChange,
  onRotated,
}: {
  orgId: string
  secret: Secret | null
  onOpenChange: (v: boolean) => void
  onRotated: () => void
}) {
  const [fields, setFields] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState('')

  const mutation = useMutation({
    mutationFn: () => rotateSecret(orgId, secret!.id, fields),
    onSuccess: () => {
      toast.success('Secret rotated')
      setFields({})
      setFormError('')
      onOpenChange(false)
      onRotated()
    },
    onError: (e: Error) => setFormError(e.message),
  })

  if (!secret) return null
  const payloadFields = PAYLOAD_FIELDS[secret.type]
  const canSubmit = payloadFields.every((f) => !f.secret || fields[f.key]?.trim())

  return (
    <Dialog open={!!secret} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Rotate "{secret.name}"</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <p className="text-muted-foreground text-xs">
            Replaces the stored value in place. Every adapter or connector referencing this secret picks
            up the new value with no re-pin needed.
          </p>
          {payloadFields.map((f) => (
            <div key={f.key}>
              <Label htmlFor={`rotate-${f.key}`}>{f.label}</Label>
              <Input
                id={`rotate-${f.key}`}
                type={f.secret ? 'password' : 'text'}
                autoComplete={f.secret ? 'new-password' : 'off'}
                value={fields[f.key] ?? ''}
                onChange={(e) => setFields((prev) => ({ ...prev, [f.key]: e.target.value }))}
              />
            </div>
          ))}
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
          <Button disabled={!canSubmit || mutation.isPending} onClick={() => mutation.mutate()}>
            Rotate
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

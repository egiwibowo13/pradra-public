import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import {
  PAYLOAD_FIELDS,
  TYPE_LABELS,
  createSecret,
  hintSummary,
  listSecrets,
  type SecretType,
} from '../../features/secrets/secrets'
import { toast } from '../../stores/toast'
import { Button } from '../ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../ui/dialog'
import { Input } from '../ui/input'
import { Label } from '../ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select'

interface SecretPickerProps {
  orgId: string
  type: SecretType
  value: string
  onChange: (secretId: string) => void
  /** Placeholder shown when nothing is picked. */
  placeholder?: string
  /** Id put on the select trigger so a <Label htmlFor> can name it. */
  triggerId?: string
}

// SecretPicker lets a form pick an existing central secret (P-148) of a given
// type, or create a new one inline without leaving the dialog. It replaces
// raw inline credential inputs in the model adapter and connector forms.
export function SecretPicker({
  orgId,
  type,
  value,
  onChange,
  placeholder,
  triggerId,
}: SecretPickerProps) {
  const queryClient = useQueryClient()
  const [createOpen, setCreateOpen] = useState(false)

  const secretsQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['secrets', orgId, type],
    queryFn: () => listSecrets(orgId, type),
  })
  const secrets = secretsQuery.data ?? []

  return (
    <div className="flex items-end gap-2">
      <div className="flex-1">
        <Select value={value} onValueChange={onChange}>
          <SelectTrigger id={triggerId}>
            <SelectValue placeholder={placeholder ?? `Choose a ${TYPE_LABELS[type].toLowerCase()}…`} />
          </SelectTrigger>
          <SelectContent>
            {secrets.map((s) => (
              <SelectItem key={s.id} value={s.id}>
                {s.name} · {hintSummary(s)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <Button type="button" variant="outline" size="sm" onClick={() => setCreateOpen(true)}>
        New secret
      </Button>
      <CreateSecretDialog
        orgId={orgId}
        type={type}
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={(id) => {
          onChange(id)
          void queryClient.invalidateQueries({ queryKey: ['secrets', orgId, type] })
        }}
      />
    </div>
  )
}

function CreateSecretDialog({
  orgId,
  type,
  open,
  onOpenChange,
  onCreated,
}: {
  orgId: string
  type: SecretType
  open: boolean
  onOpenChange: (v: boolean) => void
  onCreated: (secretId: string) => void
}) {
  const [name, setName] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})

  const reset = () => {
    setName('')
    setFields({})
  }

  const mutation = useMutation({
    mutationFn: () => createSecret(orgId, { name, type, payload: fields }),
    onSuccess: (created) => {
      toast.success('Secret created')
      reset()
      onOpenChange(false)
      onCreated(created.id)
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const payloadFields = PAYLOAD_FIELDS[type]
  const canSubmit = name.trim() && payloadFields.every((f) => !f.secret || fields[f.key]?.trim())

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>New {TYPE_LABELS[type].toLowerCase()}</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div>
            <Label htmlFor="secret-name">Name</Label>
            <Input id="secret-name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          {payloadFields.map((f) => (
            <div key={f.key}>
              <Label htmlFor={`secret-field-${f.key}`}>{f.label}</Label>
              <Input
                id={`secret-field-${f.key}`}
                type={f.secret ? 'password' : 'text'}
                autoComplete={f.secret ? 'new-password' : 'off'}
                value={fields[f.key] ?? ''}
                onChange={(e) => setFields((prev) => ({ ...prev, [f.key]: e.target.value }))}
              />
            </div>
          ))}
          <p className="text-muted-foreground text-xs">Sealed on save. Never shown again.</p>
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

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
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
import {
  PLUGIN_TYPES,
  TYPE_HELP,
  TYPE_LABELS,
  listPlugins,
  registerPlugin,
  type Plugin,
  type PluginType,
} from '../../features/plugins/plugins'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'

// PluginsPage is the org-scoped plugin registry (P-122): extend the platform
// with your own algorithm/connector/metric/transform code, packaged as a
// digest-pinned OCI image and run out-of-process in the isolated plugin runtime.
export function PluginsPage() {
  const orgId = useContextStore((s) => s.organizationId)
  const navigate = useNavigate()
  const [typeFilter, setTypeFilter] = useState<PluginType | 'all'>('all')
  const [createOpen, setCreateOpen] = useState(false)

  const pluginsQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['plugins', orgId, typeFilter],
    queryFn: () => listPlugins(orgId!, typeFilter === 'all' ? undefined : typeFilter),
  })

  if (!orgId) {
    return (
      <MissingWorkspaceNotice message="Select an organization in the top bar to manage plugins." />
    )
  }

  const columns: Column<Plugin>[] = [
    { key: 'name', header: 'Name', render: (p) => <span className="font-medium">{p.name}</span> },
    {
      key: 'type',
      header: 'Type',
      className: 'text-muted-foreground',
      render: (p) => TYPE_LABELS[p.type],
    },
    { key: 'status', header: 'Status', render: (p) => <StatusBadge status={p.status} /> },
    {
      key: 'certified',
      header: 'Scope',
      className: 'text-muted-foreground',
      render: (p) => (p.certified ? 'Certified (global)' : 'Org-scoped'),
    },
    {
      key: 'versions',
      header: 'Versions',
      className: 'text-muted-foreground',
      render: (p) => p.versions?.length ?? 0,
    },
  ]

  return (
    <div className="space-y-6">
      <PageHeader
        title="Plugins"
        description="Extend the platform with your own algorithm, connector, metric, or transform code. A plugin is a digest-pinned OCI image + manifest, run out-of-process in the isolated plugin runtime — never inside the control plane."
        actions={<Button onClick={() => setCreateOpen(true)}>Register plugin</Button>}
      />

      <div className="flex items-center gap-2">
        <Label htmlFor="plugin-type-filter" className="text-muted-foreground mb-0 text-sm">
          Type
        </Label>
        <Select value={typeFilter} onValueChange={(v) => setTypeFilter(v as PluginType | 'all')}>
          <SelectTrigger id="plugin-type-filter" className="w-48">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">All types</SelectItem>
            {PLUGIN_TYPES.map((t) => (
              <SelectItem key={t} value={t}>
                {TYPE_LABELS[t]}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <DataTable
        columns={columns}
        rows={pluginsQuery.data}
        rowKey={(p) => p.id}
        isLoading={pluginsQuery.isLoading}
        isError={pluginsQuery.isError}
        onRowClick={(p) => navigate(`/plugins/${p.id}`)}
        emptyTitle="No plugins yet"
        emptyDescription="Register a plugin, add a digest-pinned version, validate it, then enable and grant it to workspaces."
      />

      <RegisterDialog
        orgId={orgId}
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={(p) => navigate(`/plugins/${p.id}`)}
      />
    </div>
  )
}

function RegisterDialog({
  orgId,
  open,
  onOpenChange,
  onCreated,
}: {
  orgId: string
  open: boolean
  onOpenChange: (v: boolean) => void
  onCreated: (p: Plugin) => void
}) {
  const queryClient = useQueryClient()
  const [name, setName] = useState('')
  const [type, setType] = useState<PluginType>('algorithm')
  const [description, setDescription] = useState('')
  const [formError, setFormError] = useState('')

  const reset = () => {
    setName('')
    setType('algorithm')
    setDescription('')
    setFormError('')
  }

  const mutation = useMutation({
    mutationFn: () => registerPlugin(orgId, { name: name.trim(), type, description: description.trim() }),
    onSuccess: (p) => {
      toast.success('Plugin registered')
      void queryClient.invalidateQueries({ queryKey: ['plugins', orgId] })
      reset()
      onOpenChange(false)
      onCreated(p)
    },
    onError: (e: Error) => setFormError(e.message),
  })

  const canSubmit = /^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$/.test(name.trim())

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
          <DialogTitle>Register plugin</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div>
            <Label htmlFor="new-plugin-type">Type</Label>
            <Select value={type} onValueChange={(v) => setType(v as PluginType)}>
              <SelectTrigger id="new-plugin-type">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {PLUGIN_TYPES.map((t) => (
                  <SelectItem key={t} value={t}>
                    {TYPE_LABELS[t]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-muted-foreground mt-1 text-xs">{TYPE_HELP[type]}</p>
          </div>
          <div>
            <Label htmlFor="new-plugin-name">Name</Label>
            <Input
              id="new-plugin-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="xgb-fair"
            />
            <p className="text-muted-foreground mt-1 text-xs">
              2–64 chars, lowercase alphanumeric and hyphens.
            </p>
          </div>
          <div>
            <Label htmlFor="new-plugin-desc">Description</Label>
            <Input
              id="new-plugin-desc"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
            />
          </div>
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
            Register
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

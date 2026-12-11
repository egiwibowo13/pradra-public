import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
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
import {
  TYPE_LABELS,
  addPluginVersion,
  canEnable,
  canValidate,
  certifyPlugin,
  currentInterface,
  deletePlugin,
  digestShort,
  enablePluginVersion,
  getPlugin,
  grantPlugin,
  listPluginGrants,
  listWorkspaces,
  pluginTransitions,
  revokePlugin,
  setPluginStatus,
  validatePluginVersion,
  type Plugin,
  type PluginGrant,
  type PluginStatus,
  type PluginVersion,
} from '../../features/plugins/plugins'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'

const STATUS_ACTION_LABEL: Record<string, string> = {
  deprecated: 'Deprecate',
  disabled: 'Disable',
  enabled: 'Re-enable',
}

export function PluginDetailPage() {
  const { pluginId = '' } = useParams()
  const orgId = useContextStore((s) => s.organizationId)
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [addOpen, setAddOpen] = useState(false)
  const [grantOpen, setGrantOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [revokeFor, setRevokeFor] = useState<PluginGrant | null>(null)

  const pluginQuery = useQuery({
    enabled: !!orgId && !!pluginId,
    queryKey: ['plugin', orgId, pluginId],
    queryFn: () => getPlugin(orgId!, pluginId),
  })
  const plugin = pluginQuery.data

  const grantsQuery = useQuery({
    enabled: !!orgId && !!pluginId,
    queryKey: ['plugin-grants', orgId, pluginId],
    queryFn: () => listPluginGrants(orgId!, pluginId),
  })

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['plugin', orgId, pluginId] })
    void queryClient.invalidateQueries({ queryKey: ['plugins', orgId] })
  }
  const invalidateGrants = () =>
    void queryClient.invalidateQueries({ queryKey: ['plugin-grants', orgId, pluginId] })

  const versionMutation = useMutation({
    mutationFn: (fn: () => Promise<PluginVersion>) => fn(),
    onSuccess: () => {
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const statusMutation = useMutation({
    mutationFn: (status: PluginStatus) => setPluginStatus(orgId!, pluginId, status),
    onSuccess: (p) => {
      toast.success(`Plugin ${p.status}`)
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const certifyMutation = useMutation({
    mutationFn: (certified: boolean) => certifyPlugin(orgId!, pluginId, certified),
    onSuccess: (p) => {
      toast.success(p.certified ? 'Plugin certified (global)' : 'Certification removed')
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const deleteMutation = useMutation({
    mutationFn: () => deletePlugin(orgId!, pluginId),
    onSuccess: () => {
      toast.success('Plugin deleted')
      navigate('/plugins')
    },
    onError: (e: Error) => {
      toast.error(e.message)
      setDeleteOpen(false)
    },
  })

  const revokeMutation = useMutation({
    mutationFn: (workspaceId: string) => revokePlugin(orgId!, pluginId, workspaceId),
    onSuccess: () => {
      toast.success('Grant revoked')
      setRevokeFor(null)
      invalidateGrants()
    },
    onError: (e: Error) => {
      toast.error(e.message)
      setRevokeFor(null)
    },
  })

  if (!orgId) {
    return (
      <MissingWorkspaceNotice message="Select an organization in the top bar." />
    )
  }
  if (pluginQuery.isError) {
    return <p className="text-destructive text-sm">Failed to load plugin.</p>
  }
  if (!plugin) {
    return <p className="text-muted-foreground text-sm">Loading…</p>
  }

  const versionColumns: Column<PluginVersion>[] = [
    { key: 'version', header: 'Version', render: (v) => `v${v.version}` },
    {
      key: 'digest',
      header: 'Image',
      className: 'font-mono text-xs text-muted-foreground',
      render: (v) => digestShort(v.image_digest),
    },
    {
      key: 'interface',
      header: 'Interface',
      className: 'text-muted-foreground',
      render: (v) => v.interface_version,
    },
    { key: 'status', header: 'Status', render: (v) => <StatusBadge status={v.status} /> },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (v) => (
        <div className="flex justify-end gap-2">
          {canValidate(v.status) ? (
            <Button
              size="sm"
              variant="ghost"
              disabled={versionMutation.isPending}
              onClick={() => versionMutation.mutate(() => validatePluginVersion(orgId, pluginId, v.id))}
            >
              Validate
            </Button>
          ) : null}
          {canEnable(v.status) ? (
            <Button
              size="sm"
              disabled={versionMutation.isPending}
              onClick={() => versionMutation.mutate(() => enablePluginVersion(orgId, pluginId, v.id))}
            >
              Enable
            </Button>
          ) : null}
        </div>
      ),
    },
  ]

  const grantColumns: Column<PluginGrant>[] = [
    {
      key: 'workspace',
      header: 'Workspace',
      className: 'font-mono text-xs',
      render: (g) => g.workspace_id,
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (g) => (
        <Button size="sm" variant="ghost" onClick={() => setRevokeFor(g)}>
          Revoke
        </Button>
      ),
    },
  ]

  return (
    <div className="space-y-6">
      <PageHeader
        breadcrumb={
          <Link to="/plugins" className="text-muted-foreground hover:text-foreground text-sm">
            ← Plugins
          </Link>
        }
        title={plugin.name}
        badge={
          <>
            <StatusBadge status={plugin.status} />
            {plugin.certified ? (
              <span className="rounded-full bg-success-bg px-2 py-0.5 text-xs font-medium text-success-fg">
                certified
              </span>
            ) : null}
          </>
        }
        description={`${TYPE_LABELS[plugin.type]} plugin${plugin.description ? ` · ${plugin.description}` : ''}`}
        actions={
          <>
            <Button onClick={() => setAddOpen(true)}>Add version</Button>
            {pluginTransitions(plugin.status).map((s) => (
              <Button
                key={s}
                variant="outline"
                disabled={statusMutation.isPending}
                onClick={() => statusMutation.mutate(s)}
              >
                {STATUS_ACTION_LABEL[s] ?? s}
              </Button>
            ))}
            <Button
              variant="outline"
              disabled={certifyMutation.isPending}
              onClick={() => certifyMutation.mutate(!plugin.certified)}
            >
              {plugin.certified ? 'Uncertify' : 'Certify (platform)'}
            </Button>
            <Button variant="outline" onClick={() => setDeleteOpen(true)}>
              Delete
            </Button>
          </>
        }
      />

      <section className="space-y-2">
        <h2 className="text-title">Versions</h2>
        <p className="text-muted-foreground text-sm">
          Each version pins an immutable OCI image by digest. Validate runs a smoke invocation in the
          isolated runtime; enable makes the version usable by a granted workspace.
        </p>
        <DataTable
          columns={versionColumns}
          rows={plugin.versions ?? []}
          rowKey={(v) => v.id}
          emptyTitle="No versions yet"
          emptyDescription="Add a digest-pinned version to validate and enable."
        />
      </section>

      <section className="space-y-2">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="text-title">Grants</h2>
            <p className="text-muted-foreground text-sm">
              Workspaces of this organization allowed to use the plugin. Cross-tenant sharing is
              certification, not a grant.
            </p>
          </div>
          <Button size="sm" variant="outline" onClick={() => setGrantOpen(true)}>
            Grant workspace
          </Button>
        </div>
        <DataTable
          columns={grantColumns}
          rows={grantsQuery.data}
          rowKey={(g) => g.workspace_id}
          isLoading={grantsQuery.isLoading}
          isError={grantsQuery.isError}
          emptyTitle="No grants"
          emptyDescription="Grant a workspace to let it use this plugin."
        />
      </section>

      <AddVersionDialog
        orgId={orgId}
        plugin={plugin}
        open={addOpen}
        onOpenChange={setAddOpen}
        onAdded={invalidate}
      />
      <GrantDialog
        orgId={orgId}
        pluginId={pluginId}
        open={grantOpen}
        onOpenChange={setGrantOpen}
        onGranted={invalidateGrants}
      />

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={`Delete "${plugin.name}"?`}
        description="Soft-deletes the plugin. Consider Disable instead if it may still be referenced."
        confirmLabel="Delete"
        onConfirm={() => deleteMutation.mutate()}
      />
      <ConfirmDialog
        open={!!revokeFor}
        onOpenChange={(v) => !v && setRevokeFor(null)}
        title="Revoke grant?"
        description="The workspace can no longer use this plugin for new references."
        confirmLabel="Revoke"
        onConfirm={() => revokeFor && revokeMutation.mutate(revokeFor.workspace_id)}
      />
    </div>
  )
}

function AddVersionDialog({
  orgId,
  plugin,
  open,
  onOpenChange,
  onAdded,
}: {
  orgId: string
  plugin: Plugin
  open: boolean
  onOpenChange: (v: boolean) => void
  onAdded: () => void
}) {
  const [imageRef, setImageRef] = useState('')
  const [digest, setDigest] = useState('')
  const [iface, setIface] = useState(currentInterface(plugin.type))
  const [entrypoint, setEntrypoint] = useState('/run')
  const [egress, setEgress] = useState('')
  const [formError, setFormError] = useState('')

  const reset = () => {
    setImageRef('')
    setDigest('')
    setIface(currentInterface(plugin.type))
    setEntrypoint('/run')
    setEgress('')
    setFormError('')
  }

  const mutation = useMutation({
    mutationFn: () =>
      addPluginVersion(orgId, plugin.id, {
        image_ref: imageRef.trim(),
        image_digest: digest.trim(),
        interface_version: iface.trim(),
        manifest: {
          type: plugin.type,
          interface_version: iface.trim(),
          entrypoint: entrypoint.trim().split(/\s+/).filter(Boolean),
          ...(plugin.type === 'connector' && egress.trim()
            ? { egress: egress.split(',').map((s) => s.trim()).filter(Boolean) }
            : {}),
        },
      }),
    onSuccess: () => {
      toast.success('Version added')
      reset()
      onOpenChange(false)
      onAdded()
    },
    onError: (e: Error) => setFormError(e.message),
  })

  // The digest must be sha256:<64 hex> — validated server-side, but gate the
  // button so an obviously-bad tag isn't submitted.
  const canSubmit =
    imageRef.trim() && /^sha256:[0-9a-f]{64}$/.test(digest.trim().toLowerCase()) && entrypoint.trim()

  return (
    <Dialog
      open={open}
      onOpenChange={(v) => {
        if (!v) reset()
        onOpenChange(v)
      }}
    >
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Add version — {plugin.name}</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div>
            <Label htmlFor="ver-image-ref">Image reference</Label>
            <Input
              id="ver-image-ref"
              value={imageRef}
              onChange={(e) => setImageRef(e.target.value)}
              placeholder="registry.example.com/xgb-fair"
            />
          </div>
          <div>
            <Label htmlFor="ver-digest">Image digest</Label>
            <Input
              id="ver-digest"
              value={digest}
              onChange={(e) => setDigest(e.target.value)}
              placeholder="sha256:…"
              className="font-mono text-xs"
            />
            <p className="text-muted-foreground mt-1 text-xs">
              A content digest, not a mutable tag — sha256 + 64 hex.
            </p>
          </div>
          <div>
            <Label htmlFor="ver-interface">Interface version</Label>
            <Select value={iface} onValueChange={setIface}>
              <SelectTrigger id="ver-interface">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={currentInterface(plugin.type)}>
                  {currentInterface(plugin.type)}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div>
            <Label htmlFor="ver-entrypoint">Entrypoint</Label>
            <Input
              id="ver-entrypoint"
              value={entrypoint}
              onChange={(e) => setEntrypoint(e.target.value)}
              placeholder="/run"
            />
            <p className="text-muted-foreground mt-1 text-xs">
              The command to run (space-separated).
            </p>
          </div>
          {plugin.type === 'connector' ? (
            <div>
              <Label htmlFor="ver-egress">Egress allowlist</Label>
              <Input
                id="ver-egress"
                value={egress}
                onChange={(e) => setEgress(e.target.value)}
                placeholder="db.example.com:5432, api.example.com:443"
              />
              <p className="text-muted-foreground mt-1 text-xs">
                Comma-separated destinations. Only connectors may declare egress; everything else is
                denied.
              </p>
            </div>
          ) : null}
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
            Add version
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function GrantDialog({
  orgId,
  pluginId,
  open,
  onOpenChange,
  onGranted,
}: {
  orgId: string
  pluginId: string
  open: boolean
  onOpenChange: (v: boolean) => void
  onGranted: () => void
}) {
  const [workspaceId, setWorkspaceId] = useState('')
  const [formError, setFormError] = useState('')

  const workspacesQuery = useQuery({
    enabled: open,
    queryKey: ['workspaces-for-grant', orgId],
    queryFn: () => listWorkspaces(orgId),
  })

  const mutation = useMutation({
    mutationFn: () => grantPlugin(orgId, pluginId, workspaceId),
    onSuccess: () => {
      toast.success('Workspace granted')
      setWorkspaceId('')
      setFormError('')
      onOpenChange(false)
      onGranted()
    },
    onError: (e: Error) => setFormError(e.message),
  })

  return (
    <Dialog
      open={open}
      onOpenChange={(v) => {
        if (!v) {
          setWorkspaceId('')
          setFormError('')
        }
        onOpenChange(v)
      }}
    >
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Grant workspace</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div>
            <Label htmlFor="grant-workspace">Workspace</Label>
            <Select value={workspaceId} onValueChange={setWorkspaceId}>
              <SelectTrigger id="grant-workspace">
                <SelectValue placeholder="Select a workspace" />
              </SelectTrigger>
              <SelectContent>
                {(workspacesQuery.data ?? []).map((w) => (
                  <SelectItem key={w.id} value={w.id}>
                    {w.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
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
          <Button disabled={!workspaceId || mutation.isPending} onClick={() => mutation.mutate()}>
            Grant
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

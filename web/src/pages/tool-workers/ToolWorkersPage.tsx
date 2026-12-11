import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'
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
import { listAgentTools } from '../../features/agenttool/agenttool'
import {
  POOL_STATUSES,
  POOL_STATUS_LABELS,
  createToolWorkerPool,
  deleteToolWorkerPool,
  listToolWorkerPools,
  listToolWorkers,
  relativeSeen,
  updateToolWorkerPool,
  type ToolWorkerPool,
  type ToolWorkerPoolStatus,
} from '../../features/toolworker/toolworker'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'

// ToolWorkersPage is the first step of onboarding a product onto Pradra as its
// AI backend (P-201): a pool must exist before `runWorker()` can register into
// it, so without this page that path starts with a curl. A pool is a name a
// product's worker replicas connect to; jobs are claimed by whichever replica
// polls first, never routed to a named instance.
export function ToolWorkersPage() {
  const orgId = useContextStore((s) => s.organizationId)
  const queryClient = useQueryClient()
  const [formFor, setFormFor] = useState<ToolWorkerPool | null | undefined>(undefined)
  const [deleteFor, setDeleteFor] = useState<ToolWorkerPool | null>(null)
  const [deleteError, setDeleteError] = useState('')
  const [expanded, setExpanded] = useState<string | null>(null)

  const poolsQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['tool-worker-pools', orgId],
    queryFn: () => listToolWorkerPools(orgId!),
  })
  const pools = poolsQuery.data ?? []

  // Tool counts come from the org's tool registry rather than a per-pool
  // endpoint: the registry is one request, and `worker_pool_id` is already on
  // every row.
  const toolsQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['agent-tools', orgId],
    queryFn: () => listAgentTools(orgId!),
  })
  const toolCounts = new Map<string, number>()
  for (const t of toolsQuery.data ?? []) {
    if (t.worker_pool_id) toolCounts.set(t.worker_pool_id, (toolCounts.get(t.worker_pool_id) ?? 0) + 1)
  }

  const workerQueries = useQueries({
    queries: pools.map((p) => ({
      queryKey: ['tool-workers', orgId, p.id],
      queryFn: () => listToolWorkers(orgId!, p.id),
      // Connected workers heartbeat; a page left open should not go stale.
      refetchInterval: 30_000,
    })),
  })
  const workersByPool = new Map(pools.map((p, i) => [p.id, workerQueries[i]?.data ?? []]))

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['tool-worker-pools', orgId] })
    void queryClient.invalidateQueries({ queryKey: ['agent-tools', orgId] })
  }

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteToolWorkerPool(orgId!, id),
    onSuccess: () => {
      toast.success('Worker pool deleted')
      setDeleteFor(null)
      setDeleteError('')
      invalidate()
    },
    // A 409 here is the guard working, not an outage: the pool still has tools
    // bound to it. Surface the server's own words — that reason is what the
    // operator acts on — and leave the dialog open with the pool intact.
    onError: (e: Error) => setDeleteError(e.message),
  })

  const statusMutation = useMutation({
    mutationFn: (p: ToolWorkerPool) =>
      updateToolWorkerPool(orgId!, p.id, {
        name: p.name,
        description: p.description,
        status: p.status === 'active' ? 'disabled' : 'active',
      }),
    onSuccess: (p) => {
      toast.success(p.status === 'active' ? 'Pool enabled' : 'Pool disabled')
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  if (!orgId) {
    return (
      <MissingWorkspaceNotice message="Select an organization in the top bar to manage tool worker pools." />
    )
  }

  const columns: Column<ToolWorkerPool>[] = [
    { key: 'name', header: 'Name', render: (p) => <span className="font-medium">{p.name}</span> },
    {
      key: 'description',
      header: 'Description',
      className: 'text-muted-foreground',
      render: (p) => p.description || '—',
    },
    { key: 'status', header: 'Status', render: (p) => <StatusBadge status={p.status} /> },
    {
      key: 'workers',
      header: 'Workers',
      className: 'tabular-nums',
      render: (p) => {
        const n = workersByPool.get(p.id)?.length ?? 0
        // Zero connected workers is the normal state right after creating a
        // pool — the pool exists first, on purpose. Neutral, never an error.
        return n > 0 ? n : <span className="text-muted-foreground">None connected</span>
      },
    },
    {
      key: 'tools',
      header: 'Tools',
      className: 'tabular-nums text-muted-foreground',
      render: (p) => toolCounts.get(p.id) ?? 0,
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (p) => (
        <div className="flex justify-end gap-1">
          <Button
            size="sm"
            variant="ghost"
            onClick={(e) => {
              e.stopPropagation()
              setFormFor(p)
            }}
          >
            Edit
          </Button>
          <Button
            size="sm"
            variant="ghost"
            disabled={statusMutation.isPending}
            onClick={(e) => {
              e.stopPropagation()
              statusMutation.mutate(p)
            }}
          >
            {p.status === 'active' ? 'Disable' : 'Enable'}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            onClick={(e) => {
              e.stopPropagation()
              setDeleteError('')
              setDeleteFor(p)
            }}
          >
            Delete
          </Button>
        </div>
      ),
    },
  ]

  const selected = pools.find((p) => p.id === expanded) ?? null

  return (
    <div className="space-y-6">
      <PageHeader
        title="Tool workers"
        description={
          <>
            A pool is the name your product&apos;s worker processes connect to. Create it here first,
            then run <code className="text-xs">runWorker()</code> in your own code — its tools
            register themselves and appear below.
          </>
        }
        actions={<Button onClick={() => setFormFor(null)}>New pool</Button>}
      />

      <DataTable
        columns={columns}
        rows={pools}
        rowKey={(p) => p.id}
        onRowClick={(p) => setExpanded((cur) => (cur === p.id ? null : p.id))}
        isLoading={poolsQuery.isLoading}
        isError={poolsQuery.isError}
        emptyTitle="No worker pools yet"
        emptyDescription="Create a pool, then point runWorker({ pool: '…' }) at its name."
      />

      {selected ? (
        <WorkerList pool={selected} workers={workersByPool.get(selected.id) ?? []} />
      ) : null}

      <PoolFormDialog
        orgId={orgId}
        pool={formFor}
        open={formFor !== undefined}
        onOpenChange={(v) => !v && setFormFor(undefined)}
        onSaved={invalidate}
      />

      <ConfirmDialog
        open={!!deleteFor}
        onOpenChange={(v) => {
          if (!v) {
            setDeleteFor(null)
            setDeleteError('')
          }
        }}
        title={`Delete pool "${deleteFor?.name}"?`}
        description={
          deleteError ||
          'Connected workers stop being able to register. Refused while any tool is still bound to this pool.'
        }
        confirmLabel="Delete"
        danger
        pending={deleteMutation.isPending}
        onConfirm={() => deleteFor && deleteMutation.mutate(deleteFor.id)}
      />
    </div>
  )
}

function WorkerList({
  pool,
  workers,
}: {
  pool: ToolWorkerPool
  workers: { id: string; instance_id: string; sdk_version?: string; tool_names?: string[]; last_seen_at: string }[]
}) {
  return (
    <section className="border-border bg-card rounded-lg border p-4">
      <div className="flex items-center justify-between">
        <h2 className="text-sm font-medium">Workers connected to “{pool.name}”</h2>
        <span className="text-muted-foreground text-xs">
          Observability only — a job is claimed by whichever worker polls first.
        </span>
      </div>
      {workers.length === 0 ? (
        <p className="text-muted-foreground mt-3 text-sm">
          No worker has connected yet. The pool is created first; start your process with{' '}
          <code className="text-xs">runWorker(&#123; pool: &apos;{pool.name}&apos; &#125;)</code> and
          it will appear here.
        </p>
      ) : (
        <ul className="mt-3 space-y-3">
          {workers.map((w) => (
            <li key={w.id} className="border-border/60 rounded-md border p-3 text-sm">
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <span className="font-medium">{w.instance_id}</span>
                <span
                  className="text-muted-foreground text-xs"
                  title={new Date(w.last_seen_at).toLocaleString()}
                >
                  last seen {relativeSeen(w.last_seen_at)}
                </span>
              </div>
              <p className="text-muted-foreground mt-1 text-xs">
                SDK {w.sdk_version || 'unknown'} · {(w.tool_names ?? []).length} tools
              </p>
              {(w.tool_names ?? []).length > 0 ? (
                <p className="mt-1 text-xs">{(w.tool_names ?? []).join(', ')}</p>
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function PoolFormDialog({
  orgId,
  pool,
  open,
  onOpenChange,
  onSaved,
}: {
  orgId: string
  // null = create, a pool = edit, undefined = closed.
  pool: ToolWorkerPool | null | undefined
  open: boolean
  onOpenChange: (v: boolean) => void
  onSaved: () => void
}) {
  const editing = !!pool
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [status, setStatus] = useState<ToolWorkerPoolStatus>('active')
  const [formError, setFormError] = useState('')
  // Re-seed the fields whenever the dialog is opened for a different pool.
  const [seededFor, setSeededFor] = useState<string | null>(null)
  const seedKey = pool?.id ?? 'new'
  if (open && seededFor !== seedKey) {
    setSeededFor(seedKey)
    setName(pool?.name ?? '')
    setDescription(pool?.description ?? '')
    setStatus(pool?.status ?? 'active')
    setFormError('')
  }

  const mutation = useMutation({
    mutationFn: () => {
      const body = { name: name.trim(), description: description.trim(), status }
      return pool ? updateToolWorkerPool(orgId, pool.id, body) : createToolWorkerPool(orgId, body)
    },
    onSuccess: () => {
      toast.success(editing ? 'Pool updated' : 'Pool created')
      setSeededFor(null)
      onOpenChange(false)
      onSaved()
    },
    onError: (e: Error) => setFormError(e.message),
  })

  return (
    <Dialog
      open={open}
      onOpenChange={(v) => {
        if (!v) setSeededFor(null)
        onOpenChange(v)
      }}
    >
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{editing ? 'Edit worker pool' : 'New worker pool'}</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div>
            <Label htmlFor="pool-name">Name</Label>
            <Input
              id="pool-name"
              value={name}
              placeholder="orders-api"
              onChange={(e) => setName(e.target.value)}
            />
            <p className="text-muted-foreground mt-1 text-xs">
              The name your worker passes to <code>runWorker()</code> and an external tool points
              at.
            </p>
          </div>
          <div>
            <Label htmlFor="pool-description">Description</Label>
            <Input
              id="pool-description"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
            />
          </div>
          <div>
            <Label htmlFor="pool-status">Status</Label>
            <Select value={status} onValueChange={(v) => setStatus(v as ToolWorkerPoolStatus)}>
              <SelectTrigger id="pool-status">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {POOL_STATUSES.map((s) => (
                  <SelectItem key={s} value={s}>
                    {POOL_STATUS_LABELS[s]}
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
          <Button disabled={!name.trim() || mutation.isPending} onClick={() => mutation.mutate()}>
            {editing ? 'Save' : 'Create'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

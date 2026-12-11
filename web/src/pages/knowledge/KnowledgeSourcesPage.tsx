import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../../api/client'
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
import { Switch } from '../../components/ui/switch'
import { useRequiredWorkspace } from '../../features/workspace/useRequiredWorkspace'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import {
  ACCEPTED_INGEST_TYPES,
  acknowledgeSource,
  canAcknowledge,
  createSource,
  deleteSource,
  flaggedReason,
  ingestSource,
  ingestSourceFile,
  listPollInterval,
  listSources,
  type KnowledgeSource,
} from '../../features/knowledge/knowledge'
import { PageHeader } from '../../components/layout/PageHeader'

// KnowledgeSourcesPage is the RAG source management surface (P-143): register a
// workspace-scoped source, ingest content (chunk → embed → store), acknowledge a
// PII flag, and delete. A source becomes usable for retrieval only once it is
// `ready`. Sources are pinned per-version by a capability's retrieval binding
// (see the Retrieval tab on a generative capability).
export function KnowledgeSourcesPage() {
  const queryClient = useQueryClient()
  const workspaceId = useRequiredWorkspace()
  const [createOpen, setCreateOpen] = useState(false)
  const [ingestFor, setIngestFor] = useState<KnowledgeSource | null>(null)
  const [deleteFor, setDeleteFor] = useState<KnowledgeSource | null>(null)

  const sourcesQuery = useQuery({
    queryKey: ['knowledge-sources', workspaceId],
    enabled: !!workspaceId,
    queryFn: () => listSources(workspaceId),
    // Poll while any source is mid-ingest so status flips to terminal live.
    refetchInterval: (q) => listPollInterval(q.state.data),
  })

  const invalidate = () =>
    void queryClient.invalidateQueries({ queryKey: ['knowledge-sources', workspaceId] })

  const ackMutation = useMutation({
    mutationFn: (id: string) => acknowledgeSource(id),
    onSuccess: () => {
      toast.success('PII acknowledged — source is ready')
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteSource(id),
    onSuccess: () => {
      toast.success('Source deleted')
      setDeleteFor(null)
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const columns: Column<KnowledgeSource>[] = [
    {
      key: 'name',
      header: 'Name',
      render: (s) => (
        <div>
          <span className="font-medium">{s.name}</span>
          {s.description ? <p className="text-muted-foreground text-xs">{s.description}</p> : null}
        </div>
      ),
    },
    { key: 'status', header: 'Status', render: (s) => <StatusBadge status={s.status} /> },
    {
      key: 'version',
      header: 'Version',
      className: 'text-muted-foreground',
      render: (s) => (s.version > 0 ? `v${s.version}` : '—'),
    },
    {
      key: 'chunks',
      header: 'Chunks',
      className: 'text-muted-foreground',
      render: (s) => (s.version > 0 ? s.chunk_count : '—'),
    },
    {
      key: 'embedding',
      header: 'Embedding model',
      className: 'text-muted-foreground',
      render: (s) => <span className="font-mono text-xs">{s.embedding_model}</span>,
    },
    {
      key: 'pii',
      header: 'Flagged / PII',
      // `flagged` covers two different situations — PII found, and a PDF with no
      // usable text layer — and they need different actions, so the reason is
      // always shown rather than left as a bare status.
      render: (s) => {
        const reason = flaggedReason(s)
        if (reason) return <span className="text-warning-fg">{reason}</span>
        if (s.pii_scan_enabled)
          return <span className="text-muted-foreground text-xs">scanned</span>
        return <span className="text-muted-foreground text-xs">—</span>
      },
    },
    {
      key: 'actions',
      header: '',
      className: 'text-right',
      render: (s) => (
        <div className="flex justify-end gap-2">
          {/* Only a PII flag is a human's to accept: acknowledging a PDF that
              could not be read would mark garbage as fit to serve. */}
          {canAcknowledge(s) ? (
            <Button
              size="sm"
              variant="outline"
              disabled={ackMutation.isPending}
              onClick={() => ackMutation.mutate(s.id)}
            >
              Acknowledge PII
            </Button>
          ) : null}
          <Button
            size="sm"
            variant="outline"
            disabled={s.status === 'ingesting'}
            onClick={() => setIngestFor(s)}
          >
            {s.version > 0 ? 'Re-ingest' : 'Ingest'}
          </Button>
          <Button size="sm" variant="ghost" onClick={() => setDeleteFor(s)}>
            Delete
          </Button>
        </div>
      ),
    },
  ]

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select an organization and workspace in the top bar to see knowledge sources." />
    )
  }

  return (
    <div>
      <PageHeader
        title="Knowledge sources"
        description="Documents chunked, embedded and stored for retrieval-augmented generation. Bind a source to a generative capability from its Retrieval tab. Each ingest writes a new version."
        actions={<Button onClick={() => setCreateOpen(true)}>New source</Button>}
      />

      <div className="mt-6">
        <DataTable
          columns={columns}
          rows={sourcesQuery.data}
          rowKey={(s) => s.id}
          isLoading={sourcesQuery.isLoading}
          isError={sourcesQuery.isError}
          emptyTitle="No knowledge sources yet"
          emptyDescription="Register a source and ingest content to power RAG on a generative capability."
        />
      </div>

      <CreateSourceDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        workspaceId={workspaceId}
        onCreated={invalidate}
      />

      <IngestDialog
        source={ingestFor}
        onOpenChange={() => setIngestFor(null)}
        onDone={invalidate}
      />

      <ConfirmDialog
        open={!!deleteFor}
        onOpenChange={(v) => !v && setDeleteFor(null)}
        title={`Delete "${deleteFor?.name}"?`}
        description="This removes the source and its chunks. Refused if a capability still retrieves from it."
        confirmLabel="Delete"
        onConfirm={() => deleteFor && deleteMutation.mutate(deleteFor.id)}
      />
    </div>
  )
}

// CreateSourceDialog registers a source with its pinned embedding adapter/model
// and chunking parameters. The embedding model is prefilled from the chosen
// adapter but stays editable — an org may register one adapter but embed with a
// different model identifier.
function CreateSourceDialog({
  open,
  onOpenChange,
  workspaceId,
  onCreated,
}: {
  open: boolean
  onOpenChange: (v: boolean) => void
  workspaceId: string
  onCreated: () => void
}) {
  const orgId = useContextStore((s) => s.organizationId)
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [adapterId, setAdapterId] = useState('')
  const [embeddingModel, setEmbeddingModel] = useState('')
  const [chunkSize, setChunkSize] = useState('1000')
  const [chunkOverlap, setChunkOverlap] = useState('100')
  const [piiScan, setPiiScan] = useState(false)

  const adaptersQuery = useQuery({
    enabled: !!orgId && open,
    queryKey: ['model-adapters', orgId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/organizations/{id}/model-adapters', {
        params: { path: { id: orgId! }, query: { page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load model adapters')
      return data.data
    },
  })
  const adapters = adaptersQuery.data ?? []

  const reset = () => {
    setName('')
    setDescription('')
    setAdapterId('')
    setEmbeddingModel('')
    setChunkSize('1000')
    setChunkOverlap('100')
    setPiiScan(false)
  }

  const createMutation = useMutation({
    mutationFn: () =>
      createSource({
        workspace_id: workspaceId,
        name: name.trim(),
        description: description.trim() || undefined,
        adapter_id: adapterId,
        embedding_model: embeddingModel.trim(),
        chunk_size: Number(chunkSize) || 1000,
        chunk_overlap: Number(chunkOverlap) || 0,
        pii_scan_enabled: piiScan,
      }),
    onSuccess: () => {
      toast.success('Knowledge source created — ingest content next')
      reset()
      onOpenChange(false)
      onCreated()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const overlapInvalid = Number(chunkOverlap) >= Number(chunkSize)
  const canSubmit =
    name.trim() &&
    adapterId &&
    embeddingModel.trim() &&
    !overlapInvalid &&
    !createMutation.isPending

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>New knowledge source</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div>
            <Label htmlFor="ks-name">Name</Label>
            <Input id="ks-name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div>
            <Label htmlFor="ks-desc">Description</Label>
            <Input
              id="ks-desc"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
            />
          </div>
          <div>
            <Label htmlFor="ks-adapter">Embedding adapter</Label>
            <Select
              value={adapterId}
              onValueChange={(v) => {
                setAdapterId(v)
                const a = adapters.find((x) => x.id === v)
                if (a && !embeddingModel) setEmbeddingModel(a.model_identifier)
              }}
            >
              <SelectTrigger id="ks-adapter">
                <SelectValue
                  placeholder={adapters.length ? 'Choose an adapter…' : 'No adapters registered'}
                />
              </SelectTrigger>
              <SelectContent>
                {adapters.map((a) => (
                  <SelectItem key={a.id} value={a.id} disabled={!a.enabled}>
                    {a.name} · {a.provider} · {a.model_identifier}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {!adaptersQuery.isLoading && adapters.length === 0 ? (
              <p className="text-muted-foreground mt-1 text-xs">
                No model adapters in this organization yet. Register one in{' '}
                <Link className="underline" to="/ai-studio">
                  AI Studio
                </Link>{' '}
                (a generative capability's Model tab), then come back to pick it here.
              </p>
            ) : null}
          </div>
          <div>
            <Label htmlFor="ks-model">Embedding model identifier</Label>
            <Input
              id="ks-model"
              value={embeddingModel}
              onChange={(e) => setEmbeddingModel(e.target.value)}
              placeholder="text-embedding-3-small"
            />
          </div>
          <div className="grid grid-cols-2 gap-2">
            <div>
              <Label htmlFor="ks-size">Chunk size (chars)</Label>
              <Input
                id="ks-size"
                value={chunkSize}
                onChange={(e) => setChunkSize(e.target.value)}
                inputMode="numeric"
              />
            </div>
            <div>
              <Label htmlFor="ks-overlap">Chunk overlap</Label>
              <Input
                id="ks-overlap"
                value={chunkOverlap}
                onChange={(e) => setChunkOverlap(e.target.value)}
                inputMode="numeric"
              />
            </div>
          </div>
          {overlapInvalid ? (
            <p className="text-destructive text-xs">Overlap must be smaller than chunk size.</p>
          ) : null}
          <div className="flex items-center justify-between rounded-md border border-border p-3">
            <div>
              <Label htmlFor="ks-pii" className="mb-0.5">
                Scan for PII on ingest
              </Label>
              <p className="text-muted-foreground text-xs">
                Flags the source if PII is found; a flagged source cannot be retrieved from until
                acknowledged.
              </p>
            </div>
            <Switch id="ks-pii" checked={piiScan} onCheckedChange={setPiiScan} />
          </div>
        </div>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">Cancel</Button>
          </DialogClose>
          <Button disabled={!canSubmit} onClick={() => createMutation.mutate()}>
            Create
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

// IngestDialog takes pasted content and starts an async ingest (202). The list
// polls the source to its terminal status, so the dialog just fires and closes.
function IngestDialog({
  source,
  onOpenChange,
  onDone,
}: {
  source: KnowledgeSource | null
  onOpenChange: () => void
  onDone: () => void
}) {
  const [mode, setMode] = useState<'file' | 'text'>('file')
  const [content, setContent] = useState('')
  const [file, setFile] = useState<File | null>(null)

  const reset = () => {
    setContent('')
    setFile(null)
  }

  const ingestMutation = useMutation({
    mutationFn: () =>
      mode === 'file' ? ingestSourceFile(source!.id, file!) : ingestSource(source!.id, content),
    onSuccess: () => {
      toast.success('Ingest started — status will update when it finishes')
      reset()
      onOpenChange()
      onDone()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const ready = mode === 'file' ? !!file : !!content.trim()

  return (
    <Dialog open={!!source} onOpenChange={(v) => !v && onOpenChange()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Ingest into “{source?.name}”</DialogTitle>
        </DialogHeader>
        <p className="text-muted-foreground text-sm">
          The content is chunked, embedded with the source's pinned model, and stored as{' '}
          {source && source.version > 0 ? `version ${source.version + 1}` : 'version 1'}.
        </p>

        <div className="mt-2 flex gap-2">
          <Button
            size="sm"
            variant={mode === 'file' ? 'default' : 'outline'}
            onClick={() => setMode('file')}
          >
            Upload a file
          </Button>
          <Button
            size="sm"
            variant={mode === 'text' ? 'default' : 'outline'}
            onClick={() => setMode('text')}
          >
            Paste text
          </Button>
        </div>

        {mode === 'file' ? (
          <div className="mt-4">
            <Label htmlFor="ingest-file">Document</Label>
            <input
              id="ingest-file"
              type="file"
              accept={ACCEPTED_INGEST_TYPES}
              onChange={(e) => setFile(e.target.files?.[0] ?? null)}
              className="border-input bg-background mt-2 w-full rounded-md border px-3 py-2 text-sm"
            />
            <p className="text-muted-foreground mt-2 text-xs">
              Accepts .txt, .md, .csv and .pdf. Other formats are refused rather than stored as
              unreadable text. A scanned PDF with no text layer is flagged with the reason — it is
              not silently embedded.
            </p>
          </div>
        ) : (
          <textarea
            value={content}
            onChange={(e) => setContent(e.target.value)}
            rows={10}
            className="border-input bg-background focus-visible:ring-ring mt-4 w-full rounded-md border px-3 py-2 text-sm focus-visible:ring-2 focus-visible:outline-none"
            placeholder="Paste knowledge content here…"
          />
        )}

        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">Cancel</Button>
          </DialogClose>
          <Button
            disabled={!ready || ingestMutation.isPending}
            onClick={() => ingestMutation.mutate()}
          >
            Start ingest
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

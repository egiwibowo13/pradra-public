import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { ConfirmDialog } from '../../../components/ui/ConfirmDialog'
import { Button } from '../../../components/ui/button'
import { Input } from '../../../components/ui/input'
import { Label } from '../../../components/ui/label'
import { Switch } from '../../../components/ui/switch'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../../components/ui/select'
import { useContextStore } from '../../../stores/context'
import { toast } from '../../../stores/toast'
import {
  bindRetrieval,
  getRetrievalConfig,
  isRetrievable,
  listSources,
  unbindRetrieval,
  type KnowledgeSource,
} from '../../../features/knowledge/knowledge'

// RetrievalTab binds a generative capability to a knowledge source version for
// RAG (P-143). At serving time the query is embedded with the source's model,
// the top-k chunks of the pinned source version are retrieved (scoped to the
// workspace — never across it), injected as reference context, and recorded as
// answer lineage. Only `ready` sources can be bound.
export function RetrievalTab({ capabilityId }: { capabilityId: string }) {
  const queryClient = useQueryClient()
  const workspaceId = useContextStore((s) => s.workspaceId)
  const [sourceId, setSourceId] = useState('')
  const [topK, setTopK] = useState('4')
  const [minScore, setMinScore] = useState('0')
  // Both default OFF: a binding made before hybrid retrieval existed keeps
  // returning exactly the chunks it returned before, and turning either on is
  // an explicit decision.
  const [hybrid, setHybrid] = useState(false)
  const [contextWindow, setContextWindow] = useState('0')

  const configQuery = useQuery({
    queryKey: ['retrieval-config', capabilityId],
    queryFn: () => getRetrievalConfig(capabilityId),
  })

  const sourcesQuery = useQuery({
    queryKey: ['knowledge-sources', workspaceId],
    enabled: !!workspaceId,
    queryFn: () => listSources(workspaceId!),
  })

  const invalidate = () =>
    void queryClient.invalidateQueries({ queryKey: ['retrieval-config', capabilityId] })

  const bindMutation = useMutation({
    mutationFn: (source: KnowledgeSource) =>
      bindRetrieval(capabilityId, {
        source_id: source.id,
        source_version: source.version, // pin the current version
        top_k: Number(topK) || 4,
        min_score: Number(minScore) || 0,
        hybrid,
        context_window: Number(contextWindow) || 0,
      }),
    onSuccess: () => {
      toast.success('Retrieval bound')
      setSourceId('')
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const unbindMutation = useMutation({
    mutationFn: () => unbindRetrieval(capabilityId),
    onSuccess: () => {
      toast.success('Retrieval unbound')
      invalidate()
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const config = configQuery.data
  const sources = sourcesQuery.data ?? []
  const retrievable = sources.filter(isRetrievable)
  const boundSource = sources.find((s) => s.id === config?.source_id)
  const selected = retrievable.find((s) => s.id === sourceId)

  return (
    <div className="space-y-6">
      <section className="border-border rounded-lg border p-4">
        <div className="flex items-center justify-between">
          <h3 className="text-foreground text-sm font-semibold">Active retrieval binding</h3>
          {config ? <UnbindButton onConfirm={() => unbindMutation.mutate()} /> : null}
        </div>
        {config ? (
          <dl className="mt-3 grid grid-cols-2 gap-2 text-sm sm:grid-cols-4">
            <div>
              <dt className="text-muted-foreground">Source</dt>
              <dd className="font-medium">{boundSource?.name ?? config.source_id}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">Pinned version</dt>
              <dd className="font-medium">v{config.source_version}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">Top-k</dt>
              <dd className="font-medium">{config.top_k}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">Min score</dt>
              <dd className="font-medium">{config.min_score}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">Hybrid search</dt>
              <dd className="font-medium">{config.hybrid ? 'On' : 'Off'}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">Context window</dt>
              <dd className="font-medium">
                {config.context_window ? `±${config.context_window} chunks` : 'Matches only'}
              </dd>
            </div>
          </dl>
        ) : (
          <p className="text-muted-foreground mt-2 text-sm">
            No retrieval bound. This capability serves plain generations. Bind a knowledge source
            below to add RAG.
          </p>
        )}
      </section>

      <section className="border-border rounded-lg border p-4">
        <h3 className="text-foreground text-sm font-semibold">Bind a knowledge source</h3>
        {retrievable.length === 0 ? (
          <p className="text-muted-foreground mt-2 text-sm">
            No ready knowledge sources in this workspace.{' '}
            <Link className="underline" to="/knowledge">
              Create and ingest one
            </Link>{' '}
            first (a source must be ingested and any PII flag acknowledged).
          </p>
        ) : (
          <div className="mt-3 space-y-3">
            <div>
              <Label htmlFor="rt-source">Source</Label>
              <Select value={sourceId} onValueChange={setSourceId}>
                <SelectTrigger id="rt-source">
                  <SelectValue placeholder="Choose a source…" />
                </SelectTrigger>
                <SelectContent>
                  {retrievable.map((s) => (
                    <SelectItem key={s.id} value={s.id}>
                      {s.name} · v{s.version} · {s.chunk_count} chunks
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {selected ? (
                <p className="text-muted-foreground mt-1 text-xs">
                  Pins version v{selected.version}. Re-ingesting the source later will not move this
                  binding.
                </p>
              ) : null}
            </div>
            <div className="grid grid-cols-2 gap-2">
              <div>
                <Label htmlFor="rt-topk">Top-k</Label>
                <Input
                  id="rt-topk"
                  value={topK}
                  onChange={(e) => setTopK(e.target.value)}
                  inputMode="numeric"
                />
              </div>
              <div>
                <Label htmlFor="rt-minscore">Min score (0–1)</Label>
                <Input
                  id="rt-minscore"
                  value={minScore}
                  onChange={(e) => setMinScore(e.target.value)}
                  inputMode="decimal"
                />
              </div>
            </div>
            <div className="grid grid-cols-2 gap-2">
              <div className="flex items-center gap-2">
                <Switch id="rt-hybrid" checked={hybrid} onCheckedChange={setHybrid} />
                <Label htmlFor="rt-hybrid" className="mb-0">
                  Hybrid search
                </Label>
              </div>
              <div>
                <Label htmlFor="rt-window">Context window (0–10)</Label>
                <Input
                  id="rt-window"
                  value={contextWindow}
                  onChange={(e) => setContextWindow(e.target.value)}
                  inputMode="numeric"
                />
              </div>
            </div>
            <p className="text-muted-foreground text-xs">
              Hybrid search adds an exact-term pass, so a part number or error code is found even
              when its embedding ranks low. The context window pulls neighbouring chunks around each
              match, so a multi-step procedure comes back whole instead of as its middle step.
            </p>
            <Button
              disabled={!selected || bindMutation.isPending}
              onClick={() => selected && bindMutation.mutate(selected)}
            >
              {config ? 'Update binding' : 'Bind'}
            </Button>
          </div>
        )}
      </section>
    </div>
  )
}

function UnbindButton({ onConfirm }: { onConfirm: () => void }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
        Unbind
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title="Unbind retrieval?"
        description="The capability will stop retrieving context and serve plain generations."
        confirmLabel="Unbind"
        onConfirm={() => {
          onConfirm()
          setOpen(false)
        }}
      />
    </>
  )
}

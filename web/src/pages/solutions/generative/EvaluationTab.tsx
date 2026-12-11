import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { api, errorDetails, errorMessage } from '../../../api/client'
import { Button } from '../../../components/ui/button'
import { Input } from '../../../components/ui/input'
import { Label } from '../../../components/ui/label'
import { StatusBadge } from '../../../components/ui/StatusBadge'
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
  formatScore,
  METRIC_KEYS,
  metricValue,
  type EvalConfig,
  type GenerativeEvalRun,
} from '../../../features/generative/generative'

export function EvaluationTab({ capabilityId }: { capabilityId: string }) {
  return (
    <div className="space-y-6">
      <GoldenSetPanel capabilityId={capabilityId} />
      <EvalConfigPanel capabilityId={capabilityId} />
      <EvalRunsPanel capabilityId={capabilityId} />
    </div>
  )
}

function GoldenSetPanel({ capabilityId }: { capabilityId: string }) {
  const queryClient = useQueryClient()
  const [examplesText, setExamplesText] = useState(
    '[\n  { "inputs": { }, "reference": { } }\n]',
  )
  const [description, setDescription] = useState('')

  const setsQuery = useQuery({
    queryKey: ['golden-sets', capabilityId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/capabilities/{id}/golden-sets', {
        params: { path: { id: capabilityId } },
      })
      if (error || !data) throw new Error('Failed to load golden sets')
      return data.data ?? []
    },
  })

  const createMutation = useMutation({
    mutationFn: async () => {
      let examples: { inputs: Record<string, unknown>; reference: Record<string, unknown> }[]
      try {
        examples = JSON.parse(examplesText)
      } catch {
        throw new Error('Examples must be valid JSON')
      }
      if (!Array.isArray(examples) || examples.length === 0) {
        throw new Error('Provide at least one example')
      }
      const { data, error } = await api.POST('/api/v1/capabilities/{id}/golden-sets', {
        params: { path: { id: capabilityId } },
        body: { description, activate: true, examples },
      })
      if (error || !data) {
        const details = errorDetails(error)
        throw new Error(details[0] || errorMessage(error, 'Failed to create golden set'))
      }
      return data.data
    },
    onSuccess: () => {
      toast.success('Golden set created and activated')
      setDescription('')
      queryClient.invalidateQueries({ queryKey: ['golden-sets', capabilityId] })
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const activateMutation = useMutation({
    mutationFn: async (version: number) => {
      const { error } = await api.POST('/api/v1/capabilities/{id}/golden-sets/{version}/activate', {
        params: { path: { id: capabilityId, version } },
      })
      if (error) throw new Error(errorMessage(error, 'Failed to activate golden set'))
    },
    onSuccess: () => {
      toast.success('Golden set activated')
      queryClient.invalidateQueries({ queryKey: ['golden-sets', capabilityId] })
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const sets = setsQuery.data ?? []

  return (
    <section className="rounded-lg border border-border p-4">
      <h3 className="text-sm font-semibold text-foreground">Golden sets</h3>
      <p className="mt-1 text-xs text-muted-foreground">
        The non-LLM anchor: curated input + reference-output pairs scored to produce the
        golden-set score the acceptance gate reads.
      </p>

      {sets.length === 0 ? (
        <p className="mt-3 text-sm text-muted-foreground">No golden set yet.</p>
      ) : (
        <ul className="mt-3 space-y-1 text-sm">
          {sets.map((s) => (
            <li key={s.id} className="flex items-center justify-between rounded border border-border px-3 py-2">
              <span className="flex items-center gap-2">
                <span className="font-medium">v{s.version}</span>
                {s.active ? <StatusBadge status="active" /> : null}
                <span className="text-muted-foreground">{s.description}</span>
              </span>
              {!s.active ? (
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={activateMutation.isPending}
                  onClick={() => activateMutation.mutate(s.version)}
                >
                  Activate
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      )}

      <div className="mt-4 space-y-2">
        <div>
          <Label htmlFor="gs-desc">Description</Label>
          <Input id="gs-desc" value={description} onChange={(e) => setDescription(e.target.value)} />
        </div>
        <div>
          <Label htmlFor="gs-examples">Examples (JSON array of {'{inputs, reference}'})</Label>
          <textarea
            id="gs-examples"
            className="w-full rounded-md border border-input bg-background p-2 font-mono text-xs"
            rows={5}
            value={examplesText}
            onChange={(e) => setExamplesText(e.target.value)}
          />
        </div>
        <Button size="sm" disabled={createMutation.isPending} onClick={() => createMutation.mutate()}>
          Add golden set version
        </Button>
      </div>
    </section>
  )
}

function EvalConfigPanel({ capabilityId }: { capabilityId: string }) {
  const queryClient = useQueryClient()
  const orgId = useContextStore((s) => s.organizationId)
  const [judge, setJudge] = useState<string>('none')
  const [rubric, setRubric] = useState('')
  const [filterEnabled, setFilterEnabled] = useState(false)
  const [inputPatterns, setInputPatterns] = useState('')
  const [outputPatterns, setOutputPatterns] = useState('')

  const configQuery = useQuery({
    queryKey: ['eval-config', capabilityId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/capabilities/{id}/eval-config', {
        params: { path: { id: capabilityId } },
      })
      if (error || !data) throw new Error('Failed to load eval config')
      return data.data
    },
  })

  const adaptersQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['model-adapters', orgId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/organizations/{id}/model-adapters', {
        params: { path: { id: orgId! }, query: { page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load adapters')
      return data.data
    },
  })

  // Seed the form from the loaded config once.
  useEffect(() => {
    const c = configQuery.data as EvalConfig | undefined
    if (!c) return
    setJudge(c.judge_adapter_id ?? 'none')
    setRubric(c.rubric ?? '')
    setFilterEnabled(!!c.content_filter?.enabled)
    setInputPatterns((c.content_filter?.input_patterns ?? []).join('\n'))
    setOutputPatterns((c.content_filter?.output_patterns ?? []).join('\n'))
  }, [configQuery.data])

  const saveMutation = useMutation({
    mutationFn: async () => {
      const toList = (s: string) =>
        s
          .split('\n')
          .map((x) => x.trim())
          .filter(Boolean)
      const { data, error } = await api.PUT('/api/v1/capabilities/{id}/eval-config', {
        params: { path: { id: capabilityId } },
        body: {
          judge_adapter_id: judge === 'none' ? null : judge,
          rubric,
          content_filter: {
            enabled: filterEnabled,
            input_patterns: toList(inputPatterns),
            output_patterns: toList(outputPatterns),
          },
        },
      })
      if (error || !data) {
        const details = errorDetails(error)
        throw new Error(details[0] || errorMessage(error, 'Failed to save config'))
      }
      return data.data
    },
    onSuccess: () => {
      toast.success('Evaluation config saved')
      queryClient.invalidateQueries({ queryKey: ['eval-config', capabilityId] })
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const adapters = adaptersQuery.data ?? []
  const rubricVersion = (configQuery.data as EvalConfig | undefined)?.rubric_version

  return (
    <section className="rounded-lg border border-border p-4">
      <h3 className="text-sm font-semibold text-foreground">Evaluation config &amp; safety</h3>
      <div className="mt-3 space-y-3">
        <div>
          <Label htmlFor="ec-judge">LLM-as-judge adapter (optional)</Label>
          <Select value={judge} onValueChange={setJudge}>
            <SelectTrigger id="ec-judge">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="none">None (golden set only)</SelectItem>
              {adapters.map((a) => (
                <SelectItem key={a.id} value={a.id}>
                  {a.name} · {a.model_identifier}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <p className="mt-1 text-xs text-muted-foreground">
            The judge is auxiliary — its outage is skipped, never scored 0.
          </p>
        </div>
        <div>
          <Label htmlFor="ec-rubric">
            Rubric{rubricVersion ? ` (v${rubricVersion})` : ''}
          </Label>
          <textarea
            id="ec-rubric"
            className="w-full rounded-md border border-input bg-background p-2 text-xs"
            rows={3}
            value={rubric}
            onChange={(e) => setRubric(e.target.value)}
          />
        </div>
        <div className="flex items-center justify-between rounded border border-border px-3 py-2">
          <div>
            <div className="text-sm font-medium">Content filter</div>
            <div className="text-xs text-muted-foreground">
              Deterministic regex; an input hit blocks before the model call, an output hit
              withholds flagged text.
            </div>
          </div>
          <Switch checked={filterEnabled} onCheckedChange={setFilterEnabled} />
        </div>
        {filterEnabled ? (
          <div className="grid gap-2 sm:grid-cols-2">
            <div>
              <Label htmlFor="ec-inpat">Input patterns (one per line)</Label>
              <textarea
                id="ec-inpat"
                className="w-full rounded-md border border-input bg-background p-2 font-mono text-xs"
                rows={3}
                value={inputPatterns}
                onChange={(e) => setInputPatterns(e.target.value)}
              />
            </div>
            <div>
              <Label htmlFor="ec-outpat">Output patterns (one per line)</Label>
              <textarea
                id="ec-outpat"
                className="w-full rounded-md border border-input bg-background p-2 font-mono text-xs"
                rows={3}
                value={outputPatterns}
                onChange={(e) => setOutputPatterns(e.target.value)}
              />
            </div>
          </div>
        ) : null}
        <Button size="sm" disabled={saveMutation.isPending} onClick={() => saveMutation.mutate()}>
          Save config
        </Button>
      </div>
    </section>
  )
}

function EvalRunsPanel({ capabilityId }: { capabilityId: string }) {
  const queryClient = useQueryClient()

  const runsQuery = useQuery({
    queryKey: ['gen-evaluations', capabilityId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/capabilities/{id}/evaluations', {
        params: { path: { id: capabilityId }, query: { page_size: 20 } },
      })
      if (error || !data) throw new Error('Failed to load evaluation runs')
      return data.data ?? []
    },
  })

  const runMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST('/api/v1/capabilities/{id}/evaluations', {
        params: { path: { id: capabilityId } },
        body: {},
      })
      if (error || !data) {
        const details = errorDetails(error)
        throw new Error(details[0] || errorMessage(error, 'Failed to run evaluation'))
      }
      return data.data
    },
    onSuccess: () => {
      toast.success('Evaluation complete')
      queryClient.invalidateQueries({ queryKey: ['gen-evaluations', capabilityId] })
    },
    onError: (e: Error) => toast.error(e.message),
  })

  const runs = runsQuery.data ?? []

  return (
    <section className="rounded-lg border border-border p-4">
      <div className="flex items-center justify-between">
        <h3 className="text-sm font-semibold text-foreground">Evaluation runs</h3>
        <Button size="sm" disabled={runMutation.isPending} onClick={() => runMutation.mutate()}>
          {runMutation.isPending ? 'Evaluating…' : 'Evaluate active version'}
        </Button>
      </div>

      {runs.length === 0 ? (
        <p className="mt-3 text-sm text-muted-foreground">
          No evaluations yet. Run one to score the active prompt against the golden set.
        </p>
      ) : (
        <ul className="mt-3 space-y-2">
          {runs.map((r) => (
            <EvalRunRow key={r.id} run={r} />
          ))}
        </ul>
      )}
    </section>
  )
}

function EvalRunRow({ run }: { run: GenerativeEvalRun }) {
  const report = run.report as Record<string, unknown> | undefined
  const safety = metricValue(report, 'safety_flag_rate')
  return (
    <li className="rounded border border-border p-3">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2 text-sm">
          <span className="font-medium">prompt v{run.prompt_version}</span>
          <StatusBadge status={run.status} />
          <span className="text-muted-foreground">
            golden set v{run.golden_set_version} · {run.examples_count} examples
          </span>
        </div>
        <span className="text-xs text-muted-foreground">
          {run.finished_at ? new Date(run.finished_at).toLocaleString() : ''}
        </span>
      </div>
      {run.status === 'failed' && run.error ? (
        <p className="mt-2 text-xs text-danger-fg">{run.error}</p>
      ) : null}
      {run.status === 'succeeded' ? (
        <div className="mt-2 flex flex-wrap gap-x-6 gap-y-1 text-xs">
          {METRIC_KEYS.map(({ key, label }) => {
            const v = metricValue(report, key)
            if (v === undefined) return null
            return (
              <span key={key}>
                <span className="text-muted-foreground">{label}: </span>
                <span className="font-medium">{formatScore(v)}</span>
              </span>
            )
          })}
        </div>
      ) : null}
      {run.judge_model || safety !== undefined ? (
        <div className="mt-1 text-xs text-muted-foreground">
          {run.judge_model ? `judge: ${run.judge_model} (rubric v${run.rubric_version}) · ` : ''}
          {safety !== undefined ? `safety flag rate: ${formatScore(safety)}` : ''}
        </div>
      ) : null}
    </li>
  )
}

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Button } from '../../../components/ui/button'
import { Switch } from '../../../components/ui/switch'
import { toast } from '../../../stores/toast'
import { activateAgent, deactivateAgent, getConfig, saveConfig } from '../../../features/agent/agent'
import { DEFAULT_TOOL_BUDGET } from '../../../features/agenttool/agenttool'

function numOrUndefined(s: string): number | undefined {
  if (s.trim() === '') return undefined
  const n = Number(s)
  return Number.isNaN(n) ? undefined : n
}

// ConfigTab is the guardrail authoring surface for an agent capability
// (P-161): step/wall-time/cost budgets, the reversible-write opt-in, the
// approval TTL, and the publish (activate) switch. Activation runs the
// golden-goal acceptance gate — a 409 here means "evaluate first", not a bug.
export function ConfigTab({ capabilityId }: { capabilityId: string }) {
  const queryClient = useQueryClient()
  const [systemPrompt, setSystemPrompt] = useState('')
  const [maxSteps, setMaxSteps] = useState('10')
  const [maxWallTime, setMaxWallTime] = useState('300')
  const [maxCostPerRun, setMaxCostPerRun] = useState('')
  const [maxCostPerDay, setMaxCostPerDay] = useState('')
  const [maxToolCostPerRun, setMaxToolCostPerRun] = useState('')
  const [allowReversibleWrite, setAllowReversibleWrite] = useState(false)
  const [approvalTTL, setApprovalTTL] = useState('86400')
  const [memoryEnabled, setMemoryEnabled] = useState(false)
  const [maxToolsPerTurn, setMaxToolsPerTurn] = useState('0')

  const configQuery = useQuery({
    queryKey: ['agent-config', capabilityId],
    queryFn: () => getConfig(capabilityId),
  })

  useEffect(() => {
    const cfg = configQuery.data
    if (!cfg) return
    setSystemPrompt(cfg.system_prompt ?? '')
    setMaxSteps(String(cfg.max_steps))
    setMaxWallTime(String(cfg.max_wall_time_seconds))
    setMaxCostPerRun(cfg.max_cost_usd_per_run !== undefined ? String(cfg.max_cost_usd_per_run) : '')
    setMaxCostPerDay(cfg.max_cost_usd_per_day !== undefined ? String(cfg.max_cost_usd_per_day) : '')
    setMaxToolCostPerRun(
      cfg.max_tool_cost_per_run !== undefined ? String(cfg.max_tool_cost_per_run) : '',
    )
    setAllowReversibleWrite(!!cfg.allow_reversible_write)
    setApprovalTTL(String(cfg.approval_ttl_seconds))
    setMemoryEnabled(!!cfg.memory_enabled)
    setMaxToolsPerTurn(String(cfg.max_tools_per_turn ?? 0))
  }, [configQuery.data])

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ['agent-config', capabilityId] })

  const saveMutation = useMutation({
    mutationFn: () =>
      saveConfig(capabilityId, {
        system_prompt: systemPrompt,
        max_steps: Number(maxSteps) || 10,
        max_wall_time_seconds: Number(maxWallTime) || 300,
        max_cost_usd_per_run: numOrUndefined(maxCostPerRun),
        max_cost_usd_per_day: numOrUndefined(maxCostPerDay),
        max_tool_cost_per_run: numOrUndefined(maxToolCostPerRun),
        allow_reversible_write: allowReversibleWrite,
        approval_ttl_seconds: Number(approvalTTL) || 86400,
        memory_enabled: memoryEnabled,
        // 0 is a real stored value meaning "platform default", not an omission
        // — so it is sent, not stripped like the blank-is-uncapped fields above.
        max_tools_per_turn: Number(maxToolsPerTurn) || 0,
      }),
    onSuccess: () => {
      toast.success('Guardrails saved')
      invalidate()
    },
    onError: (err) => toast.error('Save failed', err.message),
  })

  const activateMutation = useMutation({
    mutationFn: () => activateAgent(capabilityId),
    onSuccess: () => {
      toast.success('Agent activated')
      invalidate()
    },
    onError: (err) => toast.error('Activation blocked', err.message),
  })

  const deactivateMutation = useMutation({
    mutationFn: () => deactivateAgent(capabilityId),
    onSuccess: () => {
      toast.success('Agent deactivated')
      invalidate()
    },
    onError: (err) => toast.error('Deactivation failed', err.message),
  })

  const cfg = configQuery.data

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between rounded-lg border border-border bg-card p-4">
        <div>
          <p className="text-sm font-medium">
            {cfg?.active ? 'Active — accepting API-triggered runs' : 'Inactive'}
          </p>
          <p className="mt-0.5 text-xs text-muted-foreground">
            Activation runs the golden-goal acceptance gate; deactivation is never gated.
          </p>
        </div>
        {cfg?.active ? (
          <Button
            variant="outline"
            onClick={() => deactivateMutation.mutate()}
            disabled={deactivateMutation.isPending}
          >
            Deactivate
          </Button>
        ) : (
          <Button onClick={() => activateMutation.mutate()} disabled={activateMutation.isPending}>
            {activateMutation.isPending ? 'Activating…' : 'Activate'}
          </Button>
        )}
      </div>

      <div className="grid gap-4 rounded-lg border border-border bg-card p-4 sm:grid-cols-2">
        <div className="sm:col-span-2">
          <label htmlFor="agent-system-prompt" className="block text-sm font-medium text-foreground">
            Domain instructions (system prompt)
          </label>
          <textarea
            id="agent-system-prompt"
            rows={4}
            className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
            value={systemPrompt}
            onChange={(e) => setSystemPrompt(e.target.value)}
            placeholder="e.g. Always double-check totals before finalizing."
          />
        </div>
        <div>
          <label htmlFor="agent-max-steps" className="block text-sm font-medium text-foreground">
            Max steps (model turns)
          </label>
          <input
            id="agent-max-steps"
            type="number"
            min={1}
            max={100}
            className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
            value={maxSteps}
            onChange={(e) => setMaxSteps(e.target.value)}
          />
        </div>
        <div>
          <label htmlFor="agent-wall-time" className="block text-sm font-medium text-foreground">
            Max wall time (seconds)
          </label>
          <input
            id="agent-wall-time"
            type="number"
            min={1}
            max={3600}
            className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
            value={maxWallTime}
            onChange={(e) => setMaxWallTime(e.target.value)}
          />
        </div>
        <div>
          <label htmlFor="agent-cost-run" className="block text-sm font-medium text-foreground">
            Max cost per run (USD)
          </label>
          <input
            id="agent-cost-run"
            className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
            value={maxCostPerRun}
            onChange={(e) => setMaxCostPerRun(e.target.value)}
            placeholder="blank = uncapped"
          />
        </div>
        <div>
          <label htmlFor="agent-cost-day" className="block text-sm font-medium text-foreground">
            Max cost per day (USD)
          </label>
          <input
            id="agent-cost-day"
            className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
            value={maxCostPerDay}
            onChange={(e) => setMaxCostPerDay(e.target.value)}
            placeholder="blank = uncapped"
          />
        </div>
        <div>
          <label htmlFor="agent-tool-cost" className="block text-sm font-medium text-foreground">
            Max tool cost weight per run
          </label>
          <input
            id="agent-tool-cost"
            className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
            value={maxToolCostPerRun}
            onChange={(e) => setMaxToolCostPerRun(e.target.value)}
            placeholder="blank = uncapped"
          />
        </div>
        <div className="sm:col-span-2">
          <label htmlFor="agent-max-tools" className="block text-sm font-medium text-foreground">
            Tools offered per run
          </label>
          <input
            id="agent-max-tools"
            type="number"
            min={0}
            max={50}
            className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
            value={maxToolsPerTurn}
            onChange={(e) => setMaxToolsPerTurn(e.target.value)}
          />
          {/* The costly misreading here is "0 = no tools". It is the opposite:
              0 means the field was never set, so the platform default applies.
              Say so in the field, not only in the docs. */}
          <p className="mt-1 text-xs text-muted-foreground">
            {Number(maxToolsPerTurn) === 0
              ? `0 = platform default (${DEFAULT_TOOL_BUDGET} tools) — not "no tools".`
              : `${Number(maxToolsPerTurn)} scored tools reach the model each run.`}{' '}
            Chosen once per run from the granted tools, so the prompt stays identical between
            turns. Document-search tools are added outside this budget, and an app context may
            reserve up to 2 slots inside it. A tool that is not offered is still callable by name.
          </p>
        </div>
        <div>
          <label htmlFor="agent-approval-ttl" className="block text-sm font-medium text-foreground">
            Approval TTL (seconds)
          </label>
          <input
            id="agent-approval-ttl"
            type="number"
            min={1}
            className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
            value={approvalTTL}
            onChange={(e) => setApprovalTTL(e.target.value)}
          />
        </div>
        <div className="flex items-center justify-between rounded-md border border-border p-3">
          <div>
            <p className="text-sm font-medium">Allow reversible-write tools</p>
            <p className="text-xs text-muted-foreground">
              Consequential tools always require approval regardless of this switch.
            </p>
          </div>
          <Switch checked={allowReversibleWrite} onCheckedChange={setAllowReversibleWrite} />
        </div>
        <div className="flex items-center justify-between rounded-md border border-border p-3">
          <div>
            <p className="text-sm font-medium">Long-term memory</p>
            <p className="text-xs text-muted-foreground">Workspace-scoped, inspectable and wipeable.</p>
          </div>
          <Switch checked={memoryEnabled} onCheckedChange={setMemoryEnabled} />
        </div>
        <div className="sm:col-span-2 flex justify-end">
          <Button onClick={() => saveMutation.mutate()} disabled={saveMutation.isPending}>
            {saveMutation.isPending ? 'Saving…' : 'Save guardrails'}
          </Button>
        </div>
      </div>
    </div>
  )
}

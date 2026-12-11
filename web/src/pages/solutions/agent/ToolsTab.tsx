import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '../../../components/ui/button'
import { ConfirmDialog } from '../../../components/ui/ConfirmDialog'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../../components/ui/select'
import { toast } from '../../../stores/toast'
import { useContextStore } from '../../../stores/context'
import { listAgentTools } from '../../../features/agenttool/agenttool'
import { grantTool, listGrants, revokeTool } from '../../../features/agenttool/agenttool'
import { SIDE_EFFECT_LABELS } from '../../../features/agenttool/agenttool'

// ToolsTab manages the explicit per-capability tool allowlist (P-160) — the
// registry has no "all tools"; a tool must be picked here before an agent run
// can call it.
export function ToolsTab({ capabilityId }: { capabilityId: string }) {
  const orgId = useContextStore((s) => s.organizationId)
  const queryClient = useQueryClient()
  const [pickerValue, setPickerValue] = useState('')
  const [revokeTarget, setRevokeTarget] = useState<{ id: string; name: string } | null>(null)

  const grantsQuery = useQuery({
    queryKey: ['agent-tool-grants', capabilityId],
    queryFn: () => listGrants(capabilityId),
  })
  const catalogQuery = useQuery({
    enabled: !!orgId,
    queryKey: ['agent-tools', orgId],
    queryFn: () => listAgentTools(orgId!),
  })

  const invalidate = () =>
    void queryClient.invalidateQueries({ queryKey: ['agent-tool-grants', capabilityId] })

  const grantMutation = useMutation({
    mutationFn: (toolId: string) => grantTool(capabilityId, toolId),
    onSuccess: () => {
      toast.success('Tool granted')
      setPickerValue('')
      invalidate()
    },
    onError: (err) => toast.error('Grant failed', err.message),
  })

  const revokeMutation = useMutation({
    mutationFn: (toolId: string) => revokeTool(capabilityId, toolId),
    onSuccess: () => {
      toast.success('Tool revoked')
      setRevokeTarget(null)
      invalidate()
    },
    onError: (err) => toast.error('Revoke failed', err.message),
  })

  const grantedIds = new Set((grantsQuery.data ?? []).map((g) => g.tool_id))
  const ungranted = (catalogQuery.data ?? []).filter((t) => !grantedIds.has(t.id))

  return (
    <div className="space-y-4">
      <div className="flex items-center gap-2 rounded-lg border border-border bg-card p-4">
        <Select value={pickerValue} onValueChange={setPickerValue}>
          <SelectTrigger className="w-72" aria-label="Pick a tool to grant">
            <SelectValue placeholder="Pick a tool to grant…" />
          </SelectTrigger>
          <SelectContent>
            {ungranted.length === 0 ? (
              <div className="px-3 py-2 text-sm text-muted-foreground">
                No ungranted tools in this org's registry.
              </div>
            ) : (
              ungranted.map((t) => (
                <SelectItem key={t.id} value={t.id}>
                  {t.name} · {SIDE_EFFECT_LABELS[t.side_effect_class]}
                </SelectItem>
              ))
            )}
          </SelectContent>
        </Select>
        <Button
          disabled={!pickerValue || grantMutation.isPending}
          onClick={() => grantMutation.mutate(pickerValue)}
        >
          Grant
        </Button>
      </div>

      <div className="overflow-hidden rounded-lg border border-border bg-card">
        {grantsQuery.isLoading ? (
          <p className="p-4 text-sm text-muted-foreground">Loading…</p>
        ) : !grantsQuery.data || grantsQuery.data.length === 0 ? (
          <div className="p-10 text-center">
            <p className="text-sm font-medium">No tools granted</p>
            <p className="mt-1 text-sm text-muted-foreground">
              This agent can only plan and finalize until a tool is granted.
            </p>
          </div>
        ) : (
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border bg-muted/50 text-left text-xs uppercase tracking-wide text-muted-foreground">
                <th className="px-4 py-3 font-semibold">Tool</th>
                <th className="px-4 py-3 font-semibold">Side effect</th>
                <th className="px-4 py-3 font-semibold">Backing</th>
                <th className="px-4 py-3 font-semibold"></th>
              </tr>
            </thead>
            <tbody>
              {grantsQuery.data.map((g) => (
                <tr key={g.id} className="border-b border-border/60 last:border-0">
                  <td className="px-4 py-3">
                    <p className="font-medium">{g.tool?.name ?? g.tool_id}</p>
                    {g.tool?.description ? (
                      <p className="text-xs text-muted-foreground">{g.tool.description}</p>
                    ) : null}
                  </td>
                  <td className="px-4 py-3">
                    {g.tool ? SIDE_EFFECT_LABELS[g.tool.side_effect_class] : '—'}
                  </td>
                  <td className="px-4 py-3">{g.tool?.backing ?? '—'}</td>
                  <td className="px-4 py-3 text-right">
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => setRevokeTarget({ id: g.tool_id, name: g.tool?.name ?? g.tool_id })}
                    >
                      Revoke
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      <ConfirmDialog
        open={!!revokeTarget}
        onOpenChange={(open) => !open && setRevokeTarget(null)}
        title={`Revoke “${revokeTarget?.name}”?`}
        description="The agent will no longer be able to call this tool."
        confirmLabel="Revoke"
        danger
        pending={revokeMutation.isPending}
        onConfirm={() => revokeTarget && revokeMutation.mutate(revokeTarget.id)}
      />
    </div>
  )
}

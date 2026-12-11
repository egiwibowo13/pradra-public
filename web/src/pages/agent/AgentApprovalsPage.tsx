import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Button } from '../../components/ui/button'
import { listPendingApprovals, approveStep, rejectStep } from '../../features/agent/agent'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'

// AgentApprovalsPage is the approval queue (P-162): every parked consequential
// tool call across the workspace's agents, oldest first, with the exact
// proposed call visible before an approver commits. A consequential tool
// ALWAYS requires approval — there is no bypass.
export function AgentApprovalsPage() {
  const workspaceId = useContextStore((s) => s.workspaceId)
  const queryClient = useQueryClient()

  const approvalsQuery = useQuery({
    enabled: !!workspaceId,
    queryKey: ['agent-approvals', workspaceId],
    queryFn: () => listPendingApprovals(workspaceId!),
    refetchInterval: 10000,
  })

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ['agent-approvals', workspaceId] })

  const approveMutation = useMutation({
    mutationFn: (stepId: string) => approveStep(stepId),
    onSuccess: () => {
      toast.success('Approved', 'The run is resuming.')
      invalidate()
    },
    onError: (err: Error) => toast.error('Could not approve', err.message),
  })

  const rejectMutation = useMutation({
    mutationFn: (stepId: string) => rejectStep(stepId),
    onSuccess: () => {
      toast.success('Rejected', 'The run was failed.')
      invalidate()
    },
    onError: (err: Error) => toast.error('Could not reject', err.message),
  })

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select a workspace in the top bar to view pending agent approvals." />
    )
  }

  const pending = approveMutation.isPending || rejectMutation.isPending

  return (
    <div className="space-y-6">
      <PageHeader
        title="Agent Approvals"
        description="Consequential tool calls parked for a human decision. The approver's permission is re-checked at approval time."
      />

      {approvalsQuery.isLoading ? (
        <p className="text-sm text-muted-foreground">Loading…</p>
      ) : !approvalsQuery.data || approvalsQuery.data.length === 0 ? (
        <div className="rounded-lg border border-border bg-card p-10 text-center">
          <p className="text-sm font-medium">Nothing waiting</p>
          <p className="mt-1 text-sm text-muted-foreground">No consequential calls are parked right now.</p>
        </div>
      ) : (
        <ol className="space-y-3">
          {approvalsQuery.data.map((p) => (
            <li key={p.step.id} className="rounded-lg border border-border bg-card p-4">
              <div className="flex items-center justify-between">
                <div>
                  <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-sm">
                    {p.step.tool_name}
                  </span>
                  <Link to={`/agent-runs/${p.run_id}`} className="ml-2 text-xs text-primary hover:underline">
                    view run {p.run_id.slice(0, 8)}
                  </Link>
                  {p.step.expires_at ? (
                    <p className="mt-1 text-xs text-muted-foreground">
                      Expires {new Date(p.step.expires_at).toLocaleString()}
                    </p>
                  ) : null}
                </div>
                <div className="flex gap-2">
                  <Button size="sm" disabled={pending} onClick={() => approveMutation.mutate(p.step.id)}>
                    Approve
                  </Button>
                  <button
                    type="button"
                    disabled={pending}
                    onClick={() => rejectMutation.mutate(p.step.id)}
                    className="rounded-md border border-border bg-card px-3 py-1.5 text-sm text-danger-fg hover:bg-muted disabled:opacity-50"
                  >
                    Reject
                  </button>
                </div>
              </div>
              <div className="mt-3 grid gap-3 sm:grid-cols-2">
                <div>
                  <p className="mb-1 text-xs font-semibold uppercase text-muted-foreground">Goal</p>
                  <pre className="overflow-x-auto rounded-md bg-muted/50 p-2 text-xs">
                    {JSON.stringify(p.goal, null, 2)}
                  </pre>
                </div>
                <div>
                  <p className="mb-1 text-xs font-semibold uppercase text-muted-foreground">
                    Proposed call
                  </p>
                  <pre className="overflow-x-auto rounded-md bg-muted/50 p-2 text-xs">
                    {JSON.stringify(p.step.input, null, 2)}
                  </pre>
                </div>
              </div>
            </li>
          ))}
        </ol>
      )}
    </div>
  )
}

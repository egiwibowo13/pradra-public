import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { ArrowRight, Boxes, Brain, Database, Rocket } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { api } from '../api/client'
import { MissingWorkspaceNotice } from '../components/MissingWorkspaceNotice'
import { PageHeader } from '../components/layout/PageHeader'
import { StatusBadge } from '../components/ui/StatusBadge'
import { WelcomeDialog } from '../components/onboarding/WelcomeDialog'
import { GettingStartedCard } from '../components/onboarding/GettingStartedCard'
import { useAuthStore } from '../stores/auth'
import { useContextStore } from '../stores/context'

// Workspace overview. Every number here is a real count from the list
// endpoints' pagination meta (page_size 1 keeps the payload tiny) and every
// row is a real resource — no fabricated metrics, honest empty states.

function useCount(path: 'ai-solutions' | 'datasets' | 'models' | 'deployments', workspaceId: string) {
  return useQuery({
    queryKey: ['dashboard-count', path, workspaceId],
    enabled: !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET(`/api/v1/${path}`, {
        params: { query: { workspace_id: workspaceId, page: 1, page_size: 1 } },
      })
      if (error || !data) throw new Error('Failed to load count')
      return data.page.total_items
    },
  })
}

function StatCard({
  label,
  to,
  icon: Icon,
  count,
  isLoading,
}: {
  label: string
  to: string
  icon: LucideIcon
  count: number | undefined
  isLoading: boolean
}) {
  return (
    <Link
      to={to}
      className="border-border bg-card hover:bg-accent/50 group rounded-lg border p-4 transition-colors"
    >
      <div className="text-muted-foreground flex items-center gap-2 text-sm">
        <Icon aria-hidden className="size-4" strokeWidth={1.75} />
        {label}
        <ArrowRight
          aria-hidden
          className="ml-auto size-3.5 opacity-0 transition-opacity group-hover:opacity-100"
        />
      </div>
      <p className="mt-2 text-2xl font-semibold tracking-tight tabular-nums">
        {isLoading ? '—' : (count ?? '—')}
      </p>
    </Link>
  )
}

export function DashboardPage() {
  const user = useAuthStore((s) => s.user)
  const workspaceId = useContextStore((s) => s.workspaceId)
  const workspaceName = useContextStore((s) => s.workspaceName)

  const solutions = useCount('ai-solutions', workspaceId ?? '')
  const datasets = useCount('datasets', workspaceId ?? '')
  const models = useCount('models', workspaceId ?? '')
  const deployments = useCount('deployments', workspaceId ?? '')

  const recentDeployments = useQuery({
    queryKey: ['dashboard-deployments', workspaceId],
    enabled: !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/deployments', {
        params: { query: { workspace_id: workspaceId ?? '', page: 1, page_size: 5 } },
      })
      if (error || !data) throw new Error('Failed to load deployments')
      return data.data ?? []
    },
  })

  const recentJobs = useQuery({
    queryKey: ['dashboard-jobs', workspaceId],
    enabled: !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/jobs', {
        params: { query: { workspace_id: workspaceId ?? '', page: 1, page_size: 5 } },
      })
      if (error || !data) throw new Error('Failed to load training jobs')
      return data.data ?? []
    },
  })

  if (!workspaceId) {
    return (
      <div className="space-y-6">
        <PageHeader
          title={`Welcome${user?.display_name ? `, ${user.display_name}` : ''}`}
          description="Pradra Studio — build, train, deploy, and monitor AI solutions."
        />
        <MissingWorkspaceNotice />
      </div>
    )
  }

  const isEmptyWorkspace = solutions.data === 0

  return (
    <div className="space-y-6">
      <WelcomeDialog />
      <PageHeader
        title={`Welcome${user?.display_name ? `, ${user.display_name}` : ''}`}
        description={workspaceName ? `Workspace: ${workspaceName}` : undefined}
      />

      <GettingStartedCard />

      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StatCard
          label="Solutions"
          to="/solutions"
          icon={Boxes}
          count={solutions.data}
          isLoading={solutions.isLoading}
        />
        <StatCard
          label="Datasets"
          to="/datasets"
          icon={Database}
          count={datasets.data}
          isLoading={datasets.isLoading}
        />
        <StatCard
          label="Models"
          to="/models"
          icon={Brain}
          count={models.data}
          isLoading={models.isLoading}
        />
        <StatCard
          label="Deployments"
          to="/deployments"
          icon={Rocket}
          count={deployments.data}
          isLoading={deployments.isLoading}
        />
      </div>

      {isEmptyWorkspace ? (
        <div className="border-input bg-card rounded-lg border border-dashed p-10 text-center">
          <p className="text-sm font-medium">This workspace is empty</p>
          <p className="text-muted-foreground mt-1 text-sm">
            Start from{' '}
            <Link to="/solutions" className="text-link hover:underline">
              Solutions
            </Link>{' '}
            to capture a business problem, then attach capabilities, datasets, and training.
          </p>
        </div>
      ) : (
        <div className="grid gap-6 lg:grid-cols-2">
          <section>
            <div className="flex items-center justify-between">
              <h2 className="text-title">Deployments</h2>
              <Link to="/deployments" className="text-link text-sm hover:underline">
                View all
              </Link>
            </div>
            <div className="border-border bg-card mt-3 rounded-lg border">
              {recentDeployments.isLoading ? (
                <p className="text-muted-foreground p-4 text-sm">Loading…</p>
              ) : recentDeployments.isError ? (
                <div role="alert" className="text-destructive p-4 text-sm">
                  Failed to load deployments.
                </div>
              ) : !recentDeployments.data?.length ? (
                <p className="text-muted-foreground p-4 text-sm">
                  No deployments yet. A published model goes live from its capability.
                </p>
              ) : (
                <ul className="divide-border divide-y">
                  {recentDeployments.data.map((d) => (
                    <li key={d.id}>
                      <Link
                        to={`/deployments/${d.id}`}
                        className="hover:bg-accent/50 flex items-center justify-between gap-3 px-4 py-2.5 text-sm transition-colors"
                      >
                        <span className="truncate font-mono text-xs">{d.id.slice(0, 8)}</span>
                        <span className="text-muted-foreground">{d.environment}</span>
                        <StatusBadge status={d.status} />
                      </Link>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </section>

          <section>
            <div className="flex items-center justify-between">
              <h2 className="text-title">Training runs</h2>
              <Link to="/training" className="text-link text-sm hover:underline">
                View all
              </Link>
            </div>
            <div className="border-border bg-card mt-3 rounded-lg border">
              {recentJobs.isLoading ? (
                <p className="text-muted-foreground p-4 text-sm">Loading…</p>
              ) : recentJobs.isError ? (
                <div role="alert" className="text-destructive p-4 text-sm">
                  Failed to load training jobs.
                </div>
              ) : !recentJobs.data?.length ? (
                <p className="text-muted-foreground p-4 text-sm">
                  No training runs yet. Submit one from a capability's Training section.
                </p>
              ) : (
                <ul className="divide-border divide-y">
                  {recentJobs.data.map((j) => (
                    <li
                      key={j.id}
                      className="flex items-center justify-between gap-3 px-4 py-2.5 text-sm"
                    >
                      <span className="truncate font-mono text-xs">{j.id.slice(0, 8)}</span>
                      <span className="text-muted-foreground truncate">{j.algorithm}</span>
                      <StatusBadge status={j.status} />
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </section>
        </div>
      )}
    </div>
  )
}

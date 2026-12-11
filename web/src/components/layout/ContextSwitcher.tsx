import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { Building2, Check, ChevronsUpDown, FolderKanban } from 'lucide-react'
import { api } from '../../api/client'
import { useContextStore } from '../../stores/context'
import { cn } from '../../lib/utils'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu'

// Org + Workspace context switcher in the top bar. All resource pages are
// scoped to the selected workspace (workspace_id query param), so picking a
// context is required before browsing Solutions/Datasets/Models.
export function ContextSwitcher() {
  const { organizationId, organizationName, workspaceId, workspaceName, setContext, clear } =
    useContextStore()

  const orgsQuery = useQuery({
    queryKey: ['organizations', 'context'],
    queryFn: async () => {
      // /me/organizations, not /organizations: a standard user (org_admin
      // scoped to their own org, P-109) doesn't hold the platform-wide
      // read:organization permission the plain list requires, so the switcher
      // uses the self-service listing that scopes to what they can access.
      const { data, error } = await api.GET('/api/v1/me/organizations', {
        params: { query: { page: 1, page_size: 50 } },
      })
      if (error || !data) throw new Error('Failed to load organizations')
      return data
    },
  })

  // Auto-select the topmost org (most recently created — same order shown in
  // the dropdown) once per session, so a standard user with just their own
  // org never has to pick it manually after login. Runs at most once: the
  // ref stops it from re-firing and overriding an explicit "Clear context".
  const autoSelectedRef = useRef(false)
  useEffect(() => {
    if (autoSelectedRef.current) return
    if (organizationId) {
      autoSelectedRef.current = true
      return
    }
    const first = orgsQuery.data?.data?.[0]
    if (!first) return
    autoSelectedRef.current = true
    setContext({
      organizationId: first.id,
      organizationName: first.name,
      workspaceId: '',
      workspaceName: '',
    })
  }, [orgsQuery.data, organizationId, setContext])

  const workspacesQuery = useQuery({
    queryKey: ['workspaces', 'context', organizationId],
    queryFn: async () => {
      if (!organizationId) return { data: [], page: { number: 1, size: 50, total_pages: 0, total_items: 0 } }
      const { data, error } = await api.GET('/api/v1/workspaces', {
        params: { query: { organization_id: organizationId, page: 1, page_size: 50 } },
      })
      if (error || !data) throw new Error('Failed to load workspaces')
      return data
    },
    enabled: !!organizationId,
  })

  // Auto-select the topmost workspace (same order shown in the dropdown)
  // whenever an org is selected but no workspace is yet — right after picking
  // an org, after register()'s default workspace shows up, or after
  // switching org. Unlike the org auto-select, this can re-fire any number of
  // times: workspaceId only ever goes empty together with organizationId
  // (picking an org, or "Clear context"), so there's no explicit
  // "no workspace" state to fight with.
  useEffect(() => {
    if (!organizationId || workspaceId) return
    const first = workspacesQuery.data?.data?.[0]
    if (!first) return
    setContext({
      organizationId,
      organizationName: organizationName ?? '',
      workspaceId: first.id,
      workspaceName: first.name,
    })
  }, [workspacesQuery.data, organizationId, workspaceId, organizationName, setContext])

  // Quiet ghost triggers with a `/` between them — chrome, not content.
  const triggerClass =
    'flex h-7 max-w-52 items-center gap-1.5 rounded-md px-2 text-[13px] text-foreground transition-colors hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring/50 outline-none disabled:opacity-50 disabled:pointer-events-none'

  return (
    <div className="text-muted-foreground flex items-center gap-0.5 text-sm">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button type="button" className={triggerClass}>
            <Building2 className="text-muted-foreground size-3.5 shrink-0" />
            <span className="truncate">{organizationName ?? 'Organization'}</span>
            <ChevronsUpDown className="ml-auto size-3.5 shrink-0 opacity-50" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="min-w-56">
          <DropdownMenuLabel className="text-muted-foreground text-xs font-normal">
            Organization
          </DropdownMenuLabel>
          {orgsQuery.isLoading ? (
            <p className="text-muted-foreground px-2 py-1.5 text-xs">Loading…</p>
          ) : !orgsQuery.data?.data?.length ? (
            <p className="text-muted-foreground px-2 py-1.5 text-xs">No organizations</p>
          ) : (
            orgsQuery.data.data.map((o) => (
              <DropdownMenuItem
                key={o.id}
                onSelect={() =>
                  setContext({
                    organizationId: o.id,
                    organizationName: o.name,
                    workspaceId: '',
                    workspaceName: '',
                  })
                }
              >
                <span className="truncate">{o.name}</span>
                <Check
                  className={cn(
                    'ml-auto h-4 w-4',
                    o.id === organizationId ? 'opacity-100' : 'opacity-0',
                  )}
                />
              </DropdownMenuItem>
            ))
          )}
        </DropdownMenuContent>
      </DropdownMenu>

      <span aria-hidden className="text-border select-none">
        /
      </span>

      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button type="button" disabled={!organizationId} className={triggerClass}>
            <FolderKanban className="text-muted-foreground size-3.5 shrink-0" />
            <span className="truncate">{workspaceName || 'Workspace'}</span>
            <ChevronsUpDown className="ml-auto size-3.5 shrink-0 opacity-50" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="min-w-56">
          <DropdownMenuLabel className="text-muted-foreground text-xs font-normal">
            Workspace
          </DropdownMenuLabel>
          {workspacesQuery.isLoading ? (
            <p className="text-muted-foreground px-2 py-1.5 text-xs">Loading…</p>
          ) : !workspacesQuery.data?.data?.length ? (
            <p className="text-muted-foreground px-2 py-1.5 text-xs">No workspaces</p>
          ) : (
            workspacesQuery.data?.data.map((w) => (
              <DropdownMenuItem
                key={w.id}
                onSelect={() =>
                  setContext({
                    organizationId: organizationId ?? '',
                    organizationName: organizationName ?? '',
                    workspaceId: w.id,
                    workspaceName: w.name,
                  })
                }
              >
                <span className="truncate">{w.name}</span>
                <Check
                  className={cn(
                    'ml-auto h-4 w-4',
                    w.id === workspaceId ? 'opacity-100' : 'opacity-0',
                  )}
                />
              </DropdownMenuItem>
            ))
          )}
          <DropdownMenuSeparator />
          <DropdownMenuItem onSelect={() => clear()} className="text-muted-foreground text-xs">
            Clear context
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}

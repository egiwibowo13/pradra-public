import { useQuery } from '@tanstack/react-query'
import { api } from '../../api/client'
import { useContextStore } from '../../stores/context'

// Self-service pre-flight permission check (P-109 follow-up): lets a page
// hide or disable an action the backend will reject anyway (e.g. the
// platform_admin-only "Create organization" button), instead of showing it
// to everyone and surfacing a 403 only after submit. The real authorization
// gate stays on the backend endpoint; this is UX only.
// Scope a permission check is evaluated at. 'platform' passes no scope_id, so
// only a platform-scoped role grant satisfies it (the backend's nil
// ScopeResolver); 'org' passes the active organization, which is what an
// org-scoped grant like manage:secrets needs.
export type PermissionScope = 'platform' | 'org'

export interface PermissionRequirement {
  action: string
  resource: string
  scope?: PermissionScope
}

// usePermission for a requirement whose scope is resolved from the active
// context. An 'org'-scoped requirement with no organization selected yet
// reports not-allowed rather than falling back to a scope-less check, which
// would silently deny an org_admin and hide what they may in fact access.
export function useScopedPermission(req: PermissionRequirement) {
  const organizationId = useContextStore((s) => s.organizationId)
  const needsOrg = req.scope === 'org'
  const query = usePermission(
    req.action,
    req.resource,
    needsOrg ? (organizationId ?? '') : undefined,
    {
      enabled: !needsOrg || !!organizationId,
    },
  )
  if (needsOrg && !organizationId) {
    return { ...query, data: false as boolean | undefined, isPending: false }
  }
  return query
}

export function usePermission(
  action: string,
  resource: string,
  scopeId?: string,
  options?: { enabled?: boolean },
) {
  return useQuery({
    enabled: options?.enabled ?? true,
    queryKey: ['permission', action, resource, scopeId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/me/permissions', {
        params: { query: { action, resource, scope_id: scopeId } },
      })
      if (error || !data) throw new Error('Failed to check permission')
      return data.allowed ?? false
    },
  })
}

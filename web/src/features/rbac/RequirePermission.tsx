import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useScopedPermission, type PermissionScope } from './usePermission'

interface Props {
  action: string
  resource: string
  // 'platform' (default) checks with no scope_id, matching a backend route
  // whose ScopeResolver is nil; 'org' checks against the active organization.
  scope?: PermissionScope
  children: ReactNode
}

// Route-level permission guard (UX only — the backend endpoint's own
// RequirePermission middleware stays the source of truth). Without this, a
// platform-admin-only page such as /plans still renders its full CRUD shell to
// any authenticated user who deep-links to it; the mutations 403, but the page
// itself (and the nav entry pointing at it) has no business being visible.
//
// Renders nothing while the check is in flight so a denied user never sees the
// guarded page flash before it is pulled away.
export function RequirePermission({ action, resource, scope, children }: Props) {
  const { data: allowed, isPending, isError } = useScopedPermission({ action, resource, scope })

  if (isPending) return null
  if (isError || !allowed) {
    return (
      <div className="flex flex-col items-center justify-center py-24 text-center">
        <p className="text-5xl font-bold text-muted-foreground">403</p>
        <h1 className="mt-4 text-heading-3">You do not have access to this page</h1>
        <p className="text-muted-foreground mt-2 text-sm">
          This page requires the {action}:{resource} permission.
        </p>
        <Link to="/dashboard" className="mt-4 text-sm text-link hover:underline">
          Back to dashboard
        </Link>
      </div>
    )
  }
  return <>{children}</>
}

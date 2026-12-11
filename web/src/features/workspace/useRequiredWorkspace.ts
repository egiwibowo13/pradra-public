import { useNavigate } from 'react-router-dom'
import { useContextStore } from '../../stores/context'

// Returns the active workspace id, or redirects to the context picker when
// none is selected. Resource pages are workspace-scoped, so every list query
// needs a workspace_id. Call this at the top of a page that requires context.
export function useRequiredWorkspace(): string {
  const workspaceId = useContextStore((s) => s.workspaceId)
  const navigate = useNavigate()
  if (!workspaceId) {
    // Defer the navigation so React doesn't warn about updating during render.
    queueMicrotask(() => navigate('/solutions', { replace: true }))
    return ''
  }
  return workspaceId
}

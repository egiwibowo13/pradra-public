import { create } from 'zustand'
import { createJSONStorage, persist } from 'zustand/middleware'

export interface ContextSelection {
  organizationId: string
  organizationName: string
  workspaceId: string
  workspaceName: string
}

interface ContextState {
  // The active organization + workspace that scope every resource list.
  // Persisted to sessionStorage so a reload keeps the user in the same context.
  organizationId: string | null
  organizationName: string | null
  workspaceId: string | null
  workspaceName: string | null
  setContext: (sel: ContextSelection) => void
  clear: () => void
}

export const useContextStore = create<ContextState>()(
  persist(
    (set) => ({
      organizationId: null,
      organizationName: null,
      workspaceId: null,
      workspaceName: null,
      setContext: (sel) =>
        set({
          organizationId: sel.organizationId,
          organizationName: sel.organizationName,
          workspaceId: sel.workspaceId,
          workspaceName: sel.workspaceName,
        }),
      clear: () =>
        set({
          organizationId: null,
          organizationName: null,
          workspaceId: null,
          workspaceName: null,
        }),
    }),
    {
      name: 'aiforge.context',
      storage: createJSONStorage(() => sessionStorage),
    },
  ),
)

export function activeWorkspaceId(): string | null {
  return useContextStore.getState().workspaceId
}

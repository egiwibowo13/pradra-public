import { renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { useContextStore } from './context'

afterEach(() => {
  useContextStore.getState().clear()
  sessionStorage.clear()
})

describe('context store', () => {
  it('starts empty', () => {
    const { result } = renderHook(() => useContextStore())
    expect(result.current.workspaceId).toBeNull()
    expect(result.current.organizationId).toBeNull()
  })

  it('setContext stores org + workspace', () => {
    const { result } = renderHook(() => useContextStore())
    result.current.setContext({
      organizationId: 'org-1',
      organizationName: 'Acme',
      workspaceId: 'ws-1',
      workspaceName: 'Data Team',
    })
    expect(useContextStore.getState().workspaceId).toBe('ws-1')
    expect(useContextStore.getState().workspaceName).toBe('Data Team')
  })

  it('clear resets the selection', () => {
    useContextStore.getState().setContext({
      organizationId: 'org-1',
      organizationName: 'Acme',
      workspaceId: 'ws-1',
      workspaceName: 'Data Team',
    })
    useContextStore.getState().clear()
    expect(useContextStore.getState().workspaceId).toBeNull()
  })
})

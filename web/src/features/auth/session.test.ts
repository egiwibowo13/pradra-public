import { afterEach, describe, expect, it, vi } from 'vitest'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, testUser } from '../../test/helpers'
import { login, logout } from './session'

afterEach(() => {
  resetAuth()
  useContextStore.getState().clear()
  vi.unstubAllGlobals()
})

// Regression: an admin picks an org in the ContextSwitcher, logs out, and a
// standard user logs in on the same browser — the previous account's org
// selection must not carry over into the new session.
describe('session context isolation', () => {
  it('login() clears a previously selected org/workspace', async () => {
    useContextStore.getState().setContext({
      organizationId: 'admin-org',
      organizationName: 'Admin Org',
      workspaceId: 'admin-ws',
      workspaceName: 'Admin WS',
    })

    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        jsonResponse({
          access_token: 'access-2',
          refresh_token: 'refresh-2',
          token_type: 'Bearer',
          expires_in: 900,
          user: testUser,
        }),
      ),
    )

    const result = await login('standard@example.com', 'password123')

    expect(result.ok).toBe(true)
    expect(useContextStore.getState().organizationId).toBeNull()
    expect(useContextStore.getState().workspaceId).toBeNull()
  })

  it('logout() clears the selected org/workspace', async () => {
    useContextStore.getState().setContext({
      organizationId: 'org-1',
      organizationName: 'Org One',
      workspaceId: 'ws-1',
      workspaceName: 'WS One',
    })
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({})))

    await logout()

    expect(useContextStore.getState().organizationId).toBeNull()
  })
})

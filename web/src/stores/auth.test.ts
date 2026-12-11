import { afterEach, describe, expect, it } from 'vitest'
import { testUser } from '../test/helpers'
import { useAuthStore, type TokenPair } from './auth'

const pair: TokenPair = {
  access_token: 'access-1',
  refresh_token: 'refresh-1',
  token_type: 'Bearer',
  expires_in: 900,
  user: testUser,
}

afterEach(() => {
  useAuthStore.getState().clear()
  sessionStorage.clear()
})

describe('auth store', () => {
  it('setSession stores tokens and user', () => {
    useAuthStore.getState().setSession(pair)
    const state = useAuthStore.getState()
    expect(state.accessToken).toBe('access-1')
    expect(state.refreshToken).toBe('refresh-1')
    expect(state.user?.email).toBe(testUser.email)
  })

  it('persists to sessionStorage, not localStorage', () => {
    useAuthStore.getState().setSession(pair)
    expect(sessionStorage.getItem('aiforge.auth')).toContain('access-1')
    expect(localStorage.getItem('aiforge.auth')).toBeNull()
  })

  it('clear wipes the session', () => {
    useAuthStore.getState().setSession(pair)
    useAuthStore.getState().clear()
    const state = useAuthStore.getState()
    expect(state.accessToken).toBeNull()
    expect(state.refreshToken).toBeNull()
    expect(state.user).toBeNull()
  })
})

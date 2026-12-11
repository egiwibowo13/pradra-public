import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, resetAuth, seedAuth, testUser } from '../test/helpers'
import { useAuthStore } from '../stores/auth'
import { api } from './client'

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('api client auth interceptor', () => {
  it('attaches the bearer token from the store', async () => {
    seedAuth({ accessToken: 'tok-abc' })
    const fetchMock = vi.fn(async (_input: Request | string) => jsonResponse({ data: testUser }))
    vi.stubGlobal('fetch', fetchMock)

    await api.GET('/api/v1/me')

    const request = fetchMock.mock.calls[0][0] as Request
    expect(request.headers.get('Authorization')).toBe('Bearer tok-abc')
  })

  it('refreshes once on 401 and retries with the new token', async () => {
    seedAuth({ accessToken: 'stale', refreshToken: 'refresh-1' })
    const fetchMock = vi.fn(async (input: Request | string, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.url
      const path = new URL(url, 'http://localhost').pathname
      if (path === '/api/v1/auth/refresh') {
        expect(JSON.parse(init?.body as string)).toEqual({ refresh_token: 'refresh-1' })
        return jsonResponse({
          access_token: 'fresh',
          refresh_token: 'refresh-2',
          token_type: 'Bearer',
          expires_in: 900,
          user: testUser,
        })
      }
      const auth = (input as Request).headers.get('Authorization')
      if (auth === 'Bearer fresh') return jsonResponse({ data: testUser })
      return jsonResponse({ error: { code: 'UNAUTHORIZED', message: 'expired' } }, 401)
    })
    vi.stubGlobal('fetch', fetchMock)

    const { data, response } = await api.GET('/api/v1/me')

    expect(response.status).toBe(200)
    expect(data?.data.email).toBe(testUser.email)
    expect(useAuthStore.getState().accessToken).toBe('fresh')
    expect(useAuthStore.getState().refreshToken).toBe('refresh-2')
    expect(fetchMock).toHaveBeenCalledTimes(3) // original, refresh, retry
  })

  it('clears the session when refresh fails', async () => {
    seedAuth({ accessToken: 'stale', refreshToken: 'dead' })
    const fetchMock = vi.fn(async (input: Request | string) => {
      const url = typeof input === 'string' ? input : input.url
      const path = new URL(url, 'http://localhost').pathname
      if (path === '/api/v1/auth/refresh') {
        return jsonResponse({ error: { code: 'UNAUTHORIZED', message: 'revoked' } }, 401)
      }
      return jsonResponse({ error: { code: 'UNAUTHORIZED', message: 'expired' } }, 401)
    })
    vi.stubGlobal('fetch', fetchMock)

    const { response } = await api.GET('/api/v1/me')

    expect(response.status).toBe(401)
    expect(useAuthStore.getState().accessToken).toBeNull()
    expect(useAuthStore.getState().refreshToken).toBeNull()
  })

  it('does not try to refresh on login failures', async () => {
    const fetchMock = vi.fn(async () =>
      jsonResponse({ error: { code: 'UNAUTHORIZED', message: 'bad credentials' } }, 401),
    )
    vi.stubGlobal('fetch', fetchMock)

    const { response } = await api.POST('/api/v1/auth/login', {
      body: { email: 'a@b.c', password: 'nope' },
    })

    expect(response.status).toBe(401)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})

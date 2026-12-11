import createClient from 'openapi-fetch'
import type { paths } from './schema'
import { useAuthStore, type TokenPair } from '../stores/auth'
import { useContextStore } from '../stores/context'

const AUTH_PATHS = ['/api/v1/auth/login', '/api/v1/auth/register', '/api/v1/auth/refresh']

function isAuthPath(url: string): boolean {
  return AUTH_PATHS.some((p) => new URL(url, window.location.origin).pathname === p)
}

function withAuthHeader(request: Request): Request {
  const token = useAuthStore.getState().accessToken
  if (!token) return request
  const headers = new Headers(request.headers)
  headers.set('Authorization', `Bearer ${token}`)
  return new Request(request, { headers, duplex: 'half' } as RequestInit)
}

let refreshPromise: Promise<boolean> | null = null

// Single-flight refresh: concurrent 401s share one rotation so a used
// refresh token is never presented twice (reuse revokes the whole family).
export function refreshSession(): Promise<boolean> {
  refreshPromise ??= doRefresh().finally(() => {
    refreshPromise = null
  })
  return refreshPromise
}

async function doRefresh(): Promise<boolean> {
  const { refreshToken } = useAuthStore.getState()
  if (!refreshToken) return false
  try {
    const res = await fetch('/api/v1/auth/refresh', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ refresh_token: refreshToken }),
    })
    if (!res.ok) return false
    const pair = (await res.json()) as TokenPair
    useAuthStore.getState().setSession(pair)
    return true
  } catch {
    return false
  }
}

// Exported so the SSE client (P-209) can reuse exactly this auth and
// single-flight refresh path rather than growing a second one — a stream that
// refreshed differently from every other request is a session bug waiting to
// happen.
export async function authFetch(input: Request): Promise<Response> {
  const retry = input.clone()
  const response = await fetch(withAuthHeader(input))
  if (response.status !== 401 || isAuthPath(input.url)) return response
  const refreshed = await refreshSession()
  if (!refreshed) {
    // Also drop the selected org/workspace: an expired session must not leak
    // into whichever account logs in next (same reasoning as logout()).
    useAuthStore.getState().clear()
    useContextStore.getState().clear()
    return response
  }
  return fetch(withAuthHeader(retry))
}

// Absolute baseUrl: the Request constructor rejects relative URLs outside
// a document context (e.g. undici in tests). Same-origin keeps the dev
// proxy and nginx proxy working unchanged.
export const api = createClient<paths>({ baseUrl: window.location.origin, fetch: authFetch })

export interface APIErrorDetail {
  field?: string
  issue?: string
}

export interface APIErrorBody {
  error?: { code?: string; message?: string; request_id?: string; details?: APIErrorDetail[] }
}

export function errorMessage(body: unknown, fallback = 'Request failed'): string {
  const err = (body as APIErrorBody | undefined)?.error
  return err?.message ?? fallback
}

// errorCode returns the stable machine-readable error code (docs/22), e.g.
// EMAIL_UNVERIFIED, so callers can branch on the reason rather than parsing the
// human message.
export function errorCode(body: unknown): string | undefined {
  return (body as APIErrorBody | undefined)?.error?.code
}

// FieldError carries a 422's `details[]` through a rejected mutation, so a form
// can put each issue on the control it belongs to. `message` stays the envelope
// message, which means any caller that only reads `.message` behaves exactly as
// it did before.
export class FieldError extends Error {
  readonly details: APIErrorDetail[]
  constructor(message: string, details: APIErrorDetail[]) {
    super(message)
    this.name = 'FieldError'
    this.details = details
  }
}

export function fieldError(body: unknown, fallback = 'Request failed'): FieldError {
  const err = (body as APIErrorBody | undefined)?.error
  return new FieldError(err?.message ?? fallback, err?.details ?? [])
}

// errorDetails renders the field-level issues of a 422 (docs/22 `details[]`) as
// one line each, so a form can show which field it rejected and why rather
// than only the generic envelope message.
export function errorDetails(body: unknown): string[] {
  const details = (body as APIErrorBody | undefined)?.error?.details ?? []
  return details.map((d) => (d.field ? `${d.field}: ${d.issue ?? ''}` : (d.issue ?? ''))).filter(Boolean)
}

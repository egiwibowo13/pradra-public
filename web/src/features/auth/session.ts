import { api, errorCode, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { useAuthStore, type User } from '../../stores/auth'
import { useContextStore } from '../../stores/context'

export interface LoginResult {
  ok: boolean
  message?: string
  // True when the credentials were correct but the email is not yet verified
  // (403 EMAIL_UNVERIFIED, P-019). The UI offers to resend the link.
  needsVerification?: boolean
}

export async function login(email: string, password: string): Promise<LoginResult> {
  const { data, error, response } = await api.POST('/api/v1/auth/login', {
    body: { email, password },
  })
  if (error || !data) {
    if (response?.status === 403 && errorCode(error) === 'EMAIL_UNVERIFIED') {
      return {
        ok: false,
        needsVerification: true,
        message: 'Your email is not verified yet. Check your inbox for the verification link.',
      }
    }
    return {
      ok: false,
      message:
        response?.status === 401
          ? 'Invalid email or password'
          : errorMessage(error, 'Login failed'),
    }
  }
  // Drop whatever org/workspace a previous account left selected — it must
  // never leak into a different account's session (each login is a fresh
  // session; the user re-picks context, or register()'s caller sets it
  // explicitly right after this call).
  useContextStore.getState().clear()
  useAuthStore.getState().setSession(data)
  return { ok: true }
}

export type Organization = components['schemas']['Organization']
export type Workspace = components['schemas']['Workspace']

export interface RegisterResult {
  ok: boolean
  email?: string
  message?: string
}

// Registers a new account (self-serve org + default workspace, P-109). The
// account starts UNVERIFIED and cannot log in until the emailed verification
// link is clicked (P-019), so registration deliberately does NOT establish a
// session — the caller shows a "check your email" state instead.
export async function register(input: {
  email: string
  password: string
  displayName?: string
  organizationName: string
  organizationSlug?: string
}): Promise<RegisterResult> {
  const { data, error } = await api.POST('/api/v1/auth/register', {
    body: {
      email: input.email,
      password: input.password,
      display_name: input.displayName,
      organization_name: input.organizationName,
      organization_slug: input.organizationSlug || undefined,
    },
  })
  if (error || !data) {
    return { ok: false, message: errorMessage(error, 'Registration failed') }
  }
  return { ok: true, email: input.email }
}

export interface VerifyEmailResult {
  ok: boolean
  message?: string
}

// Consumes the token from the emailed verification link (P-019). A missing,
// used, or expired token all return 401 → the UI offers a resend.
export async function verifyEmail(token: string): Promise<VerifyEmailResult> {
  const { error, response } = await api.POST('/api/v1/auth/verify-email', {
    body: { token },
  })
  if (error) {
    return {
      ok: false,
      message:
        response?.status === 401
          ? 'This verification link is invalid or has expired.'
          : errorMessage(error, 'Verification failed'),
    }
  }
  return { ok: true }
}

// Requests a fresh verification link. Always resolves ok:true on a 202 — the
// backend returns the same generic response whether or not an unverified
// account exists (no user enumeration, docs/25), so the UI must not distinguish.
export async function resendVerification(email: string): Promise<{ ok: boolean; message?: string }> {
  const { data, error } = await api.POST('/api/v1/auth/resend-verification', {
    body: { email },
  })
  if (error || !data) {
    return { ok: false, message: errorMessage(error, 'Request failed') }
  }
  return { ok: true }
}

// Revokes the refresh token server-side, then clears local state regardless
// of the API outcome so the client is never stuck half-logged-in.
export async function logout(): Promise<void> {
  const { refreshToken } = useAuthStore.getState()
  if (refreshToken) {
    try {
      await api.POST('/api/v1/auth/logout', { body: { refresh_token: refreshToken } })
    } catch {
      // network failure — still clear local session
    }
  }
  useAuthStore.getState().clear()
  // The selected org/workspace belongs to this session; it must not survive
  // into whichever account logs in next.
  useContextStore.getState().clear()
}

export async function fetchMe(): Promise<User | null> {
  const { data } = await api.GET('/api/v1/me')
  if (!data) return null
  useAuthStore.getState().setUser(data.data)
  return data.data
}

export interface ForgotPasswordResult {
  ok: boolean
  message?: string
}

// Always resolves ok:true on a 202 — the backend returns the same generic
// response for a known and an unknown email (no user enumeration, docs/25),
// so the UI must not try to distinguish the two either.
export async function forgotPassword(email: string): Promise<ForgotPasswordResult> {
  const { data, error } = await api.POST('/api/v1/auth/forgot-password', { body: { email } })
  if (error || !data) {
    return { ok: false, message: errorMessage(error, 'Request failed') }
  }
  return { ok: true }
}

export interface ResetPasswordResult {
  ok: boolean
  message?: string
}

// --- Social login (P-016) ---------------------------------------------------

// Whether "Sign in with Google" is enabled on this deployment. The FE can't
// read backend env, so it asks the public discovery endpoint.
export async function fetchAuthProviders(): Promise<{ google: boolean }> {
  const { data } = await api.GET('/api/v1/auth/providers')
  return { google: data?.data.google.enabled ?? false }
}

// Begins the Google flow: asks the backend for the authorize URL (which carries
// server-side state + PKCE challenge) and hands the browser off to Google.
export async function startGoogleLogin(): Promise<{ ok: boolean; message?: string }> {
  const { data, error } = await api.POST('/api/v1/auth/google/start', {})
  if (error || !data) {
    return { ok: false, message: errorMessage(error, 'Could not start Google sign-in') }
  }
  window.location.assign(data.authorize_url)
  return { ok: true }
}

// Completes the Google flow from the SPA callback route: exchanges the code for
// a token pair identical to password login. Mirrors login() exactly — including
// clearing any stale org/workspace context so it can never leak into this
// session.
export async function completeGoogleLogin(
  code: string,
  state: string,
): Promise<{ ok: boolean; message?: string }> {
  const { data, error, response } = await api.POST('/api/v1/auth/google/callback', {
    body: { code, state },
  })
  if (error || !data) {
    return {
      ok: false,
      message:
        response?.status === 401
          ? 'Google sign-in failed. Please try again.'
          : errorMessage(error, 'Google sign-in failed'),
    }
  }
  useContextStore.getState().clear()
  useAuthStore.getState().setSession(data)
  return { ok: true }
}

export type LinkedIdentity = components['schemas']['LinkedIdentity']

export async function listIdentities(): Promise<LinkedIdentity[]> {
  const { data } = await api.GET('/api/v1/auth/identities')
  return data?.data ?? []
}

export interface UnlinkResult {
  ok: boolean
  message?: string
}

export async function unlinkIdentity(provider: 'google'): Promise<UnlinkResult> {
  const { error, response } = await api.DELETE('/api/v1/auth/identities/{provider}', {
    params: { path: { provider } },
  })
  if (error) {
    return {
      ok: false,
      message:
        response?.status === 409
          ? 'This is your only way to sign in — add a password before unlinking.'
          : errorMessage(error, 'Could not unlink account'),
    }
  }
  return { ok: true }
}

export async function resetPassword(token: string, newPassword: string): Promise<ResetPasswordResult> {
  const { error, response } = await api.POST('/api/v1/auth/reset-password', {
    body: { token, new_password: newPassword },
  })
  if (error) {
    return {
      ok: false,
      message:
        response?.status === 401
          ? 'This reset link is invalid or has expired.'
          : errorMessage(error, 'Reset failed'),
    }
  }
  return { ok: true }
}

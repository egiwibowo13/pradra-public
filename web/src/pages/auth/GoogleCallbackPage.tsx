import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { completeGoogleLogin } from '../../features/auth/session'
import { Logo } from '../../components/Logo'
import { ThemeToggle } from '../../components/ThemeToggle'
import { NoIndex } from '../../components/Seo'

// The SPA route Google redirects to after consent. It reads ?code&state from
// the URL, exchanges them with the backend, and lands the user in the app —
// tokens never appear in the URL and are stored via the same session path as
// password login.
export function GoogleCallbackPage() {
  const [params] = useSearchParams()
  const navigate = useNavigate()
  const [error, setError] = useState<string | null>(null)
  const ran = useRef(false)

  const code = params.get('code')
  const state = params.get('state')
  const oauthError = params.get('error')

  useEffect(() => {
    if (ran.current) return
    ran.current = true

    if (oauthError) {
      setError('Google sign-in was cancelled or denied.')
      return
    }
    if (!code || !state) {
      setError('This sign-in link is missing information. Please try again.')
      return
    }
    void completeGoogleLogin(code, state).then((res) => {
      if (res.ok) {
        navigate('/dashboard', { replace: true })
      } else {
        setError(res.message ?? 'Google sign-in failed.')
      }
    })
  }, [code, state, oauthError, navigate])

  return (
    <div className="relative flex min-h-screen items-center justify-center bg-background p-4">
      <NoIndex path="/auth/google/callback" />
      <ThemeToggle className="absolute top-4 right-4" />
      <div className="w-full max-w-sm rounded-lg border border-border bg-card p-8 text-center">
        <div className="flex flex-col items-center gap-3">
          <Logo variant="icon" className="h-12 w-12" alt="" />
          <span className="text-lg tracking-tight">
            <span className="text-foreground font-semibold">Pradra</span>{' '}
            <span className="text-muted-foreground font-normal">Studio</span>
          </span>
        </div>
        {error ? (
          <>
            <p role="alert" className="mt-6 text-sm text-destructive">
              {error}
            </p>
            <Link
              to="/login"
              className="mt-4 inline-block text-sm font-medium text-link hover:underline"
            >
              Back to sign in
            </Link>
          </>
        ) : (
          <p className="mt-6 text-sm text-muted-foreground">Completing sign-in…</p>
        )}
      </div>
    </div>
  )
}

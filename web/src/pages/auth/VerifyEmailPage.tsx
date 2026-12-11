import { useEffect, useRef, useState } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router-dom'
import { resendVerification, verifyEmail } from '../../features/auth/session'
import { useAuthStore } from '../../stores/auth'
import { Logo } from '../../components/Logo'
import { ThemeToggle } from '../../components/ThemeToggle'
import { NoIndex } from '../../components/Seo'

type Phase = 'verifying' | 'success' | 'error' | 'missing'

// VerifyEmailPage consumes the token from the emailed link (P-019). On mount it
// calls verify-email once; the result drives a success / invalid-link state.
// An invalid or expired link offers a resend so the user is never stuck.
export function VerifyEmailPage() {
  const authed = useAuthStore((s) => s.accessToken !== null)
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const token = searchParams.get('token') ?? ''

  const [phase, setPhase] = useState<Phase>(token ? 'verifying' : 'missing')
  const [message, setMessage] = useState<string | null>(null)
  const [resendEmail, setResendEmail] = useState('')
  const [resent, setResent] = useState(false)
  // Guard against React 18 StrictMode double-invoke consuming the single-use
  // token twice (the second call would 401 and flip a success into an error).
  const ranRef = useRef(false)

  useEffect(() => {
    if (!token || ranRef.current) return
    ranRef.current = true
    void (async () => {
      const result = await verifyEmail(token)
      if (result.ok) {
        setPhase('success')
      } else {
        setPhase('error')
        setMessage(result.message ?? 'Verification failed')
      }
    })()
  }, [token])

  if (authed) {
    return <Navigate to="/dashboard" replace />
  }

  async function onResend(e: React.FormEvent) {
    e.preventDefault()
    if (!resendEmail) return
    setResent(false)
    await resendVerification(resendEmail)
    setResent(true)
  }

  return (
    <div className="relative flex min-h-screen items-center justify-center bg-background p-4">
      <NoIndex path="/verify-email" />
      <ThemeToggle className="absolute top-4 right-4" />
      <div className="w-full max-w-sm rounded-lg border border-border bg-card p-8">
        <div className="flex flex-col items-center gap-3">
          <Logo variant="icon" className="h-12 w-12" alt="" />
          <span className="text-lg tracking-tight">
            <span className="text-foreground font-semibold">Pradra</span>{' '}
            <span className="text-muted-foreground font-normal">Studio</span>
          </span>
        </div>

        {phase === 'verifying' ? (
          <p className="mt-6 text-center text-sm text-muted-foreground">Verifying your email…</p>
        ) : null}

        {phase === 'success' ? (
          <div className="mt-6 space-y-4">
            <div
              role="status"
              className="rounded-md border border-border bg-muted p-3 text-sm text-foreground"
            >
              Your email is verified. You can now sign in.
            </div>
            <button
              type="button"
              onClick={() => navigate('/login', { replace: true })}
              className="w-full rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground hover:bg-primary/90"
            >
              Continue to sign in
            </button>
          </div>
        ) : null}

        {phase === 'missing' || phase === 'error' ? (
          <div className="mt-6 space-y-4">
            <div
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
            >
              {phase === 'missing'
                ? 'This verification link is missing its token.'
                : (message ?? 'This verification link is invalid or has expired.')}
            </div>

            <form onSubmit={onResend} className="space-y-3" noValidate>
              <div>
                <label htmlFor="resend_email" className="block text-sm font-medium text-foreground">
                  Resend the verification link
                </label>
                <input
                  id="resend_email"
                  type="email"
                  autoComplete="email"
                  placeholder="you@company.com"
                  value={resendEmail}
                  onChange={(e) => setResendEmail(e.target.value)}
                  className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                />
              </div>
              <button
                type="submit"
                className="w-full rounded-md border border-input px-3 py-2 text-sm font-medium text-foreground hover:bg-muted"
              >
                Send new link
              </button>
              {resent ? (
                <p role="status" className="text-center text-sm text-muted-foreground">
                  If an unverified account exists for that email, a new link has been sent.
                </p>
              ) : null}
            </form>

            <p className="text-center text-sm text-muted-foreground">
              <Link to="/login" className="font-medium text-link hover:underline">
                Back to sign in
              </Link>
            </p>
          </div>
        ) : null}
      </div>
    </div>
  )
}

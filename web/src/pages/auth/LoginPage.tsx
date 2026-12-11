import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { Link, Navigate, useLocation, useNavigate } from 'react-router-dom'
import { z } from 'zod'
import { login, resendVerification } from '../../features/auth/session'
import { useAuthStore } from '../../stores/auth'
import { Logo } from '../../components/Logo'
import { ThemeToggle } from '../../components/ThemeToggle'
import { NoIndex } from '../../components/Seo'
import { SocialLoginSection } from '../../components/auth/SocialLoginSection'

const loginSchema = z.object({
  email: z.string().email('Enter a valid email address'),
  password: z.string().min(1, 'Password is required'),
})

type LoginForm = z.infer<typeof loginSchema>

export function LoginPage() {
  const authed = useAuthStore((s) => s.accessToken !== null)
  const navigate = useNavigate()
  const location = useLocation()
  const [serverError, setServerError] = useState<string | null>(null)
  // Set when login fails with EMAIL_UNVERIFIED (P-019): show a resend prompt for
  // that email instead of a generic error.
  const [unverifiedEmail, setUnverifiedEmail] = useState<string | null>(null)
  const [resent, setResent] = useState(false)

  const {
    register,
    handleSubmit,
    formState: { errors, isSubmitting },
  } = useForm<LoginForm>({
    resolver: zodResolver(loginSchema),
    mode: 'onBlur',
  })

  if (authed) {
    return <Navigate to="/dashboard" replace />
  }

  const from = (location.state as { from?: { pathname: string } } | null)?.from?.pathname ?? '/dashboard'

  async function onSubmit(values: LoginForm) {
    setServerError(null)
    setUnverifiedEmail(null)
    setResent(false)
    const result = await login(values.email, values.password)
    if (!result.ok) {
      if (result.needsVerification) {
        setUnverifiedEmail(values.email)
        return
      }
      setServerError(result.message ?? 'Login failed')
      return
    }
    navigate(from, { replace: true })
  }

  async function onResend() {
    if (!unverifiedEmail) return
    setResent(false)
    await resendVerification(unverifiedEmail)
    setResent(true)
  }

  return (
    <div className="relative flex min-h-screen items-center justify-center bg-background p-4">
      <NoIndex path="/login" />
      <ThemeToggle className="absolute top-4 right-4" />
      <div className="w-full max-w-sm rounded-lg border border-border bg-card p-8">
        <div className="flex flex-col items-center gap-3">
          <Logo variant="icon" className="h-12 w-12" alt="" />
          <span className="text-lg tracking-tight">
            <span className="text-foreground font-semibold">Pradra</span>{' '}
            <span className="text-muted-foreground font-normal">Studio</span>
          </span>
        </div>
        <p className="mt-3 text-center text-sm text-muted-foreground">Sign in to your account</p>

        <form className="mt-6 space-y-4" onSubmit={handleSubmit(onSubmit)} noValidate>
          {unverifiedEmail ? (
            <div
              role="alert"
              className="rounded-md border border-amber-500/30 bg-amber-500/10 p-3 text-sm text-foreground"
            >
              <p>
                Your email isn&apos;t verified yet. Check your inbox for the link we sent to{' '}
                <span className="font-medium">{unverifiedEmail}</span>.
              </p>
              <button
                type="button"
                onClick={onResend}
                className="mt-2 font-medium text-link hover:underline"
              >
                Resend verification email
              </button>
              {resent ? (
                <p role="status" className="mt-2 text-muted-foreground">
                  If your account still needs verification, a new link is on its way.
                </p>
              ) : null}
            </div>
          ) : null}

          {serverError ? (
            <div
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
            >
              {serverError}
            </div>
          ) : null}

          <div>
            <label htmlFor="email" className="block text-sm font-medium text-foreground">
              Email <span aria-hidden="true">*</span>
            </label>
            <input
              id="email"
              type="email"
              autoComplete="email"
              placeholder="you@company.com"
              className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
              {...register('email')}
            />
            {errors.email ? (
              <p role="alert" className="mt-1 text-xs text-destructive">
                {errors.email.message}
              </p>
            ) : null}
          </div>

          <div>
            <div className="flex items-center justify-between">
              <label htmlFor="password" className="block text-sm font-medium text-foreground">
                Password <span aria-hidden="true">*</span>
              </label>
              <Link to="/forgot-password" className="text-xs font-medium text-link hover:underline">
                Forgot password?
              </Link>
            </div>
            <input
              id="password"
              type="password"
              autoComplete="current-password"
              placeholder="Enter your password"
              className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
              {...register('password')}
            />
            {errors.password ? (
              <p role="alert" className="mt-1 text-xs text-destructive">
                {errors.password.message}
              </p>
            ) : null}
          </div>

          <button
            type="submit"
            disabled={isSubmitting}
            className="w-full rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50"
          >
            {isSubmitting ? 'Signing in…' : 'Sign in'}
          </button>
        </form>

        <SocialLoginSection />

        <p className="mt-4 text-center text-sm text-muted-foreground">
          Don&apos;t have an account?{' '}
          <Link to="/register" className="font-medium text-link hover:underline">
            Sign up
          </Link>
        </p>

        <p className="mt-2 text-center text-xs text-muted-foreground">
          <Link to="/terms" className="hover:text-foreground hover:underline">
            Terms and Conditions
          </Link>
        </p>
      </div>
    </div>
  )
}

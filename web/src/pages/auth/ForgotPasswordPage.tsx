import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { Link, Navigate } from 'react-router-dom'
import { z } from 'zod'
import { forgotPassword } from '../../features/auth/session'
import { useAuthStore } from '../../stores/auth'
import { Logo } from '../../components/Logo'
import { ThemeToggle } from '../../components/ThemeToggle'
import { NoIndex } from '../../components/Seo'

const forgotPasswordSchema = z.object({
  email: z.string().email('Enter a valid email address'),
})

type ForgotPasswordForm = z.infer<typeof forgotPasswordSchema>

export function ForgotPasswordPage() {
  const authed = useAuthStore((s) => s.accessToken !== null)
  const [serverError, setServerError] = useState<string | null>(null)
  const [sent, setSent] = useState(false)

  const {
    register,
    handleSubmit,
    formState: { errors, isSubmitting },
  } = useForm<ForgotPasswordForm>({
    resolver: zodResolver(forgotPasswordSchema),
    mode: 'onBlur',
  })

  if (authed) {
    return <Navigate to="/dashboard" replace />
  }

  async function onSubmit(values: ForgotPasswordForm) {
    setServerError(null)
    const result = await forgotPassword(values.email)
    if (!result.ok) {
      setServerError(result.message ?? 'Request failed')
      return
    }
    setSent(true)
  }

  return (
    <div className="relative flex min-h-screen items-center justify-center bg-background p-4">
      <NoIndex path="/forgot-password" />
      <ThemeToggle className="absolute top-4 right-4" />
      <div className="w-full max-w-sm rounded-lg border border-border bg-card p-8">
        <div className="flex flex-col items-center gap-3">
          <Logo variant="icon" className="h-12 w-12" alt="" />
          <span className="text-lg tracking-tight">
            <span className="text-foreground font-semibold">Pradra</span>{' '}
            <span className="text-muted-foreground font-normal">Studio</span>
          </span>
        </div>
        <p className="mt-3 text-center text-sm text-muted-foreground">
          Reset your password
        </p>

        {sent ? (
          <div className="mt-6 space-y-4">
            <div
              role="status"
              className="rounded-md border border-border bg-muted p-3 text-sm text-foreground"
            >
              If an account exists for that email, a reset link has been sent. Check your inbox.
            </div>
            <p className="text-center text-sm text-muted-foreground">
              <Link to="/login" className="font-medium text-link hover:underline">
                Back to sign in
              </Link>
            </p>
          </div>
        ) : (
          <form className="mt-6 space-y-4" onSubmit={handleSubmit(onSubmit)} noValidate>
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

            <button
              type="submit"
              disabled={isSubmitting}
              className="w-full rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50"
            >
              {isSubmitting ? 'Sending…' : 'Send reset link'}
            </button>

            <p className="text-center text-sm text-muted-foreground">
              <Link to="/login" className="font-medium text-link hover:underline">
                Back to sign in
              </Link>
            </p>
          </form>
        )}
      </div>
    </div>
  )
}

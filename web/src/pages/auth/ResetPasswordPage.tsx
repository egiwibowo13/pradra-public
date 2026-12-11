import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router-dom'
import { z } from 'zod'
import { resetPassword } from '../../features/auth/session'
import { useAuthStore } from '../../stores/auth'
import { Logo } from '../../components/Logo'
import { ThemeToggle } from '../../components/ThemeToggle'
import { NoIndex } from '../../components/Seo'

const resetPasswordSchema = z
  .object({
    password: z.string().min(8, 'Password must be at least 8 characters'),
    confirmPassword: z.string().min(1, 'Confirm your password'),
  })
  .refine((v) => v.password === v.confirmPassword, {
    message: 'Passwords do not match',
    path: ['confirmPassword'],
  })

type ResetPasswordForm = z.infer<typeof resetPasswordSchema>

export function ResetPasswordPage() {
  const authed = useAuthStore((s) => s.accessToken !== null)
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const token = searchParams.get('token') ?? ''
  const [serverError, setServerError] = useState<string | null>(null)
  const [done, setDone] = useState(false)

  const {
    register,
    handleSubmit,
    formState: { errors, isSubmitting },
  } = useForm<ResetPasswordForm>({
    resolver: zodResolver(resetPasswordSchema),
    mode: 'onBlur',
  })

  if (authed) {
    return <Navigate to="/dashboard" replace />
  }

  async function onSubmit(values: ResetPasswordForm) {
    setServerError(null)
    const result = await resetPassword(token, values.password)
    if (!result.ok) {
      setServerError(result.message ?? 'Reset failed')
      return
    }
    setDone(true)
  }

  return (
    <div className="relative flex min-h-screen items-center justify-center bg-background p-4">
      <NoIndex path="/reset-password" />
      <ThemeToggle className="absolute top-4 right-4" />
      <div className="w-full max-w-sm rounded-lg border border-border bg-card p-8">
        <div className="flex flex-col items-center gap-3">
          <Logo variant="icon" className="h-12 w-12" alt="" />
          <span className="text-lg tracking-tight">
            <span className="text-foreground font-semibold">Pradra</span>{' '}
            <span className="text-muted-foreground font-normal">Studio</span>
          </span>
        </div>
        <p className="mt-3 text-center text-sm text-muted-foreground">Set a new password</p>

        {done ? (
          <div className="mt-6 space-y-4">
            <div
              role="status"
              className="rounded-md border border-border bg-muted p-3 text-sm text-foreground"
            >
              Password reset. All other sessions have been signed out — sign in with your new
              password.
            </div>
            <button
              type="button"
              onClick={() => navigate('/login', { replace: true })}
              className="w-full rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground hover:bg-primary/90"
            >
              Go to sign in
            </button>
          </div>
        ) : !token ? (
          <div className="mt-6 space-y-4">
            <div
              role="alert"
              className="rounded-md border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive"
            >
              This reset link is missing its token. Request a new one.
            </div>
            <p className="text-center text-sm text-muted-foreground">
              <Link to="/forgot-password" className="font-medium text-link hover:underline">
                Request a new link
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
                {serverError}{' '}
                <Link to="/forgot-password" className="font-medium underline">
                  Request a new link
                </Link>
              </div>
            ) : null}

            <div>
              <label htmlFor="password" className="block text-sm font-medium text-foreground">
                New password <span aria-hidden="true">*</span>
              </label>
              <input
                id="password"
                type="password"
                autoComplete="new-password"
                className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                {...register('password')}
              />
              {errors.password ? (
                <p role="alert" className="mt-1 text-xs text-destructive">
                  {errors.password.message}
                </p>
              ) : null}
            </div>

            <div>
              <label
                htmlFor="confirmPassword"
                className="block text-sm font-medium text-foreground"
              >
                Confirm password <span aria-hidden="true">*</span>
              </label>
              <input
                id="confirmPassword"
                type="password"
                autoComplete="new-password"
                className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
                {...register('confirmPassword')}
              />
              {errors.confirmPassword ? (
                <p role="alert" className="mt-1 text-xs text-destructive">
                  {errors.confirmPassword.message}
                </p>
              ) : null}
            </div>

            <button
              type="submit"
              disabled={isSubmitting}
              className="w-full rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50"
            >
              {isSubmitting ? 'Resetting…' : 'Reset password'}
            </button>
          </form>
        )}
      </div>
    </div>
  )
}

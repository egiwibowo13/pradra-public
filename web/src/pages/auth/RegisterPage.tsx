import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { Link, Navigate } from 'react-router-dom'
import { z } from 'zod'
import {
  register as registerAccount,
  resendVerification,
} from '../../features/auth/session'
import { useAuthStore } from '../../stores/auth'
import { Logo } from '../../components/Logo'
import { ThemeToggle } from '../../components/ThemeToggle'
import { NoIndex } from '../../components/Seo'
import { SocialLoginSection } from '../../components/auth/SocialLoginSection'

const slugPattern = /^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$/

const registerSchema = z.object({
  displayName: z.string().optional(),
  email: z.string().email('Enter a valid email address'),
  password: z.string().min(8, 'Password must be at least 8 characters'),
  organizationName: z.string().min(1, 'Organization name is required'),
  organizationSlug: z.union([
    z.literal(''),
    z
      .string()
      .regex(
        slugPattern,
        'Lowercase letters, digits, and hyphens; 3–64 chars; no leading/trailing hyphen',
      ),
  ]),
})

type RegisterForm = z.infer<typeof registerSchema>

// Best-effort client-side preview of the backend's auto-slugify (P-109); the
// server is the source of truth and re-derives/validates independently.
function slugifyPreview(name: string): string {
  return name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 64)
    .replace(/-+$/g, '')
}

export function RegisterPage() {
  const authed = useAuthStore((s) => s.accessToken !== null)
  const [serverError, setServerError] = useState<string | null>(null)
  const [slugTouched, setSlugTouched] = useState(false)
  const [registeredEmail, setRegisteredEmail] = useState<string | null>(null)
  const [resent, setResent] = useState(false)

  const {
    register,
    handleSubmit,
    watch,
    setValue,
    formState: { errors, isSubmitting },
  } = useForm<RegisterForm>({
    resolver: zodResolver(registerSchema),
    mode: 'onBlur',
    defaultValues: { organizationSlug: '' },
  })

  const organizationName = watch('organizationName') ?? ''

  if (authed) {
    return <Navigate to="/dashboard" replace />
  }

  function onOrganizationNameChange(value: string) {
    if (!slugTouched) {
      setValue('organizationSlug', slugifyPreview(value))
    }
  }

  async function onSubmit(values: RegisterForm) {
    setServerError(null)
    const result = await registerAccount({
      email: values.email,
      password: values.password,
      displayName: values.displayName,
      organizationName: values.organizationName,
      organizationSlug: values.organizationSlug,
    })
    if (!result.ok || !result.email) {
      setServerError(result.message ?? 'Registration failed')
      return
    }
    // The account is created unverified (P-019); no session is established.
    // Show a "check your email" state instead of navigating into the app.
    setRegisteredEmail(result.email)
  }

  async function onResend() {
    if (!registeredEmail) return
    setResent(false)
    await resendVerification(registeredEmail)
    setResent(true)
  }

  if (registeredEmail) {
    return (
      <div className="relative flex min-h-screen items-center justify-center bg-background p-4">
        <ThemeToggle className="absolute top-4 right-4" />
        <div className="w-full max-w-sm rounded-lg border border-border bg-card p-8">
          <div className="flex flex-col items-center gap-3">
            <Logo variant="icon" className="h-12 w-12" alt="" />
            <span className="text-lg tracking-tight">
              <span className="text-foreground font-semibold">Pradra</span>{' '}
              <span className="text-muted-foreground font-normal">Studio</span>
            </span>
          </div>
          <h1 className="mt-4 text-center text-base font-semibold text-foreground">
            Check your email
          </h1>
          <p className="mt-2 text-center text-sm text-muted-foreground">
            We sent a verification link to{' '}
            <span className="font-medium text-foreground">{registeredEmail}</span>. Click it to
            activate your account, then sign in.
          </p>

          {resent ? (
            <div
              role="status"
              className="mt-4 rounded-md border border-border bg-muted p-3 text-center text-sm text-foreground"
            >
              If your account still needs verification, a new link is on its way.
            </div>
          ) : null}

          <button
            type="button"
            onClick={onResend}
            className="mt-6 w-full rounded-md border border-input px-3 py-2 text-sm font-medium text-foreground hover:bg-muted"
          >
            Resend verification email
          </button>

          <p className="mt-4 text-center text-sm text-muted-foreground">
            <Link to="/login" className="font-medium text-link hover:underline">
              Back to sign in
            </Link>
          </p>
        </div>
      </div>
    )
  }

  return (
    <div className="relative flex min-h-screen items-center justify-center bg-background p-4">
      <NoIndex path="/register" />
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
          Create your account and organization
        </p>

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
            <label htmlFor="display_name" className="block text-sm font-medium text-foreground">
              Your name
            </label>
            <input
              id="display_name"
              type="text"
              autoComplete="name"
              placeholder="Jane Doe"
              className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
              {...register('displayName')}
            />
          </div>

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
            <label htmlFor="password" className="block text-sm font-medium text-foreground">
              Password <span aria-hidden="true">*</span>
            </label>
            <input
              id="password"
              type="password"
              autoComplete="new-password"
              placeholder="At least 8 characters"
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
              htmlFor="organization_name"
              className="block text-sm font-medium text-foreground"
            >
              Organization name <span aria-hidden="true">*</span>
            </label>
            <input
              id="organization_name"
              type="text"
              placeholder="Acme Corp"
              className="mt-2 w-full rounded-md border border-input px-3 py-2 text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
              {...register('organizationName', {
                onChange: (e) => onOrganizationNameChange(e.target.value),
              })}
            />
            {errors.organizationName ? (
              <p role="alert" className="mt-1 text-xs text-destructive">
                {errors.organizationName.message}
              </p>
            ) : null}
          </div>

          <div>
            <label
              htmlFor="organization_slug"
              className="block text-sm font-medium text-foreground"
            >
              Organization slug
            </label>
            <input
              id="organization_slug"
              type="text"
              placeholder={organizationName ? slugifyPreview(organizationName) : 'e.g. acme-corp'}
              className="mt-2 w-full rounded-md border border-input px-3 py-2 font-mono text-sm focus:border-ring focus:ring-2 focus:ring-ring/30 focus:outline-none"
              {...register('organizationSlug', {
                onChange: () => setSlugTouched(true),
              })}
            />
            <p className="mt-1 text-xs text-muted-foreground">
              Auto-generated from the organization name; edit if you want something different.
            </p>
            {errors.organizationSlug ? (
              <p role="alert" className="mt-1 text-xs text-destructive">
                {errors.organizationSlug.message}
              </p>
            ) : null}
          </div>

          <button
            type="submit"
            disabled={isSubmitting}
            className="w-full rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50"
          >
            {isSubmitting ? 'Creating account…' : 'Create account'}
          </button>

          <p className="text-center text-xs text-muted-foreground">
            By creating an account you agree to our{' '}
            <Link to="/terms" className="font-medium text-link hover:underline">
              Terms and Conditions
            </Link>
            .
          </p>
        </form>

        <SocialLoginSection />

        <p className="mt-4 text-center text-sm text-muted-foreground">
          Already have an account?{' '}
          <Link to="/login" className="font-medium text-link hover:underline">
            Sign in
          </Link>
        </p>
      </div>
    </div>
  )
}

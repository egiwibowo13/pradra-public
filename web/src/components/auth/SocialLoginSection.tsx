import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { fetchAuthProviders, startGoogleLogin } from '../../features/auth/session'

// The official Google "G" mark (inline SVG). Google's branding guidelines allow
// the multi-color G on a sign-in button; it is the only colored element on the
// otherwise-monochrome auth screens (DESIGN.md).
function GoogleG({ className }: { className?: string }) {
  return (
    <svg className={className} viewBox="0 0 18 18" aria-hidden="true" focusable="false">
      <path
        fill="#4285F4"
        d="M17.64 9.2c0-.64-.06-1.25-.16-1.84H9v3.48h4.84a4.14 4.14 0 0 1-1.8 2.72v2.26h2.92c1.7-1.57 2.68-3.88 2.68-6.62z"
      />
      <path
        fill="#34A853"
        d="M9 18c2.43 0 4.47-.8 5.96-2.18l-2.92-2.26c-.8.54-1.84.86-3.04.86-2.34 0-4.32-1.58-5.03-3.7H.96v2.34A9 9 0 0 0 9 18z"
      />
      <path
        fill="#FBBC05"
        d="M3.97 10.72a5.4 5.4 0 0 1 0-3.44V4.94H.96a9 9 0 0 0 0 8.12l3.01-2.34z"
      />
      <path
        fill="#EA4335"
        d="M9 3.58c1.32 0 2.5.45 3.44 1.35l2.58-2.58C13.47.9 11.43 0 9 0A9 9 0 0 0 .96 4.94l3.01 2.34C4.68 5.16 6.66 3.58 9 3.58z"
      />
    </svg>
  )
}

// Renders an "or" divider + "Continue with Google" button, but only when the
// backend reports the provider enabled (P-016 D6). While the flag is loading it
// renders nothing, so the password form is never blocked.
export function SocialLoginSection() {
  const { data } = useQuery({ queryKey: ['auth-providers'], queryFn: fetchAuthProviders })
  const [error, setError] = useState<string | null>(null)
  const [pending, setPending] = useState(false)

  if (!data?.google) {
    return null
  }

  async function onClick() {
    setError(null)
    setPending(true)
    const res = await startGoogleLogin()
    if (!res.ok) {
      setError(res.message ?? 'Could not start Google sign-in')
      setPending(false)
    }
    // On success the browser navigates away; leave pending=true.
  }

  return (
    <div className="mt-6">
      <div className="flex items-center gap-3">
        <span className="h-px flex-1 bg-border" />
        <span className="text-xs text-muted-foreground">or</span>
        <span className="h-px flex-1 bg-border" />
      </div>
      {error ? (
        <p role="alert" className="mt-3 text-xs text-destructive">
          {error}
        </p>
      ) : null}
      <button
        type="button"
        onClick={onClick}
        disabled={pending}
        className="mt-4 flex w-full items-center justify-center gap-2 rounded-md border border-input px-3 py-2 text-sm font-medium text-foreground hover:bg-accent disabled:opacity-50"
      >
        <GoogleG className="h-4 w-4" />
        {pending ? 'Redirecting…' : 'Continue with Google'}
      </button>
    </div>
  )
}

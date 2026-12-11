import { Link } from 'react-router-dom'

export function NotFoundPage() {
  return (
    <div className="flex flex-col items-center justify-center py-24 text-center">
      <p className="text-5xl font-bold text-muted-foreground">404</p>
      <h1 className="mt-4 text-heading-3">Page not found</h1>
      <Link to="/dashboard" className="mt-4 text-sm text-link hover:underline">
        Back to dashboard
      </Link>
    </div>
  )
}

import { useState } from 'react'
import { Link, NavLink, Outlet, useNavigate } from 'react-router-dom'
import { Menu, Rocket, X } from 'lucide-react'
import { groupedDocs } from '../../features/docs/manifest'
import { searchDocs } from '../../features/docs/search'
import { useAuthStore } from '../../stores/auth'
import { Wordmark } from '../../components/Logo'
import { ThemeToggle } from '../../components/ThemeToggle'

const linkCls = ({ isActive }: { isActive: boolean }) =>
  `block rounded-md px-3 py-1.5 text-sm transition-colors ${
    isActive
      ? 'bg-sidebar-accent text-sidebar-primary font-medium'
      : 'text-sidebar-foreground hover:bg-sidebar-accent/60 hover:text-foreground'
  }`

export function DocsLayout() {
  const navigate = useNavigate()
  const [query, setQuery] = useState('')
  // Off-canvas sidebar for mobile: on <md the aside is hidden, this flips it
  // into an overlay drawer.
  const [menuOpen, setMenuOpen] = useState(false)
  const groups = groupedDocs()
  const results = query.trim() ? searchDocs(query).slice(0, 8) : []
  // The portal is public. A signed-in reader gets a link back into the app; a
  // signed-out one gets a sign-in call to action.
  const signedIn = useAuthStore((s) => Boolean(s.accessToken))

  // Shared sidebar body — rendered once in the desktop rail and once in the
  // mobile drawer. Navigating from either closes the drawer.
  const sidebar = (
    <>
      <div className="relative">
        <input
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Search docs…"
          aria-label="Search documentation"
          className="border-input focus:border-ring focus:ring-ring/30 w-full rounded-md border px-3 py-1.5 text-sm focus:ring-2 focus:outline-none"
        />
        {results.length > 0 ? (
          <div className="border-border bg-popover absolute z-20 mt-1 w-full overflow-hidden rounded-md border shadow-lg">
            {results.map((r) => (
              <button
                key={r.slug}
                type="button"
                onClick={() => {
                  navigate(`/docs/${r.slug}`)
                  setQuery('')
                  setMenuOpen(false)
                }}
                className="hover:bg-accent block w-full px-3 py-2 text-left"
              >
                <span className="text-foreground block text-sm font-medium">{r.title}</span>
                <span className="text-muted-foreground line-clamp-1 block text-xs">
                  {r.snippet}
                </span>
              </button>
            ))}
          </div>
        ) : null}
      </div>

      <nav aria-label="Documentation" className="mt-4 space-y-5">
        {groups.map((g) => (
          <div key={g.label}>
            <p className="text-muted-foreground/80 px-3 pb-1 text-[11px] font-medium">{g.label}</p>
            <div className="flex flex-col gap-0.5">
              {g.docs.map((d) => (
                <NavLink
                  key={d.slug}
                  to={`/docs/${d.slug}`}
                  className={linkCls}
                  onClick={() => setMenuOpen(false)}
                >
                  {d.title}
                </NavLink>
              ))}
            </div>
          </div>
        ))}
        {/* Developer material sits below the product docs: the Studio UI
            covers the whole lifecycle without an SDK, so clients and the raw
            API are integration reference, not the entry point. */}
        <div>
          <p className="text-muted-foreground/80 px-3 pb-1 text-[11px] font-medium">Developers</p>
          <div className="flex flex-col gap-0.5">
            <NavLink to="/docs/sdk" className={linkCls} onClick={() => setMenuOpen(false)}>
              <span className="flex items-center gap-2">
                <Rocket className="h-3.5 w-3.5" aria-hidden /> SDKs & API clients
              </span>
            </NavLink>
            {/* API reference tab hidden for now — route still mounted at
                /docs/api, just not linked from nav. */}
          </div>
        </div>
      </nav>
    </>
  )

  return (
    <div className="bg-background text-foreground flex min-h-screen flex-col">
      <header className="border-border bg-card sticky top-0 z-30 flex h-14 items-center justify-between border-b px-4 md:px-6">
        <Link to="/docs" aria-label="Pradra Studio documentation" className="flex items-center gap-2">
          <Wordmark iconClassName="h-7 w-7" textClassName="text-lg" />
          <span className="text-muted-foreground border-border ml-1 border-l pl-3 text-sm">Docs</span>
        </Link>
        <div className="flex items-center gap-1">
          <ThemeToggle />
          {signedIn ? (
            <Link
              to="/dashboard"
              className="hover:bg-accent rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
            >
              Back to app
            </Link>
          ) : (
            <Link
              to="/login"
              className="bg-primary text-primary-foreground hover:bg-primary/90 rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
            >
              Sign in
            </Link>
          )}
        </div>
      </header>

      <div className="mx-auto flex w-full max-w-screen-xl flex-1 gap-8 px-4 py-8 md:px-6">
      <aside className="sticky top-20 hidden h-fit w-60 shrink-0 self-start md:block">
        {sidebar}
      </aside>

      {/* Mobile off-canvas drawer */}
      {menuOpen ? (
        <div className="fixed inset-0 z-40 md:hidden" role="dialog" aria-modal="true" aria-label="Documentation menu">
          <div
            className="absolute inset-0 bg-black/50"
            onClick={() => setMenuOpen(false)}
            aria-hidden
          />
          <div className="bg-card border-border absolute inset-y-0 left-0 flex w-72 max-w-[85%] flex-col overflow-y-auto border-r p-4 shadow-xl">
            <div className="mb-3 flex items-center justify-between">
              <span className="text-sm font-medium">Documentation</span>
              <button
                type="button"
                onClick={() => setMenuOpen(false)}
                aria-label="Close menu"
                className="hover:bg-accent rounded-md p-1.5"
              >
                <X className="h-4 w-4" aria-hidden />
              </button>
            </div>
            {sidebar}
          </div>
        </div>
      ) : null}

      <div className="min-w-0 flex-1">
        <button
          type="button"
          onClick={() => setMenuOpen(true)}
          className="border-border hover:bg-accent mb-4 flex items-center gap-2 rounded-md border px-3 py-1.5 text-sm font-medium md:hidden"
          aria-label="Open documentation menu"
        >
          <Menu className="h-4 w-4" aria-hidden />
          Documentation
        </button>
        <Outlet />
      </div>
      </div>
    </div>
  )
}

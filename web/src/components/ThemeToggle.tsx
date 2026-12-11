import { Moon, Sun } from 'lucide-react'
import { useResolvedTheme, useThemeStore } from '../stores/theme'

// Standalone light/dark toggle for shells without a user menu (docs portal,
// auth pages, landing). The app shell instead offers Light/Dark/System inside
// the Topbar user dropdown; this button collapses `system` into an explicit
// choice on first click.
export function ThemeToggle({ className = '' }: { className?: string }) {
  const resolved = useResolvedTheme()
  const setTheme = useThemeStore((s) => s.setTheme)
  const next = resolved === 'dark' ? 'light' : 'dark'
  return (
    <button
      type="button"
      onClick={() => setTheme(next)}
      aria-label={`Switch to ${next} theme`}
      title={`Switch to ${next} theme`}
      className={`text-muted-foreground hover:bg-accent hover:text-foreground inline-flex size-8 items-center justify-center rounded-md transition-colors outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 ${className}`}
    >
      {resolved === 'dark' ? (
        <Sun aria-hidden className="size-4" />
      ) : (
        <Moon aria-hidden className="size-4" />
      )}
    </button>
  )
}

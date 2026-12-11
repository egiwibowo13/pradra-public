import { Link, useNavigate } from 'react-router-dom'
import { Check, Moon, Sun, SunMoon } from 'lucide-react'
import { logout } from '../../features/auth/session'
import { useAuthStore } from '../../stores/auth'
import { useThemeStore, type Theme } from '../../stores/theme'
import { ContextSwitcher } from './ContextSwitcher'
import { Wordmark } from '../Logo'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu'

const THEME_OPTIONS: { value: Theme; label: string; icon: typeof Sun }[] = [
  { value: 'light', label: 'Light', icon: Sun },
  { value: 'dark', label: 'Dark', icon: Moon },
  { value: 'system', label: 'System', icon: SunMoon },
]

export function Topbar() {
  const user = useAuthStore((s) => s.user)
  const theme = useThemeStore((s) => s.theme)
  const setTheme = useThemeStore((s) => s.setTheme)
  const navigate = useNavigate()

  async function handleLogout() {
    await logout()
    navigate('/login')
  }

  return (
    <header className="border-border bg-background flex h-12 items-center justify-between border-b px-4">
      <div className="flex items-center gap-5">
        <Link to="/dashboard" aria-label="Pradra Studio home" className="shrink-0">
          <Wordmark iconClassName="h-6 w-6" textClassName="text-base" />
        </Link>
        <ContextSwitcher />
      </div>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            className="hover:bg-accent flex items-center gap-2 rounded-md px-2 py-1 text-sm transition-colors outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
            aria-label="User menu"
          >
            <span className="bg-muted text-foreground border-border flex size-6 items-center justify-center rounded-full border text-xs font-medium">
              {(user?.display_name || user?.email || '?').slice(0, 1).toUpperCase()}
            </span>
            <span className="hidden sm:inline">
              {user?.display_name || user?.email || 'Account'}
            </span>
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-44">
          <DropdownMenuItem asChild>
            <Link to="/profile">Profile</Link>
          </DropdownMenuItem>
          <DropdownMenuItem asChild>
            <Link to="/tokens">API Tokens</Link>
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuLabel className="text-muted-foreground text-xs font-normal">
            Theme
          </DropdownMenuLabel>
          {THEME_OPTIONS.map(({ value, label, icon: Icon }) => (
            <DropdownMenuItem key={value} onSelect={() => setTheme(value)}>
              <Icon aria-hidden className="size-4" />
              {label}
              {theme === value && <Check aria-hidden className="ml-auto size-4" />}
            </DropdownMenuItem>
          ))}
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onSelect={handleLogout}>
            Log out
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </header>
  )
}

import { useSyncExternalStore } from 'react'
import { create } from 'zustand'
import { createJSONStorage, persist } from 'zustand/middleware'

export type Theme = 'light' | 'dark' | 'system'

interface ThemeState {
  // Persisted to localStorage (unlike auth/context, which are sessionStorage):
  // a theme preference must survive the session and is not sensitive.
  // index.html has an inline script that reads the same key before first
  // paint to avoid a flash of the wrong theme — keep key + envelope in sync.
  theme: Theme
  setTheme: (theme: Theme) => void
}

export const useThemeStore = create<ThemeState>()(
  persist(
    (set) => ({
      theme: 'system',
      setTheme: (theme) => set({ theme }),
    }),
    {
      name: 'aiforge.theme',
      storage: createJSONStorage(() => localStorage),
    },
  ),
)

function systemPrefersDark(): boolean {
  // Guard: jsdom (tests) has no matchMedia — treat it as light.
  return typeof window.matchMedia === 'function'
    ? window.matchMedia('(prefers-color-scheme: dark)').matches
    : false
}

export function resolveTheme(theme: Theme): 'light' | 'dark' {
  return theme === 'system' ? (systemPrefersDark() ? 'dark' : 'light') : theme
}

function apply(theme: Theme) {
  document.documentElement.classList.toggle('dark', resolveTheme(theme) === 'dark')
}

// Wire the store to the <html> class + follow OS changes while in `system`.
// Called once from main.tsx before render.
export function initTheme() {
  apply(useThemeStore.getState().theme)
  useThemeStore.subscribe((state) => apply(state.theme))
  if (typeof window.matchMedia === 'function') {
    window
      .matchMedia('(prefers-color-scheme: dark)')
      .addEventListener('change', () => apply(useThemeStore.getState().theme))
  }
}

function subscribeSystemTheme(cb: () => void) {
  if (typeof window.matchMedia !== 'function') return () => {}
  const mq = window.matchMedia('(prefers-color-scheme: dark)')
  mq.addEventListener('change', cb)
  return () => mq.removeEventListener('change', cb)
}

// Convenience for components that must re-render when the applied theme
// changes (RapiDoc/Mermaid embeds re-theme by re-mounting on this value).
// Tracks OS changes too, so `system` stays live without a reload.
export function useResolvedTheme(): 'light' | 'dark' {
  const theme = useThemeStore((s) => s.theme)
  const prefersDark = useSyncExternalStore(subscribeSystemTheme, systemPrefersDark)
  return theme === 'system' ? (prefersDark ? 'dark' : 'light') : theme
}

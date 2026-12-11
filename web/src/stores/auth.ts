import { create } from 'zustand'
import { createJSONStorage, persist } from 'zustand/middleware'
import type { components } from '../api/schema'

export type User = components['schemas']['User']
export type TokenPair = components['schemas']['TokenPair']

interface AuthState {
  accessToken: string | null
  refreshToken: string | null
  user: User | null
  setSession: (pair: TokenPair) => void
  setUser: (user: User) => void
  clear: () => void
}

// Tokens live in memory + sessionStorage (never localStorage) to limit XSS blast radius.
export const useAuthStore = create<AuthState>()(
  persist(
    (set) => ({
      accessToken: null,
      refreshToken: null,
      user: null,
      setSession: (pair) =>
        set({
          accessToken: pair.access_token,
          refreshToken: pair.refresh_token,
          user: pair.user,
        }),
      setUser: (user) => set({ user }),
      clear: () => set({ accessToken: null, refreshToken: null, user: null }),
    }),
    {
      name: 'aiforge.auth',
      storage: createJSONStorage(() => sessionStorage),
    },
  ),
)

export function isAuthenticated(): boolean {
  return useAuthStore.getState().accessToken !== null
}

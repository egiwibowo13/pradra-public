import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { initTheme, resolveTheme, useThemeStore } from './theme'

beforeAll(() => {
  // jsdom has no matchMedia; the store only needs matches + change events.
  vi.stubGlobal(
    'matchMedia',
    vi.fn().mockReturnValue({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }),
  )
})

afterEach(() => {
  useThemeStore.getState().setTheme('system')
  localStorage.clear()
  document.documentElement.classList.remove('dark')
})

describe('theme store', () => {
  it('defaults to system', () => {
    expect(useThemeStore.getState().theme).toBe('system')
  })

  it('setTheme persists to localStorage under aiforge.theme', () => {
    useThemeStore.getState().setTheme('dark')
    const raw = localStorage.getItem('aiforge.theme')
    expect(raw).not.toBeNull()
    // The index.html anti-FOUC script reads this exact envelope shape.
    expect(JSON.parse(raw!).state.theme).toBe('dark')
  })

  it('resolveTheme passes explicit choices through', () => {
    expect(resolveTheme('light')).toBe('light')
    expect(resolveTheme('dark')).toBe('dark')
  })

  it('initTheme applies the stored theme and follows changes', () => {
    useThemeStore.getState().setTheme('dark')
    initTheme()
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    useThemeStore.getState().setTheme('light')
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })
})

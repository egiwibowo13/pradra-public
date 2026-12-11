import { screen, within } from '@testing-library/react'
import type { UserEvent } from '@testing-library/user-event'
import type { components } from '../api/schema'
import { useAuthStore } from '../stores/auth'

// Drive a shadcn/Radix <Select>: click the trigger (found via its accessible
// name / aria-label), then click the option by its visible text. Replaces
// userEvent.selectOptions, which only works on a native <select>.
export async function selectOption(
  user: UserEvent,
  trigger: HTMLElement,
  optionName: string | RegExp,
) {
  await user.click(trigger)
  const listbox = await screen.findByRole('listbox')
  await user.click(await within(listbox).findByRole('option', { name: optionName }))
}

export const testUser: components['schemas']['User'] = {
  id: '00000000-0000-0000-0000-000000000001',
  email: 'dev@example.com',
  display_name: 'Dev User',
  type: 'standard',
  status: 'active',
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

export function seedAuth(overrides?: Partial<{ accessToken: string; refreshToken: string }>) {
  useAuthStore.setState({
    accessToken: overrides?.accessToken ?? 'test-access-token',
    refreshToken: overrides?.refreshToken ?? 'test-refresh-token',
    user: testUser,
  })
}

export function resetAuth() {
  useAuthStore.setState({ accessToken: null, refreshToken: null, user: null })
  sessionStorage.clear()
}

export function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

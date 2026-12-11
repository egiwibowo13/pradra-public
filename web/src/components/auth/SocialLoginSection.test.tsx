import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse } from '../../test/helpers'
import { SocialLoginSection } from './SocialLoginSection'

function renderSection() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <SocialLoginSection />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('SocialLoginSection', () => {
  it('renders the Google button when the provider is enabled', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: { google: { enabled: true } } })),
    )
    renderSection()
    expect(await screen.findByRole('button', { name: /Continue with Google/i })).toBeInTheDocument()
  })

  it('renders nothing when the provider is disabled', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: { google: { enabled: false } } })),
    )
    const { container } = renderSection()
    // Give the query a tick to resolve; the button must never appear.
    await new Promise((r) => setTimeout(r, 0))
    expect(screen.queryByRole('button', { name: /Continue with Google/i })).toBeNull()
    expect(container.textContent).not.toContain('Continue with Google')
  })
})

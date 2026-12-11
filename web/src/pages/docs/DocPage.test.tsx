import { render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { DocPage } from './DocPage'

function renderAt(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/docs/:slug" element={<DocPage />} />
        <Route path="/docs" element={<p>docs home</p>} />
      </Routes>
    </MemoryRouter>,
  )
}

describe('DocPage', () => {
  it('renders a known doc by slug', async () => {
    renderAt('/docs/01-what-is-pradra')
    // The doc renders its headings.
    expect((await screen.findAllByRole('heading', { level: 1 })).length).toBeGreaterThan(0)
    // Breadcrumb links back to the docs home.
    expect(screen.getByRole('link', { name: 'Docs' })).toHaveAttribute('href', '/docs')
  })

  it('shows a not-found message for an unknown slug', () => {
    renderAt('/docs/does-not-exist')
    expect(screen.getByText('That document does not exist.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Back to documentation' })).toBeInTheDocument()
  })
})

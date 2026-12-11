import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { Markdown } from './Markdown'

function renderMd(content: string) {
  return render(
    <MemoryRouter>
      <Markdown content={content} />
    </MemoryRouter>,
  )
}

describe('Markdown', () => {
  it('stamps a slug id on headings for deep-linking', () => {
    const { container } = renderMd('## Acceptance Criteria\n\ntext')
    expect(container.querySelector('#acceptance-criteria')).not.toBeNull()
  })

  it('renders a code block with a copy button', () => {
    const { container } = renderMd('```bash\necho hello\n```')
    expect(screen.getByRole('button', { name: 'Copy' })).toBeInTheDocument()
    // Syntax highlighting splits the source across spans, so assert on the
    // block's combined text rather than a single text node.
    expect(container.querySelector('.docs-code pre')?.textContent).toContain('echo hello')
  })

  it('rewrites an in-doc .md link to an in-app docs route', () => {
    renderMd('See [the solution doc](10-solutions.md).')
    const link = screen.getByRole('link', { name: 'the solution doc' })
    expect(link).toHaveAttribute('href', '/docs/10-solutions')
  })

  it('opens an external link in a new tab', () => {
    renderMd('[external](https://example.com)')
    const link = screen.getByRole('link', { name: 'external' })
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', expect.stringContaining('noopener'))
  })

  it('wraps tables so wide content scrolls instead of the page', () => {
    const { container } = renderMd('| a | b |\n| - | - |\n| 1 | 2 |')
    expect(container.querySelector('.docs-table-wrap table')).not.toBeNull()
  })

  it('renders a mermaid fence as a diagram, not a code block', () => {
    renderMd('```mermaid\ngraph TD; A-->B;\n```')
    expect(screen.getByRole('img', { name: 'diagram' })).toBeInTheDocument()
  })
})

import { render, screen, fireEvent } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { LifecycleRail, type RailStage } from './LifecycleRail'

const stages: RailStage[] = [
  { key: 'draft', label: 'Draft' },
  { key: 'configured', label: 'Configured' },
  { key: 'trained', label: 'Trained' },
  { key: 'deployed', label: 'Deployed' },
]

describe('LifecycleRail', () => {
  it('marks the current stage with aria-current="step"', () => {
    render(<LifecycleRail stages={stages} current="trained" interactive />)
    expect(screen.getByRole('tab', { name: /Trained/ })).toHaveAttribute('aria-current', 'step')
    expect(screen.getByRole('tab', { name: /Draft/ })).not.toHaveAttribute('aria-current')
  })

  it('selects the current stage by default and reflects an explicit selection', () => {
    const { rerender } = render(<LifecycleRail stages={stages} current="trained" interactive />)
    expect(screen.getByRole('tab', { name: /Trained/ })).toHaveAttribute('aria-selected', 'true')
    rerender(<LifecycleRail stages={stages} current="trained" selected="draft" interactive />)
    expect(screen.getByRole('tab', { name: /Draft/ })).toHaveAttribute('aria-selected', 'true')
  })

  it('renders a read-only stepper (list, no tabs) when not interactive', () => {
    render(<LifecycleRail stages={stages} current="trained" interactive={false} ariaLabel="Steps" />)
    expect(screen.queryByRole('tab')).not.toBeInTheDocument()
    const list = screen.getByRole('list', { name: 'Steps' })
    expect(list).toBeInTheDocument()
    const current = screen.getByText('Trained').closest('li')
    expect(current).toHaveAttribute('aria-current', 'step')
  })

  it('fires onSelect on click', () => {
    const onSelect = vi.fn()
    render(<LifecycleRail stages={stages} current="draft" onSelect={onSelect} />)
    fireEvent.click(screen.getByRole('tab', { name: /Deployed/ }))
    expect(onSelect).toHaveBeenCalledWith('deployed')
  })

  it('moves selection with the arrow keys (roving tabindex)', () => {
    const onSelect = vi.fn()
    render(<LifecycleRail stages={stages} current="draft" onSelect={onSelect} />)
    const draft = screen.getByRole('tab', { name: /Draft/ })
    draft.focus()
    fireEvent.keyDown(draft, { key: 'ArrowRight' })
    expect(onSelect).toHaveBeenCalledWith('configured')
  })

  it('renders a forced state override', () => {
    const withFail: RailStage[] = [{ key: 'queued', label: 'Queued', state: 'done' }, { key: 'run', label: 'Running', state: 'failed' }]
    render(<LifecycleRail stages={withFail} current="run" ariaLabel="Run lifecycle" interactive />)
    expect(screen.getByRole('tablist', { name: 'Run lifecycle' })).toBeInTheDocument()
  })
})

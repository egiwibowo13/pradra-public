import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import App from './App'
import { resetAuth, seedAuth } from './test/helpers'

afterEach(() => {
  // Unmount BEFORE resetting auth: clearing the token while the router is
  // still mounted makes RequireAuth fire a replace-Navigate to /login, which
  // would overwrite the URL this hook just restored.
  cleanup()
  resetAuth()
  window.history.pushState({}, '', '/')
})

describe('App shell', () => {
  it('renders the layout with primary navigation when authenticated', () => {
    seedAuth()
    render(<App />)
    const nav = screen.getByRole('navigation', { name: 'Primary' })
    expect(nav).toBeInTheDocument()
    for (const label of [
      'Solutions',
      'Datasets',
      'Models',
      'Deployments',
      'Monitoring',
      'Administration',
    ]) {
      expect(screen.getByRole('link', { name: label })).toBeInTheDocument()
    }
  })

  it('renders the brand in the topbar', () => {
    seedAuth()
    render(<App />)
    // The brand is the Pradra Studio wordmark lockup; assert the home link by
    // its accessible name rather than a single text node (the wordmark splits
    // "Pradra" and "Studio" across styled spans).
    expect(screen.getByRole('link', { name: /pradra studio/i })).toBeInTheDocument()
  })

  it('shows the marketing landing page at the root when unauthenticated', () => {
    render(<App />)
    expect(screen.getByText('From business problem to production AI.')).toBeInTheDocument()
    expect(screen.queryByRole('navigation', { name: 'Primary' })).not.toBeInTheDocument()
  })

  it('still redirects an unauthenticated deep link to the login page', () => {
    window.history.pushState({}, '', '/solutions')
    render(<App />)
    expect(screen.getByText('Sign in to your account')).toBeInTheDocument()
    expect(screen.queryByRole('navigation', { name: 'Primary' })).not.toBeInTheDocument()
  })

  it('redirects the old /welcome URL to the root landing page', () => {
    window.history.pushState({}, '', '/welcome')
    render(<App />)
    expect(screen.getByText('From business problem to production AI.')).toBeInTheDocument()
  })
})

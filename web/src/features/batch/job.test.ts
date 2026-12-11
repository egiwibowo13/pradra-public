import { describe, expect, it } from 'vitest'
import {
  canCancel,
  canDownload,
  hasRowFailures,
  isTerminal,
  pollInterval,
  progressLabel,
  progressPercent,
} from './job'

describe('batch job state', () => {
  it('treats only succeeded/failed/cancelled as terminal', () => {
    expect(isTerminal('queued')).toBe(false)
    expect(isTerminal('running')).toBe(false)
    expect(isTerminal('succeeded')).toBe(true)
    expect(isTerminal('failed')).toBe(true)
    expect(isTerminal('cancelled')).toBe(true)
  })

  it('stops polling once a job is terminal', () => {
    expect(pollInterval('running')).toBe(3000)
    expect(pollInterval('queued')).toBe(3000)
    expect(pollInterval('succeeded')).toBe(false)
    expect(pollInterval('cancelled')).toBe(false)
    expect(pollInterval(undefined)).toBe(false)
  })

  it('offers download for succeeded and failed jobs, not for in-flight ones', () => {
    // A failed job still publishes its result file — that is where the per-row
    // errors are.
    expect(canDownload({ status: 'failed' })).toBe(true)
    expect(canDownload({ status: 'succeeded' })).toBe(true)
    expect(canDownload({ status: 'running' })).toBe(false)
    expect(canDownload({ status: 'cancelled' })).toBe(false)
  })

  it('offers cancel only while a job can still stop', () => {
    expect(canCancel({ status: 'queued' })).toBe(true)
    expect(canCancel({ status: 'running' })).toBe(true)
    expect(canCancel({ status: 'succeeded' })).toBe(false)
  })

  it('flags row failures, which a succeeded job may still carry', () => {
    expect(hasRowFailures({ failed_rows: 0 })).toBe(false)
    expect(hasRowFailures({ failed_rows: 3 })).toBe(true)
  })
})

describe('progress reporting', () => {
  it('shows a fraction when the total is known', () => {
    expect(progressLabel({ total_rows: 1000, processed_rows: 250 })).toBe('250 / 1,000 rows')
    expect(progressPercent({ total_rows: 1000, processed_rows: 250 })).toBe(25)
  })

  // A file input's row count is unknown until the worker has read it, so the
  // server reports total_rows = 0. A percentage would sit at 0% for the whole
  // run and read as "stuck" rather than "unknown".
  it('shows a running count and no percentage when the total is not yet known', () => {
    expect(progressLabel({ total_rows: 0, processed_rows: 4200 })).toBe('4,200 rows')
    expect(progressPercent({ total_rows: 0, processed_rows: 4200 })).toBeNull()
  })

  it('clamps percentage at 100', () => {
    expect(progressPercent({ total_rows: 10, processed_rows: 12 })).toBe(100)
  })
})

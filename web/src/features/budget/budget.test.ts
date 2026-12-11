import { describe, expect, it } from 'vitest'
import { formatTokens, formatUSD, progressBarColor, spendPercent } from './budget'

describe('formatters', () => {
  it('formats USD and tokens; dashes on absent', () => {
    expect(formatUSD(1.2345)).toBe('$1.2345')
    expect(formatUSD(null)).toBe('—')
    expect(formatUSD(undefined)).toBe('—')
    expect(formatTokens(1000)).toBe('1,000')
    expect(formatTokens(undefined)).toBe('—')
  })
})

describe('spendPercent', () => {
  it('is undefined without a USD limit', () => {
    expect(spendPercent(10, undefined)).toBeUndefined()
    expect(spendPercent(10, null)).toBeUndefined()
    expect(spendPercent(10, 0)).toBeUndefined()
  })
  it('clamps to 100', () => {
    expect(spendPercent(5, 10)).toBe(50)
    expect(spendPercent(20, 10)).toBe(100)
  })
})

describe('progressBarColor', () => {
  it('is amber at 80%, red at 100%, primary below', () => {
    expect(progressBarColor(50)).toBe('bg-primary')
    expect(progressBarColor(80)).toBe('bg-warning-bg0')
    expect(progressBarColor(100)).toBe('bg-danger-bg0')
    expect(progressBarColor(undefined)).toBe('bg-primary')
  })
})

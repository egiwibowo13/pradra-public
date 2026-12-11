import { describe, expect, it } from 'vitest'
import {
  formatScore,
  GENERATIVE_TYPES,
  headlineScore,
  isEmbeddingType,
  isExtractionType,
  isGenerativeType,
  metricValue,
  providerNeedsKey,
} from './generative'

describe('isGenerativeType', () => {
  it('accepts the four generative types', () => {
    for (const t of GENERATIVE_TYPES) expect(isGenerativeType(t)).toBe(true)
  })
  it('rejects classic ML types and undefined', () => {
    expect(isGenerativeType('classification')).toBe(false)
    expect(isGenerativeType('regression')).toBe(false)
    expect(isGenerativeType(undefined)).toBe(false)
  })
})

describe('type predicates', () => {
  it('detects embedding and extraction', () => {
    expect(isEmbeddingType('embedding')).toBe(true)
    expect(isEmbeddingType('summarization')).toBe(false)
    expect(isExtractionType('extraction')).toBe(true)
    expect(isExtractionType('embedding')).toBe(false)
  })
})

describe('providerNeedsKey', () => {
  it('requires a key for closed providers, not self-hosted', () => {
    expect(providerNeedsKey('anthropic')).toBe(true)
    expect(providerNeedsKey('openai')).toBe(true)
    expect(providerNeedsKey('selfhosted')).toBe(false)
  })
})

describe('metric readers', () => {
  it('reads a numeric metric, ignores non-numeric', () => {
    const report = { golden_set_score: 0.82, note: 'x' }
    expect(headlineScore(report)).toBe(0.82)
    expect(metricValue(report, 'note')).toBeUndefined()
    expect(metricValue(report, 'missing')).toBeUndefined()
    expect(headlineScore(undefined)).toBeUndefined()
  })
})

describe('formatters', () => {
  it('formats scores; dash on absent', () => {
    expect(formatScore(0.5)).toBe('0.500')
    expect(formatScore(undefined)).toBe('—')
  })
})

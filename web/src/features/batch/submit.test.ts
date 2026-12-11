import { describe, expect, it } from 'vitest'
import { MAX_INLINE_ROWS, hasAcceptedExtension, parseInlineRows } from './submit'

describe('parseInlineRows', () => {
  it('accepts a JSON array of records', () => {
    const result = parseInlineRows('[{ "age": 30 }, { "age": 41 }]')
    expect(result).toEqual({ ok: true, rows: [{ age: 30 }, { age: 41 }] })
  })

  it('rejects empty input', () => {
    expect(parseInlineRows('   ')).toEqual({
      ok: false,
      error: 'Paste a JSON array of input records.',
    })
  })

  it('rejects invalid JSON', () => {
    expect(parseInlineRows('{ nope')).toEqual({ ok: false, error: 'Not valid JSON.' })
  })

  it('rejects a bare object, which the contract validator would reject row by row', () => {
    const result = parseInlineRows('{ "age": 30 }')
    expect(result.ok).toBe(false)
    expect(result.ok === false && result.error).toMatch(/array of records/)
  })

  it('rejects an empty array', () => {
    const result = parseInlineRows('[]')
    expect(result.ok).toBe(false)
    expect(result.ok === false && result.error).toMatch(/at least one record/)
  })

  it('names the offending record when one is not an object', () => {
    const result = parseInlineRows('[{ "age": 30 }, 7]')
    expect(result.ok).toBe(false)
    expect(result.ok === false && result.error).toBe('Record 2 is not an object.')
  })

  // The server caps inline input at 10k rows. Catching it here means a large
  // paste is refused instantly, with a message pointing at the file mode,
  // instead of after uploading the whole body for a 422.
  it('rejects more rows than the inline limit and points at the file upload', () => {
    const rows = JSON.stringify(Array.from({ length: MAX_INLINE_ROWS + 1 }, () => ({ age: 1 })))
    const result = parseInlineRows(rows)
    expect(result.ok).toBe(false)
    expect(result.ok === false && result.error).toMatch(/exceeds the inline limit/)
    expect(result.ok === false && result.error).toMatch(/\.csv or \.jsonl/)
  })

  it('accepts exactly the inline limit', () => {
    const rows = JSON.stringify(Array.from({ length: MAX_INLINE_ROWS }, () => ({ age: 1 })))
    expect(parseInlineRows(rows).ok).toBe(true)
  })
})

describe('hasAcceptedExtension', () => {
  it('accepts .csv and .jsonl, case-insensitively', () => {
    expect(hasAcceptedExtension('scores.csv')).toBe(true)
    expect(hasAcceptedExtension('SCORES.CSV')).toBe(true)
    expect(hasAcceptedExtension('rows.jsonl')).toBe(true)
  })

  it('rejects anything else', () => {
    expect(hasAcceptedExtension('scores.parquet')).toBe(false)
    expect(hasAcceptedExtension('scores')).toBe(false)
  })
})

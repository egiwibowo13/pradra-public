import { describe, expect, it } from 'vitest'
import { availableActions, countTotal } from './platformAdmin'

describe('availableActions', () => {
  it('offers suspend/deactivate for an active user', () => {
    expect(availableActions('active')).toEqual(['suspend', 'deactivate'])
  })
  it('offers only reactivate for a blocked user', () => {
    expect(availableActions('suspended')).toEqual(['reactivate'])
    expect(availableActions('deactivated')).toEqual(['reactivate'])
  })
})

describe('countTotal', () => {
  it('sums a status→count map', () => {
    expect(countTotal({ active: 3, suspended: 1, deactivated: 2 })).toBe(6)
  })
  it('is zero for an empty map', () => {
    expect(countTotal({})).toBe(0)
  })
})

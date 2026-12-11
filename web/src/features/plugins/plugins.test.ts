import { describe, expect, it } from 'vitest'
import {
  canEnable,
  canValidate,
  currentInterface,
  digestShort,
  pluginTransitions,
} from './plugins'

describe('canValidate / canEnable', () => {
  it('validates only from submitted', () => {
    expect(canValidate('submitted')).toBe(true)
    expect(canValidate('validated')).toBe(false)
    expect(canValidate('enabled')).toBe(false)
  })
  it('enables only from validated', () => {
    expect(canEnable('validated')).toBe(true)
    expect(canEnable('submitted')).toBe(false)
    expect(canEnable('enabled')).toBe(false)
  })
})

describe('pluginTransitions', () => {
  it('offers deprecate/disable from enabled', () => {
    expect(pluginTransitions('enabled')).toEqual(['deprecated', 'disabled'])
  })
  it('offers re-enable/disable from deprecated', () => {
    expect(pluginTransitions('deprecated')).toEqual(['enabled', 'disabled'])
  })
  it('offers nothing from disabled (re-enable goes through re-validation)', () => {
    expect(pluginTransitions('disabled')).toEqual([])
  })
})

describe('currentInterface', () => {
  it('derives the current interface per type', () => {
    expect(currentInterface('algorithm')).toBe('algorithm/v1')
    expect(currentInterface('connector')).toBe('connector/v1')
  })
})

describe('digestShort', () => {
  it('truncates a sha256 digest', () => {
    expect(digestShort('sha256:0123456789abcdef0123')).toBe('sha256:0123456789ab…')
  })
  it('leaves a short value untouched', () => {
    expect(digestShort('sha256:abc')).toBe('sha256:abc')
  })
})

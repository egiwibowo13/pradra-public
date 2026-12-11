import { describe, expect, it } from 'vitest'
import { PAYLOAD_FIELDS, SECRET_TYPES, TYPE_LABELS, hintSummary, type Secret } from './secrets'

function secret(hint: Record<string, string>): Secret {
  return {
    id: 's1',
    org_id: 'o1',
    name: 'test',
    type: 'llm_api_key',
    hint,
    created_at: '',
    updated_at: '',
  }
}

describe('secrets helpers', () => {
  it('labels every type', () => {
    for (const t of SECRET_TYPES) {
      expect(TYPE_LABELS[t]).toBeTruthy()
    }
  })

  it('defines required payload fields per type, matching the backend vocabulary', () => {
    expect(PAYLOAD_FIELDS.llm_api_key.map((f) => f.key)).toEqual(['api_key'])
    expect(PAYLOAD_FIELDS.db_credential.map((f) => f.key)).toEqual(['username', 'password'])
    expect(PAYLOAD_FIELDS.s3_credential.map((f) => f.key)).toEqual(['access_key', 'secret_key'])
    expect(PAYLOAD_FIELDS.opaque.map((f) => f.key)).toEqual(['value'])
  })

  it('marks only the secret-material fields as password-masked', () => {
    expect(PAYLOAD_FIELDS.db_credential.find((f) => f.key === 'username')?.secret).toBe(false)
    expect(PAYLOAD_FIELDS.db_credential.find((f) => f.key === 'password')?.secret).toBe(true)
  })

  it('renders last4 hints directly', () => {
    expect(hintSummary(secret({ last4: '****1234' }))).toBe('****1234')
  })

  it('renders named hints as key: value', () => {
    expect(hintSummary(secret({ username: 'svc' }))).toBe('username: svc')
  })

  it('joins multiple hint fields', () => {
    expect(hintSummary(secret({ access_key: 'AKIA123', last4: '****xyz9' }))).toBe(
      'access_key: AKIA123 · ****xyz9',
    )
  })

  it('falls back to an em dash when there is no hint', () => {
    expect(hintSummary(secret({}))).toBe('—')
  })
})

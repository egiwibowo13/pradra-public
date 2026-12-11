import { describe, expect, it } from 'vitest'
import {
  DEFAULT_FORM,
  formatInterval,
  fromSeconds,
  hasSyncInFlight,
  isSyncTerminal,
  isValidSqlIdentifier,
  syncPollInterval,
  toFormValues,
  toRequestBody,
  toSeconds,
  validateForm,
  type Connector,
  type ConnectorForm,
  type ConnectorSync,
} from './connector'

function sqlForm(over: Partial<ConnectorForm> = {}): ConnectorForm {
  return {
    ...DEFAULT_FORM,
    name: 'prod-db',
    type: 'postgres',
    host: 'db.internal',
    port: '5432',
    database: 'sales',
    table: 'customers',
    ...over,
  }
}

function s3Form(over: Partial<ConnectorForm> = {}): ConnectorForm {
  return {
    ...DEFAULT_FORM,
    name: 'export-bucket',
    type: 's3',
    endpoint: 's3.amazonaws.com',
    bucket: 'exports',
    object_key: 'customers.csv',
    ...over,
  }
}

describe('duration conversion (trap #3)', () => {
  it('sends "7 days" as 604800 seconds', () => {
    expect(toSeconds(7, 'days')).toBe(604800)
  })

  it('reads back the coarsest unit that divides evenly', () => {
    expect(fromSeconds(604800)).toEqual({ value: 7, unit: 'days' })
    expect(fromSeconds(3600)).toEqual({ value: 1, unit: 'hours' })
    expect(fromSeconds(7200)).toEqual({ value: 2, unit: 'hours' })
  })

  it('formats a human interval and singularizes 1', () => {
    expect(formatInterval(604800)).toBe('Every 7 days')
    expect(formatInterval(86400)).toBe('Every 1 day')
    expect(formatInterval(null)).toBe('—')
  })
})

describe('sync polling (trap #4)', () => {
  it('treats only succeeded/failed as terminal', () => {
    expect(isSyncTerminal('pending')).toBe(false)
    expect(isSyncTerminal('running')).toBe(false)
    expect(isSyncTerminal('succeeded')).toBe(true)
    expect(isSyncTerminal('failed')).toBe(true)
  })

  it('stops polling at a terminal status', () => {
    expect(syncPollInterval('running')).toBe(3000)
    expect(syncPollInterval('pending')).toBe(3000)
    expect(syncPollInterval('succeeded')).toBe(false)
    expect(syncPollInterval('failed')).toBe(false)
    expect(syncPollInterval(undefined)).toBe(false)
  })

  it('reports an in-flight sync (drives the 409-avoiding button disable, trap #6)', () => {
    const sync = (status: ConnectorSync['status']): ConnectorSync => ({
      id: 's1',
      connector_id: 'c1',
      workspace_id: 'w1',
      trigger: 'manual',
      status,
      row_count: 0,
      created_at: '2026-07-10T00:00:00Z',
      updated_at: '2026-07-10T00:00:00Z',
    })
    expect(hasSyncInFlight(undefined)).toBe(false)
    expect(hasSyncInFlight(sync('running'))).toBe(true)
    expect(hasSyncInFlight(sync('succeeded'))).toBe(false)
  })
})

describe('SQL identifier guard (trap #10)', () => {
  it('accepts [A-Za-z0-9_] and rejects the rest', () => {
    expect(isValidSqlIdentifier('customers')).toBe(true)
    expect(isValidSqlIdentifier('my_table_2')).toBe(true)
    expect(isValidSqlIdentifier('public.customers')).toBe(false)
    expect(isValidSqlIdentifier('drop; --')).toBe(false)
    expect(isValidSqlIdentifier('')).toBe(false)
  })
})

describe('validateForm', () => {
  it('requires a source table or a query for SQL connectors', () => {
    expect(validateForm(sqlForm({ table: '', query: '' })).table).toBeTruthy()
    expect(validateForm(sqlForm({ table: '', query: 'SELECT 1' })).table).toBeUndefined()
  })

  it('rejects a non-identifier table but frees raw query', () => {
    expect(validateForm(sqlForm({ table: 'a.b' })).table).toBeTruthy()
    expect(validateForm(sqlForm({ table: '', query: 'SELECT * FROM a.b' })).table).toBeUndefined()
  })

  it('requires bucket + object key for S3', () => {
    expect(validateForm(s3Form({ bucket: '' })).bucket).toBeTruthy()
    expect(validateForm(s3Form({ object_key: '' })).object_key).toBeTruthy()
    expect(Object.keys(validateForm(s3Form()))).toHaveLength(0)
  })

  it('requires an interval when the schedule is armed', () => {
    expect(validateForm(sqlForm({ enabled: true, interval_value: 0 })).interval_value).toBeTruthy()
    expect(
      validateForm(sqlForm({ enabled: true, interval_value: 7, interval_unit: 'days' }))
        .interval_value,
    ).toBeUndefined()
  })
})

describe('toRequestBody', () => {
  it('sends only SQL config fields for a SQL connector (trap #2)', () => {
    const body = toRequestBody(sqlForm(), 'ws-1')
    expect(body.config).toMatchObject({ host: 'db.internal', port: 5432, database: 'sales', table: 'customers' })
    expect(body.config.endpoint).toBeUndefined()
    expect(body.config.bucket).toBeUndefined()
  })

  it('sends a query instead of a table when one is given', () => {
    const body = toRequestBody(sqlForm({ query: 'SELECT * FROM v' }), 'ws-1')
    expect(body.config.query).toBe('SELECT * FROM v')
    expect(body.config.table).toBeUndefined()
  })

  it('sends only S3 config fields for an S3 connector', () => {
    const body = toRequestBody(s3Form(), 'ws-1')
    expect(body.config).toMatchObject({ endpoint: 's3.amazonaws.com', bucket: 'exports', object_key: 'customers.csv' })
    expect(body.config.host).toBeUndefined()
  })

  it('omits secret_id entirely when nothing was picked (trap #1)', () => {
    expect(toRequestBody(sqlForm(), 'ws-1').secret_id).toBeUndefined()
  })

  it('sends secret_id when the operator picked one', () => {
    const body = toRequestBody(sqlForm({ secret_id: 'sec-1' }), 'ws-1')
    expect(body.secret_id).toBe('sec-1')
  })

  it('omits schema_mapping when every row is blank (trap #9)', () => {
    const body = toRequestBody(sqlForm({ mapping: [{ source: '', target: 'x' }] }), 'ws-1')
    expect(body.schema_mapping).toBeUndefined()
  })

  it('builds schema_mapping from non-blank rows', () => {
    const body = toRequestBody(sqlForm({ mapping: [{ source: 'cust_id', target: 'id' }] }), 'ws-1')
    expect(body.schema_mapping).toEqual({ cust_id: 'id' })
  })

  it('sends schedule_interval_seconds only when enabled', () => {
    expect(toRequestBody(sqlForm({ enabled: false }), 'ws-1').schedule_interval_seconds).toBeUndefined()
    expect(
      toRequestBody(sqlForm({ enabled: true, interval_value: 7, interval_unit: 'days' }), 'ws-1')
        .schedule_interval_seconds,
    ).toBe(604800)
  })
})

describe('toFormValues (edit round-trip)', () => {
  const connector: Connector = {
    id: 'c1',
    workspace_id: 'w1',
    name: 'prod-db',
    type: 'postgres',
    config: { host: 'db', port: 5432, database: 'sales', schema: 'public', table: 't' },
    has_secret: true,
    dataset_name: 'sales-data',
    enabled: true,
    schedule_interval_seconds: 604800,
    status: 'active',
    created_at: '2026-07-01T00:00:00Z',
    updated_at: '2026-07-01T00:00:00Z',
  }

  it('seeds config + schedule but never a secret (write-only)', () => {
    const form = toFormValues(connector)
    expect(form.host).toBe('db')
    expect(form.interval_value).toBe(7)
    expect(form.interval_unit).toBe('days')
  })

  it('preselects secret_id (a reference, not secret material) on edit', () => {
    const form = toFormValues({ ...connector, secret_id: 'sec-1' })
    expect(form.secret_id).toBe('sec-1')
  })

  it('leaves secret_id blank when the connector has none', () => {
    const form = toFormValues(connector)
    expect(form.secret_id).toBe('')
  })
})

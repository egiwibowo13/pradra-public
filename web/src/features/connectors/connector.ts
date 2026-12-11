import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'

export type Connector = components['schemas']['Connector']
export type ConnectorRequest = components['schemas']['ConnectorRequest']
export type ConnectorType = components['schemas']['ConnectorType']
export type ConnectorSourceConfig = components['schemas']['ConnectorSourceConfig']
export type ConnectorCredential = components['schemas']['ConnectorCredential']
export type ConnectorSync = components['schemas']['ConnectorSync']
export type ConnectorSyncStatus = components['schemas']['ConnectorSyncStatus']

export const CONNECTOR_TYPES: ConnectorType[] = ['postgres', 'mysql', 's3']

export function isSqlType(type: ConnectorType): boolean {
  return type === 'postgres' || type === 'mysql'
}

export const TYPE_LABELS: Record<ConnectorType, string> = {
  postgres: 'PostgreSQL',
  mysql: 'MySQL',
  s3: 'S3 / object storage',
  plugin: 'Plugin',
}

// --- Sync polling (identical shape to batch P-110 / retraining P-112) ---------

const SYNC_TERMINAL: ReadonlySet<ConnectorSyncStatus> = new Set<ConnectorSyncStatus>([
  'succeeded',
  'failed',
])

export function isSyncTerminal(status: ConnectorSyncStatus): boolean {
  return SYNC_TERMINAL.has(status)
}

/** Poll while a sync is still moving; stop once it reaches a terminal state. */
export function syncPollInterval(status: ConnectorSyncStatus | undefined): number | false {
  if (!status || isSyncTerminal(status)) return false
  return 3000
}

/**
 * True while a sync is known to be in flight. A second "Sync now" during a
 * running sync is refused 409 by the backend (one in-flight per connector), so
 * the button is disabled rather than silently queued.
 */
export function hasSyncInFlight(latest: ConnectorSync | undefined): boolean {
  return !!latest && !isSyncTerminal(latest.status)
}

// --- Duration: the API speaks seconds, humans think hours/days (trap #3) ------

export const HOUR = 3600
export const DAY = 86400

export type DurationUnit = 'hours' | 'days'

export function toSeconds(value: number, unit: DurationUnit): number {
  return unit === 'days' ? value * DAY : value * HOUR
}

/** Picks the coarsest unit that divides evenly, so 604800 reads as "7 days". */
export function fromSeconds(seconds: number): { value: number; unit: DurationUnit } {
  if (seconds % DAY === 0) return { value: seconds / DAY, unit: 'days' }
  return { value: Math.round(seconds / HOUR), unit: 'hours' }
}

export function formatInterval(seconds: number | null | undefined): string {
  if (!seconds || seconds <= 0) return '—'
  const { value, unit } = fromSeconds(seconds)
  const label = value === 1 ? unit.slice(0, -1) : unit
  return `Every ${value} ${label}`
}

// --- SQL identifier guard (trap #10) ------------------------------------------

// The backend validates schema/table against [A-Za-z0-9_] when saving; mirror
// it here so the operator gets a fast message before the 422. Raw `query` is
// deliberately left free — it runs with the connector's own credentials.
const SQL_IDENT = /^[A-Za-z0-9_]+$/

export function isValidSqlIdentifier(value: string): boolean {
  return SQL_IDENT.test(value)
}

// --- Form model ---------------------------------------------------------------

export interface ConnectorForm {
  name: string
  description: string
  type: ConnectorType
  // SQL config
  host: string
  port: string
  database: string
  sslmode: string
  schema: string
  table: string
  query: string
  // S3 config
  endpoint: string
  region: string
  bucket: string
  object_key: string
  use_ssl: boolean
  // Credential: a reference into the central secret store (P-148). Blank =
  // keep the connector's currently stored credential (inline or store-backed).
  secret_id: string
  // Optional source-column → dataset-column rename
  mapping: { source: string; target: string }[]
  dataset_name: string
  enabled: boolean
  interval_value: number
  interval_unit: DurationUnit
}

export const DEFAULT_FORM: ConnectorForm = {
  name: '',
  description: '',
  type: 'postgres',
  host: '',
  port: '',
  database: '',
  sslmode: '',
  schema: '',
  table: '',
  query: '',
  endpoint: '',
  region: '',
  bucket: '',
  object_key: '',
  use_ssl: true,
  secret_id: '',
  mapping: [],
  dataset_name: '',
  enabled: false,
  interval_value: 1,
  interval_unit: 'days',
}

/** Seeds the edit form from a connector. secret_id is a reference, not secret
 *  material, so it round-trips and the picker preselects the current secret;
 *  a blank pick on save means "keep whatever credential is currently stored"
 *  (trap #1) rather than clearing it. */
export function toFormValues(c: Connector): ConnectorForm {
  const cfg = c.config ?? {}
  const schedule = c.schedule_interval_seconds
    ? fromSeconds(c.schedule_interval_seconds)
    : { value: DEFAULT_FORM.interval_value, unit: DEFAULT_FORM.interval_unit }
  return {
    ...DEFAULT_FORM,
    name: c.name,
    description: c.description ?? '',
    type: c.type,
    host: cfg.host ?? '',
    port: cfg.port != null ? String(cfg.port) : '',
    database: cfg.database ?? '',
    sslmode: cfg.sslmode ?? '',
    schema: cfg.schema ?? '',
    table: cfg.table ?? '',
    query: cfg.query ?? '',
    endpoint: cfg.endpoint ?? '',
    region: cfg.region ?? '',
    bucket: cfg.bucket ?? '',
    object_key: cfg.object_key ?? '',
    use_ssl: cfg.use_ssl ?? true,
    secret_id: c.secret_id ?? '',
    mapping: Object.entries(c.schema_mapping ?? {}).map(([source, target]) => ({ source, target })),
    dataset_name: c.dataset_name ?? '',
    enabled: c.enabled,
    interval_value: schedule.value,
    interval_unit: schedule.unit,
  }
}

export type FormErrors = Partial<Record<string, string>>

export function validateForm(form: ConnectorForm): FormErrors {
  const e: FormErrors = {}
  if (!form.name.trim()) e.name = 'Name is required.'

  if (isSqlType(form.type)) {
    if (!form.host.trim()) e.host = 'Host is required.'
    if (!form.database.trim()) e.database = 'Database is required.'
    if (form.port.trim() && !/^\d+$/.test(form.port.trim())) e.port = 'Port must be a number.'
    if (form.schema.trim() && !isValidSqlIdentifier(form.schema.trim())) {
      e.schema = 'Only letters, digits and underscore are allowed.'
    }
    if (!form.query.trim() && !form.table.trim()) {
      e.table = 'Provide a table name, or a SQL query below.'
    } else if (form.table.trim() && !isValidSqlIdentifier(form.table.trim())) {
      e.table = 'Only letters, digits and underscore are allowed. Use the query field for raw SQL.'
    }
  } else {
    if (!form.endpoint.trim()) e.endpoint = 'Endpoint is required.'
    if (!form.bucket.trim()) e.bucket = 'Bucket is required.'
    if (!form.object_key.trim()) e.object_key = 'Object key is required.'
  }

  if (form.enabled && !(form.interval_value > 0)) {
    e.interval_value = 'Set an interval for the schedule.'
  }
  return e
}

// Only the fields relevant to the type are sent: the union config holds both
// shapes but the backend rejects an S3 field on a SQL connector and vice versa
// (trap #2).
function buildConfig(form: ConnectorForm): ConnectorSourceConfig {
  if (isSqlType(form.type)) {
    const cfg: ConnectorSourceConfig = { host: form.host.trim(), database: form.database.trim() }
    if (form.port.trim()) cfg.port = Number(form.port.trim())
    if (form.sslmode.trim()) cfg.sslmode = form.sslmode.trim()
    if (form.schema.trim()) cfg.schema = form.schema.trim()
    // A raw query replaces "SELECT * FROM table"; send one or the other.
    if (form.query.trim()) cfg.query = form.query
    else if (form.table.trim()) cfg.table = form.table.trim()
    return cfg
  }
  const cfg: ConnectorSourceConfig = {
    endpoint: form.endpoint.trim(),
    bucket: form.bucket.trim(),
    object_key: form.object_key.trim(),
    use_ssl: form.use_ssl,
  }
  if (form.region.trim()) cfg.region = form.region.trim()
  return cfg
}

// Empty map = passthrough; send nothing rather than `{}` (trap #9). Rows with a
// blank source are dropped.
function buildMapping(
  rows: { source: string; target: string }[],
): Record<string, string> | undefined {
  const map: Record<string, string> = {}
  for (const { source, target } of rows) {
    const s = source.trim()
    if (s) map[s] = target.trim()
  }
  return Object.keys(map).length > 0 ? map : undefined
}

export function toRequestBody(form: ConnectorForm, workspaceId: string): ConnectorRequest {
  const body: ConnectorRequest = {
    workspace_id: workspaceId,
    name: form.name.trim(),
    type: form.type,
    config: buildConfig(form),
    enabled: form.enabled,
  }
  if (form.description.trim()) body.description = form.description.trim()
  if (form.dataset_name.trim()) body.dataset_name = form.dataset_name.trim()
  // A blank pick means "keep whatever credential is currently stored" (trap
  // #1) — only send secret_id when the operator actually picked one.
  if (form.secret_id) body.secret_id = form.secret_id
  const mapping = buildMapping(form.mapping)
  if (mapping) body.schema_mapping = mapping
  // schedule_interval_seconds is only meaningful with an armed schedule; the
  // server stores NULL otherwise.
  if (form.enabled) {
    body.schedule_interval_seconds = toSeconds(form.interval_value, form.interval_unit)
  }
  return body
}

// --- API calls ----------------------------------------------------------------

export async function fetchConnector(id: string): Promise<Connector> {
  const { data, error } = await api.GET('/api/v1/connectors/{id}', {
    params: { path: { id } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load connector'))
  return data.data
}

export async function syncConnector(id: string): Promise<ConnectorSync> {
  const { data, error } = await api.POST('/api/v1/connectors/{id}/sync', {
    params: { path: { id } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to start sync'))
  return data.data
}

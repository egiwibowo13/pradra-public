// Typed views over the dataset `statistics` and `validation` jsonb blobs.
// The API schema exposes them as free-form objects; the shapes below mirror
// internal/modules/dataset/profiler.go (DatasetStats / ValidationReport).

export interface ValueCount {
  value: string
  count: number
}

export interface ColumnStats {
  name: string
  type: string
  count: number
  missing_count: number
  missing_ratio: number
  distinct_count: number
  min?: number
  max?: number
  mean?: number
  std?: number
  top_values?: ValueCount[]
  sample_values?: string[]
}

export interface DatasetStats {
  row_count: number
  column_count: number
  duplicate_row_count: number
  duplicate_ratio: number
  columns: ColumnStats[]
}

export interface ValidationIssue {
  check: string
  column?: string
  row?: number
  message: string
}

export interface ValidationReport {
  passed: boolean
  issues: ValidationIssue[] | null
}

export function parseStats(raw: Record<string, unknown> | undefined): DatasetStats | null {
  if (!raw || !Array.isArray(raw.columns)) return null
  return raw as unknown as DatasetStats
}

export function parseValidation(raw: Record<string, unknown> | undefined): ValidationReport | null {
  if (!raw || typeof raw.passed !== 'boolean') return null
  return raw as unknown as ValidationReport
}

export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / (1024 * 1024)).toFixed(1)} MB`
}

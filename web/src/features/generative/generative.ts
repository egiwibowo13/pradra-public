import type { components } from '../../api/schema'

export type CapabilityType = components['schemas']['CapabilityType']
export type PromptVersion = components['schemas']['PromptVersion']
export type PromptCreate = components['schemas']['PromptCreate']
export type PromptDiff = components['schemas']['PromptDiff']
export type PromptPreview = components['schemas']['PromptPreview']
export type GoldenSet = components['schemas']['GoldenSet']
export type GoldenSetCreate = components['schemas']['GoldenSetCreate']
export type EvalConfig = components['schemas']['EvalConfig']
export type EvalConfigUpsert = components['schemas']['EvalConfigUpsert']
export type ContentFilter = components['schemas']['ContentFilter']
export type GenerativeEvalRun = components['schemas']['GenerativeEvalRunModel']
export type ModelAdapter = components['schemas']['ModelAdapter']
export type ModelAdapterUpsert = components['schemas']['ModelAdapterUpsert']
export type ModelAdapterProvider = components['schemas']['ModelAdapterProvider']
export type ModelPin = components['schemas']['ModelPin']

// The four generative capability types (P-141). A generative capability is
// served by an LLM adapter + prompt, not a trained model artifact — so it gets
// the generative authoring UI (adapter/prompt/playground/eval/budget) instead of
// the training/retraining UI.
export const GENERATIVE_TYPES: CapabilityType[] = [
  'text_generation',
  'summarization',
  'extraction',
  'embedding',
]

// Human-readable labels for the generative capability types.
export const GENERATIVE_TYPE_LABELS: Record<string, string> = {
  text_generation: 'Text generation',
  summarization: 'Summarization',
  extraction: 'Extraction',
  embedding: 'Embedding',
}

export function isGenerativeType(type: string | undefined): type is CapabilityType {
  return !!type && (GENERATIVE_TYPES as string[]).includes(type)
}

export function isEmbeddingType(type: string | undefined): boolean {
  return type === 'embedding'
}

export function isExtractionType(type: string | undefined): boolean {
  return type === 'extraction'
}

export const PROVIDERS: ModelAdapterProvider[] = ['anthropic', 'openai', 'selfhosted']

// A self-hosted provider may serve without a key; the closed providers need one.
export function providerNeedsKey(p: ModelAdapterProvider | undefined): boolean {
  return p === 'anthropic' || p === 'openai'
}

// The report is a free-form metrics bag; these are the named metrics P-142
// writes. headlineScore is the gate's primary signal.
export function headlineScore(report: Record<string, unknown> | undefined): number | undefined {
  return metricValue(report, 'golden_set_score')
}

export function metricValue(
  report: Record<string, unknown> | undefined,
  key: string,
): number | undefined {
  const v = report?.[key]
  return typeof v === 'number' ? v : undefined
}

// The named numeric metrics, in display order, that a run's report may carry.
// A run reports the subset relevant to its capability kind.
export const METRIC_KEYS: { key: string; label: string }[] = [
  { key: 'golden_set_score', label: 'Golden set score' },
  { key: 'structural_valid_rate', label: 'Structural valid rate' },
  { key: 'field_match_rate', label: 'Field match rate' },
  { key: 'exact_match_rate', label: 'Exact match rate' },
  { key: 'similarity_score', label: 'Similarity score' },
  { key: 'safety_flag_rate', label: 'Safety flag rate' },
  { key: 'judge_score', label: 'Judge score' },
]

export function formatScore(v: number | undefined): string {
  if (v === undefined) return '—'
  return v.toFixed(3)
}


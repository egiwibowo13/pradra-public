import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'

// Onboarding first-run state + the Getting Started checklist model (P-018).
// State lives server-side (GET/PUT /me/onboarding) so progress is consistent
// across devices, not per-browser localStorage. The user picks ONE sample
// template on first login; the server seeds it and records the created resource
// ids under state.template so the checklist can deep-link them.

export type OnboardingState = components['schemas']['OnboardingState']
export type OnboardingTemplateRef = components['schemas']['OnboardingTemplateRef']

// TemplateKey is the stable identifier the picker sends. Mirrors the backend
// onboarding.Key* constants.
export type TemplateKey = 'customer_intelligence' | 'asset_intelligence' | 'retail_intelligence'

// TemplateOption describes one card in the first-run picker (WelcomeDialog).
export interface TemplateOption {
  key: TemplateKey
  title: string
  tagline: string
  capabilityType: 'classification' | 'regression'
  learn: string
}

// The three sample templates offered on first login. Copy is business-first,
// matching the backend template definitions.
export const ONBOARDING_TEMPLATES: TemplateOption[] = [
  {
    key: 'customer_intelligence',
    title: 'Customer Intelligence',
    tagline: 'Predict which subscribers are about to churn so the team can reach out first.',
    capabilityType: 'classification',
    learn: 'Reduce customer churn',
  },
  {
    key: 'asset_intelligence',
    title: 'Asset Intelligence',
    tagline: 'Flag machines likely to fail within 30 days and prevent unplanned downtime.',
    capabilityType: 'classification',
    learn: 'Predictive maintenance',
  },
  {
    key: 'retail_intelligence',
    title: 'Retail Intelligence',
    tagline: 'Estimate weekly units sold per product to plan stock with confidence.',
    capabilityType: 'regression',
    learn: 'Demand planning',
  },
]

export interface OnboardingStep {
  id: string
  title: string
  detail: string
  route: string
  docsHref: string
  // auto steps complete themselves from live workspace signals; manual steps
  // are marked complete when the user visits them (persisted under steps.{id}).
  auto: boolean
}

// chosenTemplate returns the seeded-template record once the user has picked one.
export function chosenTemplate(state: OnboardingState): OnboardingTemplateRef | undefined {
  const t = (state as { template?: OnboardingTemplateRef }).template
  return t && t.solution_id ? t : undefined
}

// buildSteps returns the 8-step guided tour. When a template has been seeded,
// steps 1–4 deep-link straight at the seeded solution / capability / dataset /
// feature set; steps 5–8 point at the workflow list pages and auto-complete
// from live counts. Without a template the resource steps fall back to the list
// pages (the sample badge guides the user to the right row).
export function buildSteps(tpl?: OnboardingTemplateRef): OnboardingStep[] {
  const solution = tpl?.solution_id
  const capability = tpl?.capability_id
  const dataset = tpl?.dataset_id
  const featureSet = tpl?.feature_set_id

  const solutionRoute = solution ? `/solutions/${solution}` : '/solutions'
  const capabilityRoute =
    solution && capability ? `/solutions/${solution}/capabilities/${capability}` : '/solutions'
  const datasetRoute = dataset ? `/datasets/${dataset}` : '/datasets'
  const featureSetRoute =
    dataset && featureSet ? `/datasets/${dataset}/feature-sets/${featureSet}` : '/datasets'

  return [
    {
      id: '1',
      title: 'Explore your sample solution',
      detail: 'See how a business problem is captured as an AI Solution.',
      route: solutionRoute,
      docsHref: '/docs',
      auto: false,
    },
    {
      id: '2',
      title: 'Understand the capability contract',
      detail: 'Review the capability’s input/output contract and its acceptance criteria.',
      route: capabilityRoute,
      docsHref: '/docs',
      auto: false,
    },
    {
      id: '3',
      title: 'Inspect the dataset',
      detail: 'Open the sample dataset and read its validation stats.',
      route: datasetRoute,
      docsHref: '/docs',
      auto: false,
    },
    {
      id: '4',
      title: 'See the feature set',
      detail: 'View the feature set, including the derived days_since features.',
      route: featureSetRoute,
      docsHref: '/docs',
      auto: false,
    },
    {
      id: '5',
      title: 'Run your first training',
      detail: 'Train the model with the LightGBM default — one click from the capability.',
      route: '/training',
      docsHref: '/docs',
      auto: true,
    },
    {
      id: '6',
      title: 'Read the evaluation report',
      detail: 'Open the finished experiment and review its evaluation metrics.',
      route: '/training',
      docsHref: '/docs',
      auto: false,
    },
    {
      id: '7',
      title: 'Publish through the registry',
      detail: 'Promote the model — the acceptance gate checks it before it can go live.',
      route: '/models',
      docsHref: '/docs',
      auto: true,
    },
    {
      id: '8',
      title: 'Deploy and predict',
      detail: 'Deploy the published model and send it a first prediction.',
      route: '/deployments',
      docsHref: '/docs',
      auto: true,
    },
  ]
}

// OnboardingSignals are the cheap live counts that auto-complete steps 5/7/8.
export interface OnboardingSignals {
  trainingRuns: number
  models: number
  deployments: number
}

// autoDone maps an auto step to its live signal.
export function autoDone(id: string, s: OnboardingSignals): boolean {
  switch (id) {
    case '5':
      return s.trainingRuns > 0
    case '7':
      return s.models > 0
    case '8':
      return s.deployments > 0
    default:
      return false
  }
}

function visitedSteps(state: OnboardingState): Record<string, boolean> {
  const steps = (state as { steps?: Record<string, boolean> }).steps
  return steps ?? {}
}

// stepDone reports whether a step counts as complete: auto steps from live
// signals, manual steps from the persisted visited flag.
export function stepDone(
  step: OnboardingStep,
  state: OnboardingState,
  signals: OnboardingSignals,
): boolean {
  if (step.auto) return autoDone(step.id, signals)
  return visitedSteps(state)[step.id] === true
}

// nextStep returns the first incomplete step — the one the checklist highlights
// as "Do this next" — or undefined when everything is done.
export function nextStep(
  steps: OnboardingStep[],
  state: OnboardingState,
  signals: OnboardingSignals,
): OnboardingStep | undefined {
  return steps.find((st) => !stepDone(st, state, signals))
}

export interface OnboardingProgress {
  done: number
  total: number
  pct: number
}

export function progress(
  steps: OnboardingStep[],
  state: OnboardingState,
  signals: OnboardingSignals,
): OnboardingProgress {
  const total = steps.length
  const done = steps.filter((st) => stepDone(st, state, signals)).length
  return { done, total, pct: total === 0 ? 0 : Math.round((done / total) * 100) }
}

export function isWelcomeDismissed(state: OnboardingState): boolean {
  return (state as { welcome_dismissed?: boolean }).welcome_dismissed === true
}

export function isTourDismissed(state: OnboardingState): boolean {
  return (state as { tour_dismissed?: boolean }).tour_dismissed === true
}

export async function getOnboarding(): Promise<OnboardingState> {
  const { data, error } = await api.GET('/api/v1/me/onboarding')
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load onboarding state'))
  return data.data ?? {}
}

export async function updateOnboarding(patch: OnboardingState): Promise<OnboardingState> {
  const { data, error } = await api.PUT('/api/v1/me/onboarding', { body: patch })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to save onboarding state'))
  return data.data ?? {}
}

// chooseTemplate seeds the picked sample template into the workspace and returns
// the merged onboarding state (including the seeded resource ids). Runs
// synchronously behind the picker's progress dialog.
export async function chooseTemplate(
  workspaceId: string,
  template: TemplateKey,
): Promise<OnboardingState> {
  const { data, error } = await api.POST('/api/v1/me/onboarding/template', {
    body: { workspace_id: workspaceId, template },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to set up the sample template'))
  return data.data ?? {}
}

// markVisited returns the patch that marks a manual step complete without
// disturbing the other steps (the server deep-merges the steps map).
export function markVisited(id: string): OnboardingState {
  return { steps: { [id]: true } } as OnboardingState
}

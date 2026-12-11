import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { ArrowRight, Check, Sparkles, X } from 'lucide-react'
import { api } from '../../api/client'
import { Button } from '../ui/button'
import { useContextStore } from '../../stores/context'
import {
  buildSteps,
  chosenTemplate,
  getOnboarding,
  isTourDismissed,
  isWelcomeDismissed,
  markVisited,
  nextStep,
  progress,
  stepDone,
  updateOnboarding,
  type OnboardingSignals,
  type OnboardingState,
} from '../../features/onboarding/onboarding'

function useCount(path: 'jobs' | 'models' | 'deployments', workspaceId: string) {
  return useQuery({
    queryKey: ['onboarding-count', path, workspaceId],
    enabled: !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET(`/api/v1/${path}`, {
        params: { query: { workspace_id: workspaceId, page: 1, page_size: 1 } },
      })
      if (error || !data) throw new Error('Failed to load count')
      return data.page.total_items
    },
  })
}

// GettingStartedCard is the persistent guided checklist on the dashboard (P-018
// rework). It appears once the user picks a sample template; steps 1–4 deep-link
// straight at the seeded resources and the current next step is highlighted as
// "Do this next". Steps 5/7/8 auto-complete from live counts. If the user
// skipped the picker, it shows a small CTA to try a template instead.
export function GettingStartedCard() {
  const queryClient = useQueryClient()
  const workspaceId = useContextStore((s) => s.workspaceId) ?? ''

  const { data: state, isSuccess } = useQuery({
    queryKey: ['onboarding'],
    queryFn: getOnboarding,
  })

  const jobs = useCount('jobs', workspaceId)
  const models = useCount('models', workspaceId)
  const deployments = useCount('deployments', workspaceId)

  const mutation = useMutation({
    mutationFn: (patch: OnboardingState) => updateOnboarding(patch),
    onSuccess: (next) => queryClient.setQueryData(['onboarding'], next),
  })

  if (!isSuccess || !state || isTourDismissed(state)) return null

  const tpl = chosenTemplate(state)

  // No template yet. While the welcome picker is still open, render nothing (it
  // owns that moment). Once the user skipped it, offer a way back in.
  if (!tpl) {
    if (!isWelcomeDismissed(state)) return null
    return (
      <section className="border-border bg-card rounded-lg border p-5">
        <div className="flex items-start gap-3">
          <Sparkles aria-hidden className="text-primary mt-0.5 size-5 shrink-0" />
          <div className="flex-1">
            <h2 className="text-title">Try a sample template</h2>
            <p className="text-muted-foreground mt-0.5 text-sm">
              Set up a ready-to-train solution with real data and follow it to a live prediction —
              without bringing your own data first. It won’t count against your plan’s limits.
            </p>
            <Button
              className="mt-3"
              size="sm"
              onClick={() => mutation.mutate({ welcome_dismissed: false } as OnboardingState)}
              disabled={mutation.isPending}
            >
              Choose a template
            </Button>
          </div>
        </div>
      </section>
    )
  }

  const signals: OnboardingSignals = {
    trainingRuns: jobs.data ?? 0,
    models: models.data ?? 0,
    deployments: deployments.data ?? 0,
  }
  const steps = buildSteps(tpl)
  const prog = progress(steps, state, signals)
  if (prog.done === prog.total) return null
  const next = nextStep(steps, state, signals)

  return (
    <section className="border-border bg-card rounded-lg border p-5">
      <div className="flex items-start justify-between gap-3">
        <div>
          <h2 className="text-title">Getting started</h2>
          <p className="text-muted-foreground mt-0.5 text-sm">
            Follow your sample solution from here to a live prediction.
          </p>
        </div>
        <Button
          variant="ghost"
          size="sm"
          onClick={() => mutation.mutate({ tour_dismissed: true } as OnboardingState)}
          disabled={mutation.isPending}
        >
          <X aria-hidden className="size-4" />
          <span className="sr-only">Dismiss checklist</span>
        </Button>
      </div>

      <div className="mt-3 flex items-center gap-3">
        <div className="bg-border h-2 flex-1 overflow-hidden rounded-full">
          <div className="bg-primary h-full transition-all" style={{ width: `${prog.pct}%` }} />
        </div>
        <span className="text-muted-foreground text-xs tabular-nums">
          {prog.done}/{prog.total}
        </span>
      </div>

      <ol className="mt-4 space-y-1">
        {steps.map((step) => {
          const done = stepDone(step, state, signals)
          const isNext = !done && next?.id === step.id
          return (
            <li key={step.id}>
              <div
                className={`flex items-start gap-3 rounded-md px-2 py-2 transition-colors ${
                  isNext ? 'bg-accent/60 ring-primary/30 ring-1' : 'hover:bg-accent/50'
                }`}
              >
                <span
                  aria-hidden
                  className={`mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-full border text-xs ${
                    done
                      ? 'border-success bg-success text-white'
                      : isNext
                        ? 'border-primary text-primary'
                        : 'border-border text-muted-foreground'
                  }`}
                >
                  {done ? <Check className="size-3" /> : step.id}
                </span>
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <Link
                      to={step.route}
                      onClick={() => {
                        if (!step.auto && !done) mutation.mutate(markVisited(step.id))
                      }}
                      className={`text-sm font-medium hover:underline ${
                        done ? 'text-muted-foreground line-through' : 'text-foreground'
                      }`}
                    >
                      {step.title}
                    </Link>
                    {isNext && (
                      <span className="bg-primary/10 text-primary rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide">
                        Do this next
                      </span>
                    )}
                    <Link
                      to={step.docsHref}
                      className="text-link text-xs hover:underline"
                      aria-label={`Docs for ${step.title}`}
                    >
                      Docs
                    </Link>
                    <ArrowRight aria-hidden className="text-muted-foreground ml-auto size-3.5" />
                  </div>
                  <p className="text-muted-foreground text-xs">{step.detail}</p>
                </div>
              </div>
            </li>
          )
        })}
      </ol>
    </section>
  )
}

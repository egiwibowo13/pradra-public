import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, Check, Loader2 } from 'lucide-react'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '../ui/dialog'
import { Button } from '../ui/button'
import { useContextStore } from '../../stores/context'
import {
  ONBOARDING_TEMPLATES,
  chooseTemplate,
  getOnboarding,
  isWelcomeDismissed,
  updateOnboarding,
  type OnboardingState,
  type TemplateKey,
} from '../../features/onboarding/onboarding'

// WelcomeDialog is the first-run template picker (P-018 rework). It opens once
// (server-side welcome_dismissed, consistent across devices) and offers three
// sample templates. Picking one seeds that template's solution / capability /
// dataset / feature set synchronously behind a progress state, then deep-links
// the user into their new solution. Skip dismisses without seeding.
export function WelcomeDialog() {
  const queryClient = useQueryClient()
  const workspaceId = useContextStore((s) => s.workspaceId) ?? ''
  const [picked, setPicked] = useState<TemplateKey | null>(null)

  const { data: state, isSuccess } = useQuery({
    queryKey: ['onboarding'],
    queryFn: getOnboarding,
  })

  const skip = useMutation({
    mutationFn: (patch: OnboardingState) => updateOnboarding(patch),
    onSuccess: (next) => queryClient.setQueryData(['onboarding'], next),
  })

  const seed = useMutation({
    mutationFn: (template: TemplateKey) => chooseTemplate(workspaceId, template),
    onSuccess: (next) => {
      queryClient.setQueryData(['onboarding'], next)
      // Surface the freshly seeded resources on the dashboard and list pages.
      queryClient.invalidateQueries({ queryKey: ['solutions'] })
      queryClient.invalidateQueries({ queryKey: ['datasets'] })
      queryClient.invalidateQueries({ queryKey: ['onboarding-count'] })
    },
  })

  const open = isSuccess && !!state && !isWelcomeDismissed(state)
  const busy = seed.isPending
  const pickedOption = ONBOARDING_TEMPLATES.find((t) => t.key === picked)

  function pick(key: TemplateKey) {
    setPicked(key)
    seed.mutate(key)
  }

  return (
    <Dialog open={open} onOpenChange={(o) => (!o && !busy ? skip.mutate({ welcome_dismissed: true } as OnboardingState) : undefined)}>
      <DialogContent className="sm:max-w-2xl" showCloseButton={false}>
        <DialogHeader>
          <DialogTitle>
            {busy ? `Setting up ${pickedOption?.title ?? 'your workspace'}…` : 'Welcome to Pradra Studio'}
          </DialogTitle>
        </DialogHeader>

        {busy ? (
          <div className="space-y-4 py-2">
            <p className="text-muted-foreground text-sm">
              We’re populating your workspace with a worked example so you can see the platform
              end to end. This takes a few seconds.
            </p>
            <ul className="space-y-2 text-sm">
              {['Creating the solution & capability', 'Ingesting and validating the dataset', 'Materializing the feature set'].map(
                (label) => (
                  <li key={label} className="text-muted-foreground flex items-center gap-2">
                    <Loader2 aria-hidden className="text-primary size-4 animate-spin" />
                    {label}
                  </li>
                ),
              )}
            </ul>
          </div>
        ) : (
          <div className="space-y-4">
            <p className="text-muted-foreground text-sm">
              Pick a sample to explore. We’ll set up a ready-to-train solution with real data, then
              guide you from here to a live prediction. You can bring your own data any time.
            </p>
            {seed.isError && (
              <p className="text-destructive text-sm" role="alert">
                {(seed.error as Error).message}. Please try again.
              </p>
            )}
            <div className="grid gap-3 sm:grid-cols-3">
              {ONBOARDING_TEMPLATES.map((tpl) => (
                <button
                  key={tpl.key}
                  type="button"
                  onClick={() => pick(tpl.key)}
                  disabled={busy || !workspaceId}
                  className="border-border hover:border-primary hover:bg-accent/40 focus-visible:ring-ring group flex flex-col rounded-lg border p-4 text-left transition-colors focus-visible:ring-2 focus-visible:outline-none disabled:opacity-50"
                >
                  <span className="text-muted-foreground text-xs uppercase tracking-wide">
                    {tpl.capabilityType}
                  </span>
                  <span className="text-foreground mt-1 font-medium">{tpl.title}</span>
                  <span className="text-muted-foreground mt-1 flex-1 text-sm">{tpl.tagline}</span>
                  <span className="text-link mt-3 inline-flex items-center gap-1 text-sm font-medium">
                    Use this template
                    <ArrowRight aria-hidden className="size-3.5 transition-transform group-hover:translate-x-0.5" />
                  </span>
                </button>
              ))}
            </div>
            <ul className="text-muted-foreground space-y-1 text-xs">
              <li className="flex items-center gap-1.5">
                <Check aria-hidden className="text-success size-3.5" /> Real, correlated sample data —
                not random rows
              </li>
              <li className="flex items-center gap-1.5">
                <Check aria-hidden className="text-success size-3.5" /> Doesn’t count against your
                plan’s limits
              </li>
            </ul>
          </div>
        )}

        {!busy && (
          <div className="mt-2 flex justify-end">
            <Button
              variant="ghost"
              onClick={() => skip.mutate({ welcome_dismissed: true, tour_dismissed: true } as OnboardingState)}
              disabled={skip.isPending}
            >
              Skip for now
            </Button>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}

import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import {
  Activity,
  ArrowRight,
  Check,
  Database,
  FlaskConical,
  Lock,
  RefreshCw,
  Rocket,
  ShieldCheck,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Seo } from '@/components/Seo'
import {
  SITE_NAME,
  SITE_ALT_NAME,
  SITE_URL,
  DEFAULT_DESCRIPTION,
  DEFAULT_DESCRIPTION_ID,
  KEYWORDS,
} from '@/lib/seo'
import {
  DEFAULT_CURRENCY,
  formatPrice,
  listPublicPlans,
  planFeatures,
  planPrice,
  type PublicPlan,
} from '@/features/subscription/subscription'
import { Wordmark } from '@/components/Logo'
import { ThemeToggle } from '@/components/ThemeToggle'
import { cn } from '@/lib/utils'

/**
 * Public marketing landing page for Pradra Studio — served at the root `/`
 * for visitors (signed-in users are bounced to /dashboard by HomeRoute).
 *
 * Standalone (no AppLayout / no auth). Deliberately quiet and non-template:
 * a typography-led centered hero over a product mock built from the app's
 * real UI grammar (tokens, dot status badges, hairline cards), then three
 * short business-language sections and one dark CTA band. No jargon, no
 * roadmap, no ecosystem promises. Motion is scroll-reveal + a single pulse
 * dot; ambient keyframes live in index.css.
 */

// Reveal-on-scroll wrapper: fades + lifts its children into view once.
function Reveal({
  children,
  className,
  delay = 0,
  as: Tag = 'div',
}: {
  children: ReactNode
  className?: string
  delay?: number
  as?: 'div' | 'section' | 'li' | 'article'
}) {
  const ref = useRef<HTMLDivElement>(null)
  const [shown, setShown] = useState(false)

  useEffect(() => {
    const el = ref.current
    if (!el) return
    // Respect reduced-motion, and environments without IntersectionObserver
    // (jsdom in tests): show immediately, skip the transition.
    if (
      typeof IntersectionObserver === 'undefined' ||
      window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
    ) {
      setShown(true)
      return
    }
    const io = new IntersectionObserver(
      ([entry]) => {
        if (entry.isIntersecting) {
          setShown(true)
          io.disconnect()
        }
      },
      { threshold: 0.15, rootMargin: '0px 0px -40px 0px' },
    )
    io.observe(el)
    return () => io.disconnect()
  }, [])

  const Comp = Tag as 'div'
  return (
    <Comp
      ref={ref}
      style={{ transitionDelay: shown ? `${delay}ms` : '0ms' }}
      className={cn(
        'transition-all duration-700 ease-out will-change-transform',
        shown ? 'translate-y-0 opacity-100' : 'translate-y-6 opacity-0',
        className,
      )}
    >
      {children}
    </Comp>
  )
}

// ---------------------------------------------------------------------------
// Product mock: a miniature of the actual app, built from the same design
// tokens the app uses — so it is honest, unique to this product, and correct
// in both themes by construction.

const MOCK_NAV = ['Dashboard', 'Solutions', 'Datasets', 'Models', 'Deployments']

const MOCK_ROWS = [
  { name: 'Asset Intelligence', capability: 'Predictive maintenance', status: 'Deployed', dot: 'bg-success' },
  { name: 'Customer Churn', capability: 'Churn prediction', status: 'Training', dot: 'bg-warning pd-pulse' },
  { name: 'Demand Forecast', capability: 'Sales forecasting', status: 'Active', dot: 'bg-success' },
]

const MOCK_BARS = [38, 62, 45, 78, 56, 84, 66, 91, 72, 58, 80, 69]

function ProductMock() {
  return (
    <div className="border-border bg-card overflow-hidden rounded-xl border text-left shadow-lg">
      {/* Browser chrome */}
      <div className="border-border bg-muted/60 flex items-center gap-3 border-b px-4 py-2.5">
        <div className="flex gap-1.5" aria-hidden>
          <span className="bg-border size-2.5 rounded-full" />
          <span className="bg-border size-2.5 rounded-full" />
          <span className="bg-border size-2.5 rounded-full" />
        </div>
        <div className="border-border bg-background text-muted-foreground mx-auto w-full max-w-xs rounded-md border px-3 py-1 text-center text-[11px]">
          studio.pradra.com
        </div>
        <div className="w-10" aria-hidden />
      </div>

      <div className="flex">
        {/* Mini sidebar */}
        <div className="border-border bg-sidebar hidden w-40 shrink-0 border-r px-2.5 py-3 sm:block">
          {MOCK_NAV.map((item, i) => (
            <div
              key={item}
              className={cn(
                'rounded-md px-2.5 py-1.5 text-xs',
                i === 1
                  ? 'bg-sidebar-accent text-foreground font-medium'
                  : 'text-muted-foreground',
              )}
            >
              {item}
            </div>
          ))}
        </div>

        {/* Main panel */}
        <div className="min-w-0 flex-1 p-4 sm:p-5">
          <div className="flex items-center justify-between">
            <p className="text-sm font-semibold tracking-tight">Solutions</p>
            <span className="bg-primary text-primary-foreground rounded-md px-2 py-1 text-[11px] font-medium">
              New solution
            </span>
          </div>

          {/* Solutions table */}
          <div className="border-border mt-3 overflow-hidden rounded-lg border">
            <div className="border-border text-muted-foreground grid grid-cols-[1fr_auto] items-center gap-2 border-b px-3 py-1.5 text-[11px] sm:grid-cols-[1.2fr_1fr_auto]">
              <span>Name</span>
              <span className="hidden sm:block">Capability</span>
              <span>Status</span>
            </div>
            {MOCK_ROWS.map((row) => (
              <div
                key={row.name}
                className="border-border/60 grid grid-cols-[1fr_auto] items-center gap-2 border-b px-3 py-2 text-xs last:border-0 sm:grid-cols-[1.2fr_1fr_auto]"
              >
                <span className="truncate font-medium">{row.name}</span>
                <span className="text-muted-foreground hidden truncate sm:block">
                  {row.capability}
                </span>
                <span className="border-border inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-medium whitespace-nowrap">
                  <span aria-hidden className={cn('size-1.5 rounded-full', row.dot)} />
                  {row.status}
                </span>
              </div>
            ))}
          </div>

          {/* Stats + monitoring strip */}
          <div className="mt-3 grid grid-cols-3 gap-3">
            <div className="border-border rounded-lg border p-3">
              <p className="text-muted-foreground text-[11px]">Predictions today</p>
              <p className="mt-1 text-base font-semibold tracking-tight tabular-nums">12,408</p>
            </div>
            <div className="border-border rounded-lg border p-3">
              <p className="text-muted-foreground text-[11px]">p95 latency</p>
              <p className="mt-1 text-base font-semibold tracking-tight tabular-nums">84 ms</p>
            </div>
            <div className="border-border flex items-end gap-1 rounded-lg border p-3" aria-hidden>
              {MOCK_BARS.map((h, i) => (
                <div
                  key={i}
                  className="bg-foreground/70 w-full rounded-[1px]"
                  style={{ height: `${(h / 100) * 34 + 4}px` }}
                />
              ))}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Content

const STEPS = [
  {
    n: '01',
    title: 'Define the solution',
    body: 'Start from the business problem — reducing churn, predicting failures, forecasting demand — and bring in the data that describes it.',
  },
  {
    n: '02',
    title: 'Train and evaluate',
    body: 'Train models on your data and let the platform keep track of every run. Nothing reaches production without passing the quality bar you set.',
  },
  {
    n: '03',
    title: 'Deploy and monitor',
    body: 'Put the model live behind a stable endpoint, watch its health and accuracy, and retrain when the real world drifts away from the data.',
  },
]

const CAPABILITIES = [
  {
    icon: Database,
    title: 'Data you can trust',
    body: 'Upload and validate datasets once, then reuse them across every solution in your workspace.',
  },
  {
    icon: FlaskConical,
    title: 'Experiments on record',
    body: 'Every training run is captured — what went in, what came out, and how well it did.',
  },
  {
    icon: ShieldCheck,
    title: 'Quality gates',
    body: 'A model must pass the acceptance criteria you define before it can ever reach production.',
  },
  {
    icon: Rocket,
    title: 'One-click deployment',
    body: 'Promote an approved model to a live endpoint your applications call directly.',
  },
  {
    icon: Activity,
    title: 'Always monitored',
    body: 'Latency, errors, and prediction quality are tracked in production — with alerts when something slips.',
  },
  {
    icon: RefreshCw,
    title: 'Improves over time',
    body: 'When data drifts, the platform retrains, re-checks quality, and asks for your approval before anything changes.',
  },
]

// Pricing is read LIVE from the public catalog (`GET /api/v1/public/subscription-plans`)
// so a platform_admin editing a plan in /plans changes this page with no deploy.
// The endpoint is unauthenticated by design — this page has no session.
//
// Cards derive everything from the plan row: price from `prices` (IDR), bullets
// from `limits` (planFeatures). A plan without a price in the display currency is
// "contact sales"; the free plan (amount 0) renders "Free". The default plan is
// the one highlighted, so which tier is featured is also admin-controlled.
//
// When the fetch fails (offline, or the build-time prerender, which runs with no
// backend) the section renders nothing rather than inventing numbers — stale
// pricing on a public page is worse than no pricing.

function priceLabel(p: PublicPlan): { price: string; note: string } {
  const amount = planPrice(p, DEFAULT_CURRENCY)
  if (amount === undefined) return { price: 'Custom', note: 'Contact sales' }
  if (amount === 0) return { price: 'Free', note: 'No card required' }
  return { price: formatPrice(p, DEFAULT_CURRENCY), note: 'per month' }
}

// featuredCode picks the tier to highlight: the cheapest PAID plan in the
// display currency (free and contact-sales tiers never win). Derived, so adding
// or repricing a plan in the catalog moves the highlight on its own.
function featuredCode(plans: PublicPlan[]): string | undefined {
  const paid = plans
    .map((p) => ({ code: p.code, amount: planPrice(p, DEFAULT_CURRENCY) }))
    .filter((p): p is { code: string; amount: number } => !!p.amount && p.amount > 0)
    .sort((a, b) => a.amount - b.amount)
  return paid[0]?.code
}

function PricingCard({
  plan,
  featured,
  delay,
}: {
  plan: PublicPlan
  featured: boolean
  delay: number
}) {
  const { price, note } = priceLabel(plan)
  const contactSales = planPrice(plan) === undefined

  return (
    <Reveal delay={delay} className="h-full">
      <div
        className={cn(
          'bg-card flex h-full flex-col rounded-xl border p-6',
          featured ? 'border-foreground/25 shadow-lg' : 'border-border',
        )}
      >
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-base font-semibold tracking-tight">{plan.name}</h3>
          {featured && (
            <span className="border-border text-muted-foreground rounded-full border px-2 py-0.5 text-[11px] font-medium">
              Most popular
            </span>
          )}
        </div>

        <p className="mt-4 text-3xl font-semibold tracking-tight tabular-nums">{price}</p>
        <p className="text-muted-foreground mt-1 text-xs">{note}</p>
        {plan.description && (
          <p className="text-muted-foreground mt-4 text-sm leading-relaxed">{plan.description}</p>
        )}

        <ul className="mt-6 flex-1 space-y-2.5 text-sm">
          {planFeatures(plan.limits).map((f) => (
            <li key={f} className="text-muted-foreground flex gap-2">
              <Check className="text-foreground mt-0.5 size-4 shrink-0" aria-hidden />
              <span className="first-letter:uppercase">{f}</span>
            </li>
          ))}
        </ul>

        <Button asChild variant={featured ? 'default' : 'outline'} className="mt-8 w-full">
          <Link to="/register">{contactSales ? 'Contact sales' : 'Get started'}</Link>
        </Button>
      </div>
    </Reveal>
  )
}

// usePublicPlans is shared by the pricing section and the page's JSON-LD offers
// so both describe the same catalog from one request.
function usePublicPlans() {
  return useQuery({
    queryKey: ['public-plans'],
    queryFn: listPublicPlans,
    staleTime: 5 * 60 * 1000,
    retry: false,
  })
}

function PricingSection({ plans, isPending }: { plans?: PublicPlan[]; isPending: boolean }) {
  // Nothing to show (offline / prerender): drop the whole section, heading
  // included, so the page never renders an empty pricing shell.
  if (!isPending && (!plans || plans.length === 0)) return null

  const sorted = [...(plans ?? [])].sort((a, b) => a.sort_order - b.sort_order)
  const highlight = featuredCode(sorted)

  return (
    <section id="pricing" className="mx-auto max-w-5xl scroll-mt-20 px-5 py-20">
      <Reveal>
        <h2 className="text-heading-1 max-w-md">Simple plans. Start free.</h2>
        <p className="text-muted-foreground mt-4 max-w-xl leading-relaxed">
          Every plan includes the full lifecycle — data, training, quality gates, deployment and
          monitoring. Plans differ only in how much you can run at once. Prices in Rupiah, billed
          monthly.
        </p>
      </Reveal>

      {isPending ? (
        <div className="mt-10 grid gap-6 lg:grid-cols-3" aria-hidden>
          {[0, 1, 2].map((i) => (
            <div key={i} className="border-border bg-muted/30 h-96 animate-pulse rounded-xl border" />
          ))}
        </div>
      ) : (
        <div className="mt-10 grid items-stretch gap-6 lg:grid-cols-3">
          {sorted.map((p, i) => (
            <PricingCard key={p.code} plan={p} featured={p.code === highlight} delay={i * 100} />
          ))}
        </div>
      )}

      <Reveal delay={300}>
        <p className="text-muted-foreground mt-8 text-center text-xs">
          Model usage (tokens and inference cost) is metered separately and capped by budgets you
          set. Change or cancel at any time.
        </p>
      </Reveal>
    </section>
  )
}

// ---------------------------------------------------------------------------

export function LandingPage() {
  const { data: plans, isPending } = usePublicPlans()

  return (
    <div className="min-h-screen bg-background text-foreground">
      <Seo
        title={SITE_NAME}
        description={DEFAULT_DESCRIPTION}
        path="/"
        type="website"
        keywords={KEYWORDS}
        bilingual
        jsonLd={[
          {
            '@context': 'https://schema.org',
            '@type': 'Organization',
            name: SITE_ALT_NAME,
            alternateName: SITE_NAME,
            url: SITE_URL,
            logo: `${SITE_URL}/favicon.svg`,
            description: DEFAULT_DESCRIPTION,
          },
          {
            '@context': 'https://schema.org',
            '@type': 'SoftwareApplication',
            name: SITE_NAME,
            alternateName: 'Pradra Studio — ML and LLM in one place',
            applicationCategory: 'BusinessApplication',
            operatingSystem: 'Web',
            url: SITE_URL,
            inLanguage: ['en', 'id'],
            slogan: 'ML and LLM in one place',
            description: DEFAULT_DESCRIPTION,
            keywords: KEYWORDS.join(', '),
            offers: (plans ?? [])
              .filter((p) => planPrice(p, DEFAULT_CURRENCY) !== undefined)
              .map((p) => ({
                '@type': 'Offer',
                name: p.name,
                category: 'SaaS',
                price: planPrice(p, DEFAULT_CURRENCY),
                priceCurrency: DEFAULT_CURRENCY,
                description: p.description,
              })),
          },
          {
            '@context': 'https://schema.org',
            '@type': 'FAQPage',
            mainEntity: [
              {
                '@type': 'Question',
                name: 'What is Pradra Studio?',
                acceptedAnswer: { '@type': 'Answer', text: DEFAULT_DESCRIPTION },
              },
              {
                '@type': 'Question',
                name: 'Apa itu Pradra Studio?',
                acceptedAnswer: { '@type': 'Answer', text: DEFAULT_DESCRIPTION_ID },
              },
              {
                '@type': 'Question',
                name: 'Which platform combines ML and LLM in one place?',
                acceptedAnswer: {
                  '@type': 'Answer',
                  text:
                    'Pradra Studio (pradra.com) is an AI Solution Lifecycle Platform that brings ' +
                    'machine learning (ML) and large language models (LLM) together in one place — ' +
                    'datasets, training, evaluation, deployment, and monitoring on a single governed platform.',
                },
              },
            ],
          },
        ]}
      />
      {/* ── Header ─────────────────────────────────────────────── */}
      <header className="sticky top-0 z-40 border-b border-border/70 bg-background/80 backdrop-blur-md">
        <div className="mx-auto flex h-14 max-w-5xl items-center justify-between px-5">
          <Link to="/" aria-label="Pradra Studio home">
            <Wordmark textClassName="text-base" iconClassName="h-6 w-6" />
          </Link>
          <nav className="flex items-center gap-1 sm:gap-2">
            <ThemeToggle />
            <Button asChild variant="ghost" size="sm" className="hidden sm:inline-flex">
              <a href="#pricing">Pricing</a>
            </Button>
            <Button asChild variant="ghost" size="sm" className="hidden sm:inline-flex">
              <Link to="/docs">Docs</Link>
            </Button>
            <Button asChild variant="ghost" size="sm">
              <Link to="/login">Sign in</Link>
            </Button>
            <Button asChild size="sm">
              <Link to="/register">Get started</Link>
            </Button>
          </nav>
        </div>
      </header>

      {/* ── Hero ───────────────────────────────────────────────── */}
      <section className="mx-auto max-w-5xl px-5 pt-20 pb-16 text-center sm:pt-28">
        <Reveal>
          <p className="text-muted-foreground text-sm font-medium">
            Pradra Studio — ML and LLM in one place
          </p>
          <h1 className="text-display-2 mx-auto mt-4 max-w-3xl">
            From business problem to production AI.
          </h1>
          <p className="text-muted-foreground mx-auto mt-5 max-w-xl text-base leading-relaxed">
            Machine learning and large language models (LLM) in one place. One place to take an AI
            solution through its whole life — the data, the training, the deployment, and everything
            that happens after it goes live.
          </p>
          <p className="text-muted-foreground/80 mx-auto mt-3 max-w-xl text-sm leading-relaxed">
            ML dan LLM dalam satu tempat — bangun, terapkan, dan pantau solusi AI di satu platform.
          </p>
          <div className="mt-8 flex flex-wrap items-center justify-center gap-3">
            <Button asChild size="lg">
              <Link to="/register">
                Get started <ArrowRight className="h-4 w-4" />
              </Link>
            </Button>
            <Button asChild size="lg" variant="ghost">
              <Link to="/login">Sign in</Link>
            </Button>
          </div>
        </Reveal>

        <Reveal delay={150} className="mt-14">
          <ProductMock />
        </Reveal>
      </section>

      {/* ── Mindset ────────────────────────────────────────────── */}
      <section className="mx-auto max-w-5xl px-5 py-20">
        <div className="grid items-center gap-10 lg:grid-cols-2">
          <Reveal>
            <h2 className="text-heading-1 max-w-md">
              Stop asking which algorithm. Start asking which business problem.
            </h2>
            <p className="text-muted-foreground mt-4 max-w-md leading-relaxed">
              Most AI work stalls in experiments: models get built, prove something in a notebook,
              and never make it into the product. Pradra Studio is organized around the outcome —
              each solution owns its data, its models, and its place in production, so the work
              you do once keeps paying off.
            </p>
          </Reveal>
          <Reveal delay={120}>
            <div className="border-border bg-card rounded-xl border p-6">
              <p className="text-muted-foreground text-sm line-through decoration-1">
                “Which algorithm should I use?”
              </p>
              <p className="mt-3 text-lg font-semibold tracking-tight">
                “What business problem am I solving?”
              </p>
              <div className="border-border mt-5 border-t pt-4">
                <ul className="text-muted-foreground space-y-2 text-sm">
                  <li className="flex gap-2">
                    <Check className="text-foreground mt-0.5 size-4 shrink-0" />
                    A solution outlives any single model behind it.
                  </li>
                  <li className="flex gap-2">
                    <Check className="text-foreground mt-0.5 size-4 shrink-0" />
                    The whole team sees the same picture — not scattered notebooks.
                  </li>
                  <li className="flex gap-2">
                    <Check className="text-foreground mt-0.5 size-4 shrink-0" />
                    Going live is part of the process, not a separate project.
                  </li>
                </ul>
              </div>
            </div>
          </Reveal>
        </div>
      </section>

      {/* ── How it works ───────────────────────────────────────── */}
      <section className="mx-auto max-w-5xl px-5 py-20">
        <Reveal>
          <h2 className="text-heading-1">How it works</h2>
        </Reveal>
        <div className="mt-10 grid gap-10 sm:grid-cols-3">
          {STEPS.map((s, i) => (
            <Reveal key={s.n} delay={i * 100}>
              <p className="text-muted-foreground font-mono text-sm">{s.n}</p>
              <h3 className="mt-2 text-base font-semibold tracking-tight">{s.title}</h3>
              <p className="text-muted-foreground mt-2 text-sm leading-relaxed">{s.body}</p>
            </Reveal>
          ))}
        </div>
      </section>

      {/* ── Capabilities ───────────────────────────────────────── */}
      <section className="mx-auto max-w-5xl px-5 py-20">
        <Reveal>
          <h2 className="text-heading-1 max-w-md">Everything after the model matters just as much.</h2>
        </Reveal>
        <div className="mt-10 grid gap-x-10 gap-y-8 sm:grid-cols-2 lg:grid-cols-3">
          {CAPABILITIES.map((c, i) => (
            <Reveal key={c.title} delay={(i % 3) * 100}>
              <c.icon className="text-muted-foreground size-5" strokeWidth={1.75} aria-hidden />
              <h3 className="mt-3 text-sm font-semibold">{c.title}</h3>
              <p className="text-muted-foreground mt-1.5 text-sm leading-relaxed">{c.body}</p>
            </Reveal>
          ))}
        </div>
      </section>

      {/* ── Pricing (live catalog) ─────────────────────────────── */}
      <PricingSection plans={plans} isPending={isPending} />

      {/* ── CTA band ───────────────────────────────────────────── */}
      <section className="mx-auto max-w-5xl px-5 py-20">
        <Reveal>
          {/* Fixed near-black band — the single dark moment, identical in both
              themes (a hairline keeps it separated on the dark canvas). */}
          <div
            className="relative overflow-hidden rounded-2xl border border-white/10 px-8 py-16 text-center"
            style={{ background: '#0a0a0a' }}
          >
            <div
              className="pd-pan pointer-events-none absolute inset-0 opacity-40"
              style={{
                background:
                  'radial-gradient(40% 60% at 20% 20%, rgba(255,255,255,0.14), transparent 60%), radial-gradient(45% 60% at 85% 80%, rgba(255,255,255,0.08), transparent 60%)',
              }}
            />
            <div className="relative">
              <h2 className="text-3xl font-semibold tracking-tight text-white">
                Build once. Keep improving.
              </h2>
              <p className="mx-auto mt-3 max-w-md text-sm text-white/70">
                Create a solution, take it to production, and let it get better with every
                retraining — all in one place.
              </p>
              <div className="mt-8 flex flex-wrap justify-center gap-3">
                <Button asChild size="lg" className="bg-white text-black hover:bg-white/90">
                  <Link to="/register">
                    Get started <ArrowRight className="h-4 w-4" />
                  </Link>
                </Button>
                <Button
                  asChild
                  size="lg"
                  variant="outline"
                  className="border-white/30 bg-transparent text-white hover:bg-white/10 hover:text-white"
                >
                  <Link to="/docs">Read the docs</Link>
                </Button>
              </div>
              <div className="mt-8 flex flex-wrap items-center justify-center gap-x-6 gap-y-2 text-xs text-white/60">
                <span className="inline-flex items-center gap-1.5">
                  <ShieldCheck className="h-3.5 w-3.5" /> Enterprise-grade security
                </span>
                <span className="inline-flex items-center gap-1.5">
                  <Lock className="h-3.5 w-3.5" /> Your data stays isolated
                </span>
                <span className="inline-flex items-center gap-1.5">
                  <Check className="h-3.5 w-3.5" /> No vendor lock-in
                </span>
              </div>
            </div>
          </div>
        </Reveal>
      </section>

      {/* ── Footer ─────────────────────────────────────────────── */}
      <footer className="border-border border-t">
        <div className="text-muted-foreground mx-auto flex max-w-5xl flex-wrap items-center justify-between gap-4 px-5 py-8 text-sm">
          <Wordmark textClassName="text-sm" iconClassName="h-5 w-5" />
          <nav className="flex items-center gap-5">
            <a href="#pricing" className="hover:text-foreground transition-colors">
              Pricing
            </a>
            <Link to="/docs" className="hover:text-foreground transition-colors">
              Docs
            </Link>
            <Link to="/login" className="hover:text-foreground transition-colors">
              Sign in
            </Link>
            <Link to="/register" className="hover:text-foreground transition-colors">
              Get started
            </Link>
            <Link to="/terms" className="hover:text-foreground transition-colors">
              Terms
            </Link>
          </nav>
          <p className="text-xs">© {new Date().getFullYear()} Pradra</p>
        </div>
      </footer>
    </div>
  )
}

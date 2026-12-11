import { useQuery } from '@tanstack/react-query'
import { Sparkles } from 'lucide-react'
import { Link, useParams } from 'react-router-dom'
import { api } from '../../api/client'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { GENERATIVE_TYPE_LABELS, isGenerativeType } from '../../features/generative/generative'
import { GenerativeSection } from '../solutions/generative/GenerativeSection'
import { PageHeader } from '../../components/layout/PageHeader'

// GenerativeCapabilityDetailPage is the LLM-first detail surface (P-147). Unlike
// the classic CapabilityDetailPage it drops the training-oriented noise (contract
// JSON editor, acceptance-criteria rules, model-registry language) and leads with
// the generative authoring tabs. Same underlying capability, cleaner frame.
export function GenerativeCapabilityDetailPage() {
  const { capabilityId = '' } = useParams()

  const capQuery = useQuery({
    queryKey: ['capability', capabilityId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/capabilities/{id}', {
        params: { path: { id: capabilityId } },
      })
      if (error || !data) throw new Error('Failed to load capability')
      return data.data
    },
  })

  const cap = capQuery.data

  if (capQuery.isLoading) {
    return <p className="text-sm text-muted-foreground">Loading…</p>
  }
  if (capQuery.isError || !cap) {
    return (
      <div className="rounded-md border border-danger/40 bg-danger-bg p-4 text-sm text-danger-fg">
        Failed to load capability.
      </div>
    )
  }

  // A classic capability doesn't belong here — send the reader to its own page.
  if (!isGenerativeType(cap.type)) {
    return (
      <div className="rounded-md border border-warning/40 bg-warning-bg p-4 text-sm text-warning-fg">
        This is not a generative capability.{' '}
        <Link className="underline" to={`/solutions/${cap.solution_id}/capabilities/${cap.id}`}>
          Open it in Solutions
        </Link>
        .
      </div>
    )
  }

  return (
    <div>
      <PageHeader
        breadcrumb={
          <nav className="text-sm text-muted-foreground">
            <Link to="/ai-studio" className="hover:text-foreground">
              AI Studio
            </Link>{' '}
            / {cap.name}
          </nav>
        }
        title={
          <span className="flex items-center gap-3">
            <Sparkles className="size-5 text-primary" />
            {cap.name}
          </span>
        }
        badge={<StatusBadge status={cap.status} />}
        description={
          <>
            <code className="rounded bg-muted px-1.5 py-0.5 text-xs text-foreground">
              {GENERATIVE_TYPE_LABELS[cap.type] ?? cap.type}
            </code>{' '}
            · Version v{cap.version}
            {cap.description ? <span className="mt-2 block">{cap.description}</span> : null}
          </>
        }
      />

      <div className="mt-8">
        <GenerativeSection capabilityId={cap.id} capabilityType={cap.type} />
      </div>
    </div>
  )
}

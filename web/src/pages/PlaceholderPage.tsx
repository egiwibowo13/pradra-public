import { PageHeader } from '../components/layout/PageHeader'

interface PlaceholderPageProps {
  title: string
  description: string
}

export function PlaceholderPage({ title, description }: PlaceholderPageProps) {
  return (
    <div>
      <PageHeader title={title} />
      <div className="mt-8 rounded-lg border border-dashed border-input bg-card p-10 text-center">
        <p className="text-sm text-muted-foreground">{description}</p>
      </div>
    </div>
  )
}

import { useEffect } from 'react'
import { Link, useParams } from 'react-router-dom'
import { ArrowLeft, ArrowRight } from 'lucide-react'
import { Markdown } from '../../components/docs/Markdown'
import { Seo } from '../../components/Seo'
import { SITE_URL, absoluteUrl, descriptionFromMarkdown } from '../../lib/seo'
import { getAdjacentDocs, getDoc } from '../../features/docs/manifest'
import { extractToc } from '../../features/docs/toc'

export function DocPage() {
  const { slug = '' } = useParams()
  const doc = getDoc(slug)

  // After the content mounts, honor a #anchor in the URL — deep links from
  // search or from another doc must land on the right heading.
  useEffect(() => {
    if (!doc) return
    const hash = window.location.hash.slice(1)
    if (hash) {
      requestAnimationFrame(() => {
        document.getElementById(hash)?.scrollIntoView({ block: 'start' })
      })
    } else if (typeof window.scrollTo === 'function') {
      try {
        window.scrollTo(0, 0)
      } catch {
        // jsdom leaves scrollTo unimplemented; harmless in tests.
      }
    }
  }, [doc, slug])

  if (!doc) {
    return (
      <div className="text-sm">
        <p className="text-destructive" role="alert">
          That document does not exist.
        </p>
        <Link to="/docs" className="text-primary hover:underline">
          Back to documentation
        </Link>
      </div>
    )
  }

  // H2 + H3: longer feature pages use H3 subsections, and findability is the
  // point of the rail.
  const toc = extractToc(doc.content).filter((t) => t.depth === 2 || t.depth === 3)
  const { prev, next } = getAdjacentDocs(slug)
  const description = descriptionFromMarkdown(doc.content)
  const path = `/docs/${doc.slug}`

  return (
    <div className="flex gap-8">
      <Seo
        title={doc.title}
        description={description}
        path={path}
        type="article"
        jsonLd={[
          {
            '@context': 'https://schema.org',
            '@type': 'TechArticle',
            headline: doc.title,
            description,
            url: absoluteUrl(path),
            articleSection: doc.group,
            isPartOf: { '@type': 'WebSite', name: 'Pradra Studio Docs', url: `${SITE_URL}/docs` },
          },
          {
            '@context': 'https://schema.org',
            '@type': 'BreadcrumbList',
            itemListElement: [
              { '@type': 'ListItem', position: 1, name: 'Docs', item: `${SITE_URL}/docs` },
              { '@type': 'ListItem', position: 2, name: doc.group },
              { '@type': 'ListItem', position: 3, name: doc.title, item: absoluteUrl(path) },
            ],
          },
        ]}
      />
      <article className="min-w-0 flex-1 pb-16">
        <nav className="text-muted-foreground mb-4 text-xs">
          <Link to="/docs" className="hover:underline">
            Docs
          </Link>
          <span aria-hidden> / </span>
          <span>{doc.group}</span>
        </nav>
        <Markdown content={doc.content} />

        {prev || next ? (
          <nav
            aria-label="Documentation pager"
            className="border-border mt-12 flex items-stretch gap-4 border-t pt-6"
          >
            {prev ? (
              <Link
                to={`/docs/${prev.slug}`}
                className="border-border hover:bg-accent group flex flex-1 flex-col gap-1 rounded-md border px-4 py-3 transition-colors"
              >
                <span className="text-muted-foreground flex items-center gap-1 text-xs">
                  <ArrowLeft className="h-3.5 w-3.5" aria-hidden /> Previous
                </span>
                <span className="text-foreground text-sm font-medium">{prev.title}</span>
              </Link>
            ) : (
              <span className="flex-1" />
            )}
            {next ? (
              <Link
                to={`/docs/${next.slug}`}
                className="border-border hover:bg-accent group flex flex-1 flex-col items-end gap-1 rounded-md border px-4 py-3 text-right transition-colors"
              >
                <span className="text-muted-foreground flex items-center gap-1 text-xs">
                  Next <ArrowRight className="h-3.5 w-3.5" aria-hidden />
                </span>
                <span className="text-foreground text-sm font-medium">{next.title}</span>
              </Link>
            ) : (
              <span className="flex-1" />
            )}
          </nav>
        ) : null}
      </article>

      {toc.length > 1 ? (
        <aside className="sticky top-20 hidden h-fit w-52 shrink-0 self-start pt-1 lg:block">
          <p className="text-muted-foreground/70 mb-2 text-[11px] font-semibold tracking-wider uppercase">
            On this page
          </p>
          <ul className="space-y-1.5 border-l">
            {toc.map((t) => (
              <li key={t.id}>
                <a
                  href={`#${t.id}`}
                  className={`text-muted-foreground hover:text-foreground -ml-px block border-l border-transparent text-sm hover:border-current ${
                    t.depth === 3 ? 'pl-6' : 'pl-3'
                  }`}
                >
                  {t.text}
                </a>
              </li>
            ))}
          </ul>
        </aside>
      ) : null}
    </div>
  )
}
